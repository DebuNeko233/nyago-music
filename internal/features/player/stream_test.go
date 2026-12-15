/*
验证音频流解码、跳转、共享下载、缓存发布及中断或写入失败处理。
*/

package player

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"netease-music-mygo/internal/features/netease"
)

func TestFrameSize(t *testing.T) {
	// MPEG-1 layer III, 320 kbps, 44.1 kHz, no padding.
	if n := frameSize([]byte{0xff, 0xfb, 0xe0, 0x44}); n != 1044 {
		t.Errorf("frame size %d", n)
	}
	if n := frameSize([]byte{0xff, 0x00, 0xe0, 0x44}); n != 0 {
		t.Errorf("no frame: %d", n)
	}
}

// decodeAll decodes the whole of a song from its start.
func decodeAll(t *testing.T, b []byte) []float32 {
	t.Helper()
	s, err := openStream(downloaded(b), 600000)
	if err != nil {
		t.Fatal(err)
	}
	var out []float32
	buf := make([]float32, 4096)
	for {
		n, err := s.Read(buf)
		out = append(out, buf[:n]...)
		if err != nil || n == 0 {
			return out
		}
	}
}

// maxDiff returns how far apart a and b are at most, over the length of
// the shorter.
func maxDiff(a, b []float32) float64 {
	d := 0.0
	for i := range min(len(a), len(b)) {
		d = math.Max(d, math.Abs(float64(a[i]-b[i])))
	}
	return d
}

// A seek into the middle of a 128 kbps MP3, whose frames borrow bits from
// two frames back, plays the music there, not a burst of noise.
func TestMP3SeekIsClean(t *testing.T) {
	b, err := os.ReadFile("testdata/seek.mp3")
	if err != nil {
		t.Fatal(err)
	}
	ref := decodeAll(t, b)
	for _, cacheFile := range []bool{false, true} {
		t.Run(fmt.Sprintf("cacheFile=%t", cacheFile), func(t *testing.T) {
			dl := downloaded(b)
			if cacheFile {
				dl = mp3FileDownload(t, b)
			}
			s, err := openMP3StreamSpectrum(dl, int64(len(ref)/2)*1000/44100, true)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			buf := make([]float32, 4096)
			positions := make([]int, 0, 44)
			for i := 1; i < 40; i++ {
				positions = append(positions, i)
			}
			// A seek must discard any unread bytes prefetched at the old position.
			positions = append(positions, 1, 39, 0, 19, 0)
			for _, i := range positions {
				frame := s.frames * int64(i) / 41
				if err := s.SetPosition(frame); err != nil {
					t.Fatal(err)
				}
				n, err := s.Read(buf)
				if n == 0 || err != nil {
					t.Fatalf("read after seek: %d samples, %v", n, err)
				}
				// Where the decoder started, counted in MP3 frames from the first,
				// and what it played from there on.
				var at int64
				if from := frame - preroll; from > 0 {
					off := s.start + int64(float64(dl.size-s.start)*float64(from)/float64(s.frames))
					off = findFrame(dl, off)
					k := int64(0)
					for p := s.start; p < off; p += int64(frameSize(dl.peek(p, 4))) {
						k++
					}
					at = (k*1152 + preroll) * 2
				} else {
					at = frame * 2
				}
				if d := maxDiff(buf[:n], ref[at:]); d > 1e-4 {
					t.Errorf("seek to frame %d: off by up to %.3f", frame, d)
				}
			}
		})
	}
}

// A FLAC whose samples all decoded ends at EOF even if its last frame does
// not reach the end of the file. NetEase's files leave bytes there, which
// used to be retried as a corrupt frame after the song's declared samples.
func TestFLACTrailingBytesAfterSamples(t *testing.T) {
	b, err := os.ReadFile("testdata/seek.flac")
	if err != nil {
		t.Fatal(err)
	}
	for _, tail := range [][]byte{[]byte("TAG12345"), {0}} {
		s, err := openStream(downloaded(append(b, tail...)), 5000)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetPosition(s.Len()); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Read(make([]float32, 4096)); !errors.Is(err, io.EOF) {
			t.Fatalf("read from declared samples: %v", err)
		}
		if err := s.cut(); err != nil {
			t.Fatalf("trailing bytes became a failure: %v", err)
		}
		s.Close()
	}
}

// A FLAC whose stream info leaves its samples out, as a stream may while it
// downloads, plays to its end: its last frame was taken as a cut-off
// download, so the song was asked for again until the app said it broke.
func TestFLACUnknownLengthEndsAtEOF(t *testing.T) {
	b, err := os.ReadFile("testdata/seek.flac")
	if err != nil {
		t.Fatal(err)
	}
	// The samples the stream info declares, left out: 36 bits from the low
	// nibble of its fourteenth byte on.
	i := bytes.Index(b, []byte("fLaC")) + 8
	b[i+13] &= 0xf0
	clear(b[i+14 : i+18])
	s, err := openStream(downloaded(b), 5000)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Len() != -1 {
		t.Fatalf("length %d: the samples are still declared", s.Len())
	}
	buf := make([]float32, 4096)
	played := 0
	for {
		n, err := s.Read(buf)
		played += n
		if err != nil {
			if !errors.Is(err, io.EOF) {
				t.Fatalf("read after %d samples: %v", played, err)
			}
			break
		}
	}
	if want := 5 * 44100 * 2; played != want {
		t.Errorf("played %d samples, wanted %d", played, want)
	}
	if cut := s.cut(); cut != nil {
		t.Errorf("the song's end became a failure: %v", cut)
	}
}

// A FLAC plays as its samples are, and a seek lands on the very sample.
func TestFLACSeek(t *testing.T) {
	b, err := os.ReadFile("testdata/seek.flac")
	if err != nil {
		t.Fatal(err)
	}
	ref := decodeAll(t, b)
	if len(ref) != 5*44100*2 {
		t.Fatalf("decoded %d samples", len(ref))
	}
	s, err := openStream(downloaded(b), 5000)
	if err != nil {
		t.Fatal(err)
	}
	if s.SampleRate() != 44100 || s.Len() != 5*44100 {
		t.Fatalf("rate %d, length %d", s.SampleRate(), s.Len())
	}
	buf := make([]float32, 4096)
	for _, frame := range []int64{0, 1, 4095, 4096, 50000, 123457, 200000} {
		if err := s.SetPosition(frame); err != nil {
			t.Fatal(err)
		}
		n, err := s.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		if d := maxDiff(buf[:n], ref[frame*2:]); d != 0 {
			t.Errorf("seek to %d: off by up to %.4f", frame, d)
		}
	}
}

// A seek into a download cut short fails rather than claim a position whose
// frame is not there. Claiming it made the decoder read on, fail at once and
// seek again, so a truncated song repeated the seek for as long as it played:
// 18.7 GB allocated and 886 collections in 16 seconds.
func TestFLACSeekIntoCutShortDownload(t *testing.T) {
	b, err := os.ReadFile("testdata/seek.flac")
	if err != nil {
		t.Fatal(err)
	}
	d := downloaded(b[:len(b)*3/5])
	d.size = int64(len(b))
	d.err = io.ErrUnexpectedEOF
	s, err := openStream(d, 5000)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	buf := make([]float32, 4096)
	// The part that came in still plays, and still seeks.
	if err := s.SetPosition(44100); err != nil {
		t.Fatalf("seek into what came in: %v", err)
	}
	if n, err := s.Read(buf); n == 0 || err != nil {
		t.Fatalf("read after the seek: %d samples, %v", n, err)
	}
	// Past it there is nothing: the seek says so, and the stream with it.
	if err := s.SetPosition(4 * 44100); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("seek past what came in: %v", err)
	}
	if cut := s.cut(); !errors.Is(cut, io.ErrUnexpectedEOF) {
		t.Fatalf("cut=%v", cut)
	}
}

// A FLAC whose metadata block is of a length with bit 2 set plays from its
// first frame. The block's length was ORed into the 4 bytes of its header
// rather than added to them, so most of NetEase's lossless songs started 4
// bytes early, failed to decode and were skipped.
func TestFLACMetadataLength(t *testing.T) {
	b, err := os.ReadFile("testdata/seek.flac")
	if err != nil {
		t.Fatal(err)
	}
	ref := decodeAll(t, b)
	start, err := flacDataStart(downloaded(b))
	if err != nil {
		t.Fatal(err)
	}
	// The last block's header is no longer the last: a padding block of 6
	// bytes follows it.
	off := int64(4)
	for b[off]&0x80 == 0 {
		off += 4 + (int64(b[off+1])<<16 | int64(b[off+2])<<8 | int64(b[off+3]))
	}
	padded := append([]byte(nil), b[:start]...)
	padded[off] &^= 0x80
	padded = append(padded, 0x81, 0, 0, 6, 0, 0, 0, 0, 0, 0)
	padded = append(padded, b[start:]...)

	s, err := openStream(downloaded(padded), 5000)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]float32, 4096)
	n, err := s.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if d := maxDiff(buf[:n], ref); d != 0 {
		t.Errorf("off by up to %.4f", d)
	}
}

// A song plays as it streams into a file of the cache, rather than the
// app's memory, and the cache keeps it once it has all come in; one cut
// short leaves no file behind.
func TestStreamIntoCache(t *testing.T) {
	b, err := os.ReadFile("testdata/seek.mp3")
	if err != nil {
		t.Fatal(err)
	}
	half := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cut" {
			w.Header().Set("Content-Length", strconv.Itoa(len(b)))
			w.Write(b[:len(b)/2])
			w.(http.Flusher).Flush()
			<-half
			return
		}
		w.Write(b)
	}))
	defer srv.Close()
	defer close(half)
	dir := t.TempDir()
	c := NewCache(dir, 1<<30)
	ref := decodeAll(t, b)

	st := &netease.Stream{URL: srv.URL + "/whole", Size: int64(len(b)), Level: "exhigh", Type: "mp3"}
	s, err := openStream(c.download(1, st.Level, st), int64(len(ref)/2)*1000/44100)
	if err != nil {
		t.Fatal(err)
	}
	var got []float32
	buf := make([]float32, 4096)
	for {
		n, err := s.Read(buf)
		got = append(got, buf[:n]...)
		if err != nil || n == 0 {
			break
		}
	}
	s.Close()
	if d := maxDiff(got, ref); len(got) != len(ref) || d != 0 {
		t.Errorf("played %d of %d samples, off by up to %.4f", len(got), len(ref), d)
	}
	if dl, _, ok := c.lookup(1, "exhigh"); !ok {
		t.Error("not kept")
	} else {
		dl.Close()
	}

	cut := c.download(2, "exhigh", &netease.Stream{URL: srv.URL + "/cut", Size: int64(len(b)), Level: "exhigh", Type: "mp3"})
	cut.waitFor(int64(len(b) / 2))
	cut.Close()
	for start := time.Now(); time.Since(start) < 2*time.Second; time.Sleep(10 * time.Millisecond) {
		if parts, _ := filepath.Glob(filepath.Join(dir, "*.part")); len(parts) == 0 {
			break
		}
	}
	if parts, _ := filepath.Glob(filepath.Join(dir, "*.part")); len(parts) != 0 {
		t.Errorf("left %v", parts)
	}
	if _, _, ok := c.lookup(2, "exhigh"); ok {
		t.Error("kept a song cut short")
	}
}

// A second stream of the song, as transcribing an episode opens, decodes
// it as the one that plays does. Closing it leaves the download to the
// one that plays, and the one that plays closing leaves it what is in.
func TestSharedStream(t *testing.T) {
	b, err := os.ReadFile("testdata/seek.mp3")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(b) }))
	defer srv.Close()
	c := NewCache(t.TempDir(), 1<<30)
	ref := decodeAll(t, b)
	ms := int64(len(ref)/2) * 1000 / 44100
	readAll := func(s stream) []float32 {
		var got []float32
		buf := make([]float32, 4096)
		for {
			n, err := s.Read(buf)
			got = append(got, buf[:n]...)
			if err != nil || n == 0 {
				return got
			}
		}
	}

	dl := c.download(1, "exhigh", &netease.Stream{URL: srv.URL, Size: int64(len(b)), Level: "exhigh", Type: "mp3"})
	playing, err := openStream(dl, ms)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := openShared(dl, ms)
	if err != nil {
		t.Fatal(err)
	}
	if _, spec := shared.source(); spec != nil {
		t.Error("a shared decoding-only stream allocated a spectrum")
	}
	shared.Close()
	if got := readAll(playing); len(got) != len(ref) || maxDiff(got, ref) != 0 {
		t.Errorf("played %d of %d samples after the second stream closed", len(got), len(ref))
	}
	playing.Close()

	kept, _, ok := c.lookup(1, "exhigh")
	if !ok {
		t.Fatal("not kept")
	}
	playing, _ = openStream(kept, ms)
	shared, err = openShared(kept, ms)
	if err != nil {
		t.Fatal(err)
	}
	playing.Close()
	if got := readAll(shared); len(got) != len(ref) || maxDiff(got, ref) != 0 {
		t.Errorf("decoded %d of %d samples after the stream playing closed", len(got), len(ref))
	}
	shared.Close()
	if _, err := openShared(kept, ms); err == nil {
		t.Error("shared a song let go")
	}
}

// A stream whose level would lead out of the cache's folder is played but
// not kept. The level named the file, taken as the API sent it, so a level
// of "/../../x" wrote the song and its JSON beside the cache instead.
func TestCacheKeepsOnlyKnownLevels(t *testing.T) {
	b, err := os.ReadFile("testdata/seek.mp3")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(b) }))
	defer srv.Close()
	root := t.TempDir()
	dir := filepath.Join(root, "cache")
	c := NewCache(dir, 1<<30)

	dl := c.download(1, "/../../pwned", &netease.Stream{URL: srv.URL, Size: int64(len(b)), Level: "/../../pwned", Type: "mp3"})
	dl.waitFor(int64(len(b)))
	dl.Close()
	for start := time.Now(); time.Since(start) < 2*time.Second; time.Sleep(10 * time.Millisecond) {
		if parts, _ := filepath.Glob(filepath.Join(dir, "*.part")); len(parts) == 0 {
			break
		}
	}
	var outside []string
	if err := filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !e.IsDir() && filepath.Dir(path) != dir {
			outside = append(outside, path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(outside) != 0 {
		t.Errorf("wrote %v outside the cache", outside)
	}
	songs, err := c.songs()
	if err != nil {
		t.Fatal(err)
	}
	if len(songs) != 0 {
		t.Errorf("kept %v", songs)
	}
}

// A song the cache won't keep only allocates memory for the pages received.
func TestStreamSizeIsNotTrusted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("short")) }))
	defer srv.Close()
	dl := startDownload(srv.URL, 1<<40, nil, nil)
	defer dl.Close()
	dl.waitFor(math.MaxInt64)
	if n := len(dl.pages); n != 1 {
		t.Errorf("allocated %d pages for a short response", n)
	}
}

// A download that stops sending is given up on, so that the song may be
// asked for again, rather than waited on forever.
func TestStalledDownloadIsGivenUpOn(t *testing.T) {
	old := stallGap
	stallGap = 100 * time.Millisecond
	defer func() { stallGap = old }()
	// It promises a song and sends none, as a connection gone quiet does.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1024")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()

	dl := startDownload(srv.URL, 1024, nil, nil)
	defer dl.Close()
	if n := dl.waitFor(1); n != 0 {
		t.Errorf("got %d bytes", n)
	}
	if err := dl.Err(); err == nil {
		t.Error("asks for the rest, as if the connection were fine")
	}
}

// stalled starts a download of b that has its first quarter in and stalls:
// what comes next is what the test asks for, down the channel of asks.
func stalled(t *testing.T, b []byte, handle func(w http.ResponseWriter, r *http.Request)) (*download, chan string) {
	t.Helper()
	asked := make(chan string, 4)
	hold := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.Header.Get("Range")
		if r.Header.Get("Range") == "" {
			w.Write(b[:len(b)/4])
			w.(http.Flusher).Flush()
			<-hold
			return
		}
		handle(w, r)
	}))
	t.Cleanup(func() { close(hold); srv.Close() })
	dl := startDownload(srv.URL, int64(len(b)), nil, nil)
	t.Cleanup(dl.Close)
	if have := dl.waitFor(int64(len(b)) / 8); have < int64(len(b))/8 {
		t.Fatalf("%d bytes in, wanted %d", have, int64(len(b))/8)
	}
	if got := <-asked; got != "" {
		t.Fatalf("asked for %q before any seek", got)
	}
	return dl, asked
}

// A seek into a part of the song not downloaded yet asks for the song from
// there, rather than waiting for the download to reach it: the song stayed
// silent, as if paused, until the whole of it had come in.
func TestSeekAsksForThePartNotIn(t *testing.T) {
	b, err := os.ReadFile("testdata/seek.mp3")
	if err != nil {
		t.Fatal(err)
	}
	dl, asked := stalled(t, b, func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
	})
	off := int64(len(b)) * 3 / 4
	if !dl.seekTo(off) {
		t.Fatal("left the seek to wait for the download")
	}
	want := "bytes=" + strconv.FormatInt(off, 10) + "-"
	if got := <-asked; got != want {
		t.Errorf("asked for %q, wanted %q", got, want)
	}
	if have := dl.waitRange(off, off+4); have < off+4 {
		t.Fatalf("%d bytes in, wanted %d", have, off+4)
	}
	if got := dl.peek(off, 4); !bytes.Equal(got, b[off:off+4]) {
		t.Errorf("bytes at %d are %x, wanted %x", off, got, b[off:off+4])
	}
}

// Repeated seeks keep each received range and fill only the gaps before caching.
func TestSeekKeepsDownloadedBytesAndFillsCache(t *testing.T) {
	b := song(t)
	first, target, tail := int64(len(b)/4), int64(len(b)/2), int64(len(b)*3/4)
	targetEnd := target + int64(len(b)/8)
	jump := fmt.Sprintf("bytes=%d-", target)
	gap := fmt.Sprintf("bytes=%d-%d", first, target-1)
	requests := make(chan string, 8)
	fill := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rangeHeader := r.Header.Get("Range")
		requests <- rangeHeader
		switch rangeHeader {
		case "":
			w.Header().Set("Content-Length", strconv.Itoa(len(b)))
			w.Write(b[:first])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		case jump:
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", target, len(b)-1, len(b)))
			w.Header().Set("Content-Length", strconv.Itoa(len(b)-int(target)))
			w.WriteHeader(http.StatusPartialContent)
			w.Write(b[target:targetEnd])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		case gap:
			select {
			case <-fill:
			case <-r.Context().Done():
				return
			}
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
	}))
	defer srv.Close()
	c := NewCache(t.TempDir(), 1<<30)
	dl := c.download(1, "exhigh", &netease.Stream{URL: srv.URL, Size: int64(len(b)), Level: "exhigh", Type: "mp3"})
	defer dl.halt()
	request := func(want string) {
		t.Helper()
		select {
		case got := <-requests:
			if got != want {
				t.Fatalf("requested %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("did not request %q", want)
		}
	}
	request("")
	if dl.waitFor(first) != first || !dl.seekTo(target) {
		t.Fatal("could not prioritize the first seek")
	}
	request(jump)
	if dl.waitRange(target, targetEnd) != targetEnd || !dl.seekTo(tail) {
		t.Fatal("could not prioritize the second seek")
	}
	request(fmt.Sprintf("bytes=%d-", tail))
	request(gap)
	if !bytes.Equal(dl.peek(0, int(first)), b[:first]) ||
		!bytes.Equal(dl.peek(target, len(b)), b[target:targetEnd]) ||
		!bytes.Equal(dl.peek(tail, len(b)), b[tail:]) {
		t.Fatal("seeking lost bytes already downloaded")
	}
	if len(dl.peek(first, 1)) != 0 || dl.Progress() >= 1 {
		t.Fatal("treated the gap as downloaded")
	}
	if current, _, ok := c.lookup(1, "exhigh"); ok {
		current.Close()
		t.Fatal("cached a song with a missing section")
	}
	close(fill)
	request(fmt.Sprintf("bytes=%d-%d", targetEnd, tail-1))
	if dl.waitFor(math.MaxInt64) != int64(len(b)) || dl.Err() != nil {
		t.Fatalf("gap was not filled: %v", dl.Err())
	}
	kept, _, ok := c.lookup(1, "exhigh")
	if !ok {
		t.Fatal("complete song did not enter the cache")
	}
	defer kept.Close()
	if !bytes.Equal(kept.peek(0, len(b)), b) {
		t.Fatal("cached bytes differ from the original song")
	}
}

// A server that sends the whole song to a seek's ask leaves the song read
// from its start again, as it was without the seek, rather than cut off.
func TestSeekToServerThatSendsTheWholeSong(t *testing.T) {
	b, err := os.ReadFile("testdata/seek.mp3")
	if err != nil {
		t.Fatal(err)
	}
	dl, _ := stalled(t, b, func(w http.ResponseWriter, r *http.Request) { w.Write(b) })
	off := int64(len(b)) * 3 / 4
	if !dl.seekTo(off) {
		t.Fatal("left the seek to wait for the download")
	}
	if have := dl.waitFor(int64(len(b))); have != int64(len(b)) {
		t.Fatalf("%d bytes in, wanted the whole song", have)
	}
	if got := dl.peek(off, 4); !bytes.Equal(got, b[off:off+4]) {
		t.Errorf("bytes at %d are %x, wanted %x", off, got, b[off:off+4])
	}
}

// A seek leaves the current request alone while a second stream reads it.
func TestSeekWaitsWhileASecondStreamReads(t *testing.T) {
	b, err := os.ReadFile("testdata/seek.mp3")
	if err != nil {
		t.Fatal(err)
	}
	dl, _ := stalled(t, b, func(w http.ResponseWriter, r *http.Request) { w.Write(b) })
	if !dl.share() {
		t.Fatal("the song is gone")
	}
	defer dl.release()
	if dl.seekTo(int64(len(b)) * 3 / 4) {
		t.Error("interrupted the request another stream reads")
	}
}

// A song the file of the cache cannot take plays on from memory: writing to
// it took the download's lock a second time and held it for good, so the
// fetch stopped and its progress with it, and the window stopped drawing.
func TestWriteFailureMovesTheSongToMemory(t *testing.T) {
	b, err := os.ReadFile("testdata/seek.mp3")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(b) }))
	defer srv.Close()
	// A file that takes no more, as one on a full disk: closed.
	part, err := os.CreateTemp(t.TempDir(), "*.part")
	if err != nil {
		t.Fatal(err)
	}
	if err := part.Close(); err != nil {
		t.Fatal(err)
	}
	dl := startDownload(srv.URL, int64(len(b)), part, nil)
	have := make(chan int64, 1)
	go func() { have <- dl.waitFor(int64(len(b))) }()
	select {
	case n := <-have:
		if n != int64(len(b)) {
			dl.Close()
			t.Fatalf("%d of %d bytes in", n, len(b))
		}
		if got := dl.peek(0, 4); !bytes.Equal(got, b[:4]) {
			dl.Close()
			t.Fatalf("bytes at 0 are %x, wanted %x", got, b[:4])
		}
		dl.Close()
	case <-time.After(5 * time.Second):
		// The download holds its lock for good, and closing it waits too.
		t.Fatal("the fetch waits on the download's lock")
	}
}

// A seek back to the start of a song plays it from its start again, as a song
// on repeat seeks when it ends: the decoder was given a byte the seek into the
// middle had dropped, failed on its first frame, and the song was taken as cut
// off and skipped, so a song on repeat played once.
func TestMP3SeekBackToTheStart(t *testing.T) {
	b, err := os.ReadFile("testdata/seek.mp3")
	if err != nil {
		t.Fatal(err)
	}
	ref := decodeAll(t, b)
	dl, _ := stalled(t, b, func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
	})
	s, err := openMP3StreamSpectrum(dl, int64(len(ref)/2)*1000/44100, true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	buf := make([]float32, 4096)
	if _, err := s.Read(buf); err != nil {
		t.Fatal(err)
	}
	// The seek asks for the missing frames around the target.
	if err := s.SetPosition(s.frames * 3 / 4); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Read(buf); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPosition(0); err != nil {
		t.Fatalf("seek back to the start: %v", err)
	}
	n, err := s.Read(buf)
	if err != nil {
		t.Fatalf("read from the start: %v", err)
	}
	if d := maxDiff(buf[:n], ref); d > 1e-4 {
		t.Errorf("played from the start off by up to %.3f", d)
	}
}

// Returning to the beginning only needs the buffered MP3 header and frames,
// even when the URL response omitted the file size.
func TestRestartMP3WithoutSize(t *testing.T) {
	b := song(t)
	synctest.Test(t, func(t *testing.T) {
		d := downloaded(b[:len(b)/2])
		d.done, d.size, d.length = false, -1, -1
		defer d.Close()
		s, err := openMP3StreamSpectrum(d, 5000, false)
		if err != nil {
			t.Fatal(err)
		}
		result := make(chan error, 1)
		go func() { result <- s.SetPosition(0) }()
		synctest.Wait()
		select {
		case err := <-result:
			if err != nil {
				t.Fatal(err)
			}
		default:
			t.Error("returning to cached start waited for the entire song")
		}
	})
}
