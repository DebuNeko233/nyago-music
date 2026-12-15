/*
检查歌曲缓存文件边界、音质命中、队列和播放计时。只使用临时数据与仓库自带的静音音频。
*/

package player

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"netease-music-mygo/internal/features/netease"
)

func writeCacheFixture(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
}

// 清理或缩减限额时应保留未登记的普通音频。
func TestRegressionKeepUnknownAudio(t *testing.T) {
	for _, mode := range []string{"clear", "prune"} {
		t.Run(mode, func(t *testing.T) {
			c := NewCache(t.TempDir(), 1<<20)
			seedCache(t, c, 1, []byte("cache"))
			path := filepath.Join(c.dir, "my-recording.wav")
			writeCacheFixture(t, path)
			if mode == "clear" {
				c.Clear()
			} else {
				c.SetLimit(0)
			}
			if _, err := os.Stat(path); os.IsNotExist(err) {
				t.Error("unrelated recording was removed")
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// 含方括号的目录名应按字面解释，不能匹配另一个缓存根目录。
func TestRegressionLiteralRoot(t *testing.T) {
	root := t.TempDir()
	c := NewCache(filepath.Join(root, "Music[1]", "songs"), 1<<20)
	seedCache(t, c, 1, []byte("test"))
	other := filepath.Join(root, "Music1", "songs", "nyago-1234.part")
	writeCacheFixture(t, other)
	if err := os.Chtimes(other, time.Unix(1, 0), time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	c.Clear()
	if _, err := os.Stat(other); os.IsNotExist(err) {
		t.Error("file outside the configured tree was removed")
	} else if err != nil {
		t.Fatal(err)
	}
}

// 现有精确匹配的无损副本应优先于之前降级返回的标准音质。
func TestRegressionExactQuality(t *testing.T) {
	c := NewCache(t.TempDir(), 1<<20)
	for _, level := range []string{"standard", "lossless"} {
		ext := "mp3"
		if level == "lossless" {
			ext = "flac"
		}
		part := filepath.Join(c.dir, level+".part")
		writeCacheFixture(t, part)
		if _, ok := c.keep(42, "lossless", &netease.Stream{Level: level, Type: ext}, part, 7); !ok {
			t.Fatal("fixture")
		}
	}
	d, st, ok := c.lookup(42, "lossless")
	if !ok {
		t.Fatal("miss")
	}
	defer d.Close()
	if st.Level != "lossless" {
		t.Errorf("online chose %s despite exact copy", st.Level)
	}
	d2, st2, err := c.lookupOffline(42, "lossless")
	if err != nil {
		t.Fatal(err)
	}
	defer d2.Close()
	if st2.Level != "lossless" {
		t.Fatalf("offline chose %s", st2.Level)
	}
}

// 缓存刚发布便清空时，播放器取得的句柄仍能读完整首歌。
func TestRegressionPublishClear(t *testing.T) {
	c := NewCache(t.TempDir(), 1<<20)
	st := &netease.Stream{Level: "exhigh", Type: "mp3", Size: 7}
	f := c.part(st)
	if f == nil {
		t.Fatal("part")
	}
	d := newDownload("", 7, f, func(part string, n int64) (*os.File, string, error) {
		reader, temporary, err := c.publish(1, "exhigh", st, part, n)
		if temporary != "" || err != nil {
			t.Fatal("publish failed")
		}
		c.Clear()
		return reader, temporary, err
	})
	defer d.cleanupLocked()
	if err := d.writeAt([]byte("fixture"), 0); err != nil {
		t.Fatal(err)
	}
	if err := d.hand(); err != nil {
		t.Fatalf("current stream lost during reopen: %v", err)
	}
	if got := string(d.peek(0, 7)); got != "fixture" {
		t.Errorf("lost audio after clear: %q", got)
	}
}

// 暂停淡出尚未结束时恢复，后续播放仍须计时。
func TestRegressionQuickResume(t *testing.T) {
	_, p := posted()
	defer p.Close()
	now := time.Unix(100, 0)
	p.now = func() time.Time { return now }
	p.begin()
	now = now.Add(10 * time.Second)
	p.TogglePlay()
	p.TogglePlay()
	if !p.Playing() || !p.out.Playing() {
		t.Fatal("fixture did not resume")
	}
	now = now.Add(40 * time.Second)
	if got := p.heardTime(); got != 50*time.Second {
		t.Errorf("50s played, counted %s", got)
	}
}

// 电台补歌应遵从最后一次暂停或恢复操作。退出电台后，迟到的曲目不能进入队列。
func TestRegressionRadioPause(t *testing.T) {
	for _, action := range []string{"pause", "resume", "leave"} {
		t.Run(action, func(t *testing.T) {
			defer noSongSources(t)()
			c := NewCache(t.TempDir(), 1<<25)
			seedCache(t, c, 2, song(t))
			posts, p := posted()
			defer p.Close()
			p.Cache = c
			p.FetchLyrics = noTestLyrics
			var refill func([]netease.Track)
			p.AttachRadio("fm:test", func(got func([]netease.Track)) { refill = got })
			p.ended()
			if !p.awaiting || refill == nil {
				t.Fatal("not waiting")
			}
			p.TogglePlay()
			if p.Playing() {
				t.Fatal("pause ignored")
			}
			if action == "resume" {
				p.TogglePlay()
			}
			if action == "leave" {
				p.EndRadio()
			}
			refill([]netease.Track{{ID: 2}})
			if action == "leave" {
				if p.Playing() || p.Current().ID != 1 || len(p.Queue()) != 1 {
					t.Fatal("old feed changed playback")
				}
				return
			}
			pump(t, posts, "cached radio track", func() bool { return !p.Loading() })
			want := action == "resume"
			if p.Current().ID != 2 || !p.Ready() || p.Playing() != want || p.out.Playing() != want {
				t.Fatalf("refill ignored %s, song=%d playing=%v error=%s", action, p.Current().ID, p.Playing(), p.Err())
			}
		})
	}
}

// 从随机切回顺序后，预取应立即指向新顺序的下一首。
func TestRegressionShufflePrefetch(t *testing.T) {
	defer noSongSources(t)()
	_, p := posted()
	defer p.Close()
	Cue(p, []netease.Track{{ID: 1}, {ID: 2}, {ID: 3}})
	p.shuffle = true
	p.order = []int{0, 2, 1}
	p.ahead = &ahead{id: 3, level: "exhigh", ready: make(chan struct{})}
	p.SetShuffle(false)
	next, _ := p.AdjacentTracks()
	if p.ahead == nil || p.ahead.id != next.ID || next.ID != 2 {
		t.Errorf("expected prefetch for track 2, next is %d", next.ID)
	}
}

// 切换到已有歌曲文件的目录后，关闭缓存不应继续返回歌曲。
func TestRegressionDisabledCache(t *testing.T) {
	dir := t.TempDir()
	seedCache(t, NewCache(dir, 1<<20), 1, []byte("song"))
	c := NewCache(dir, 0)
	if d, _, ok := c.lookup(1, "exhigh"); ok {
		d.Close()
		t.Errorf("limit=0 still loads %d bytes", c.Size())
	}
	if d, _, err := c.lookupOffline(1, "exhigh"); err == nil {
		d.Close()
		t.Error("offline lookup ignored disabled cache")
	}
}

// 播放中断后重试期间断网，重连后点重试应重新加载，不能继续使用已失效的输出。
func TestRegressionOfflineRetryPosition(t *testing.T) {
	_, p := posted()
	defer p.Close()
	ask := songURL
	defer func() { songURL = ask; netease.SetOffline(false) }()
	songURL = func(context.Context, int64, string) (*netease.Stream, error) { return nil, netease.ErrNotLoggedIn }
	p.FetchLyrics = noTestLyrics
	p.out.Seek(25 * time.Second)
	p.out.Pause()
	p.retry(0, p.Position(), netease.ErrRiskControl)
	netease.SetOffline(true)
	p.NetworkOffline()
	netease.SetOffline(false)
	if !p.PlaybackRetryable() || p.Position() < 24*time.Second {
		t.Fatal("fixture: no retry")
	}
	if p.out != nil {
		t.Fatal("broken output survived disconnect")
	}
	p.TogglePlay()
	if !p.Loading() || p.PlaybackRetryable() || p.Position() < 24*time.Second || p.Current().ID != 1 {
		t.Errorf("reused interrupted output, loading=%v, retry still shown=%v", p.Loading(), p.PlaybackRetryable())
	}
}

// Only abandoned branded parts are disposable, including under a literal
// cache root with brackets. A stalled download keeps its own part.
func TestCacheActivePartSurvivesClear(t *testing.T) {
	c := NewCache(filepath.Join(t.TempDir(), "[music]"), 1<<20)
	f := c.part(&netease.Stream{Size: 5})
	if f == nil {
		t.Fatal("part")
	}
	d := newDownload("", 5, f, nil)
	c.trackLocked(d)
	defer d.cleanupLocked()
	for _, name := range []string{f.Name(), "nyago-42.part", "recording.part", "7-exhigh.wav"} {
		path := name
		if !filepath.IsAbs(path) {
			path = filepath.Join(c.dir, name)
			writeCacheFixture(t, path)
		}
		if err := os.Chtimes(path, time.Unix(1, 0), time.Unix(1, 0)); err != nil {
			t.Fatal(err)
		}
	}
	c.Clear()
	for _, name := range []string{filepath.Base(f.Name()), "recording.part", "7-exhigh.wav"} {
		if _, err := os.Stat(filepath.Join(c.dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(c.dir, "nyago-42.part")); !os.IsNotExist(err) {
		t.Fatal("abandoned part survived clear")
	}
}
