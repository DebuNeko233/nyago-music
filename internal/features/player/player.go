/*
管理播放队列、音频加载和控制状态，协调预取、播放模式及生命周期事件。
*/

package player

import (
	"cmp"
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"

	"netease-music-mygo/internal/features/lyrics"
	"netease-music-mygo/internal/features/netease"
)

// asker says where a track streams from, at a level.
type asker func(ctx context.Context, id int64, level string) (*netease.Stream, error)

// songURL is where a track streams from: what the API says, or what the
// tests serve. A load takes it here, on the main thread, as its goroutine
// outlives the call that started it.
var songURL asker = netease.SongURLContext

// lyricsOf is the words of a track: what the API says, or what the tests
// serve. Taken on the main thread for the same reason as songURL.
var lyricsOf = netease.LyricsContext

type RepeatMode int

const (
	RepeatOff RepeatMode = iota
	RepeatAll
	RepeatOne
)

// PlayEnd says why a play session ended, without inferring it from position.
type PlayEnd string

const (
	MovedOn     PlayEnd = "ui"
	Playthrough PlayEnd = "playend"
	Interrupted PlayEnd = "interrupt"
	Exception   PlayEnd = "exception"
)

// PlaySource identifies the list a queue came from. Unknown fields stay empty
// and are omitted from play logs.
type PlaySource struct {
	Source string
	ID     int64
	Alg    string
}

// PlaybackEvent describes an actual playback session. Started follows the
// first successful audio start, including each repeat; End is empty for it.
type PlaybackEvent struct {
	Track    netease.Track
	Source   PlaySource
	Started  bool
	End      PlayEnd
	Position time.Duration
	Played   time.Duration
	Bitrate  int // kilobits per second, zero if unknown
	Level    string
}

// Player plays a queue of tracks. Its methods run on the main thread;
// loading happens on goroutines, whose results post brings back there.
type Player struct {
	// Failure causes survive a connection change; their display text does not.
	offlineAudioError, offlineLyricsError bool
	retrying                              bool
	lyricsErr                             string
	post                                  func(func())
	postResource                          func(func(), func())
	offMedia                              func()
	closed                                bool
	// Quality returns the stream level to load, as the settings say.
	Quality func() string
	// Normalize reports whether to even out the loudness of tracks, as
	// the settings say.
	Normalize func() bool
	// RestartOnPrevious reads the preference at command time. Enabled if unset.
	RestartOnPrevious func() bool
	// Cache keeps the songs played, if set.
	Cache *Cache
	// LocalPath resolves a library ID on the main thread before a worker opens it.
	LocalPath func(int64) string
	// LocalLyrics captures the selected match on the main thread and returns
	// a loader that may read its cached lyrics on a worker.
	LocalLyrics func(netease.Track) func() (original, translation, words string)
	// LocalMissing is called on the main thread when a library file cannot be opened.
	LocalMissing func(int64)
	// FetchLyrics optionally supplies persistent lyrics; captured per load.
	FetchLyrics func(int64) (string, string, string, error)
	// FetchCachedLyrics may post fresher lyrics while returning the cached source.
	// Its refresh callback runs on the player thread.
	FetchCachedLyrics func(context.Context, int64, func([]lyrics.Line, lyrics.Display)) (string, string, string, error)
	// Changed, if set, hears that what plays, where it is or whether it
	// plays or its playback mode changed.
	Changed func()
	// Playback, if set, hears when a song actually starts and why its play
	// session ends. Pausing and seeking do not end that session.
	Playback func(PlaybackEvent)

	queue             []netease.Track
	order             []int  // the queue's indices in play order: shuffled or not
	queueRevision     uint64 // changes when the queue or its order changes
	at                int    // where in order the current track is, -1 for none
	step              int    // the latest move in play order: 1 on, -1 back, 0 undirected
	skipDirection     int    // unavailable-track search: -1 after Prev, forward for other selections
	shuffle           bool
	repeat            RepeatMode
	volume            float64
	temporaryAnchor   int
	temporaryPosition time.Duration
	// systemVolume is set while the system's mixer holds the listener's
	// volume: what plays then carries only the track's gain and the fades,
	// as the mixer applies the volume itself.
	systemVolume bool

	// A radio goes on with the tracks its feed gives, as the queue nears
	// its end, for as long as nothing else is played.
	radio    string
	feed     func(got func([]netease.Track))
	radioGen int  // counts radios, to drop what an old one gives
	feeding  bool // the feed is asked
	awaiting bool // at the queue's end, for what the feed gives

	track       *netease.Track
	artwork     []byte // preserve the current cover when the decoder supplies missing duration
	source      PlaySource
	active      bool
	heardSince  time.Time
	played      time.Duration
	now         func() time.Time
	out         *audio.Player
	stream      stream
	info        *netease.Stream // what the current track streams
	fade        fader
	gain        float64 // the current track's normalizing gain
	loading     bool
	buffering   bool // a cache miss needs remote audio
	playing     bool // what the listener wants: false while paused
	err         string
	gen         int // counts loads, to drop the results of stale ones
	lyricCancel context.CancelFunc
	loadCancel  context.CancelFunc // current audio load, through decoder/output ownership
	// cacheChanging is set while the song cache's folder moves: nothing
	// loads meanwhile, and what plays is let go of.
	cacheChanging bool

	// ahead is the next track's cached audio or playback URL.
	ahead *ahead
	// tries counts the times the current track was tried again, as its load
	// failed, or its download was cut off: it starts over with another
	// track, so that a song that keeps breaking off is left where it is.
	tries int

	lyrics                                      []lyrics.Line
	lyricsLoaded                                bool
	lyricScript, lyricTranslationScript         lyrics.Script
	lyricRevision                               uint64
	lyricDisplay                                lyrics.Display
	pureLyricDisplay                            lyrics.Display
	pureLyricScript, pureLyricTranslationScript lyrics.Script
	lyricBusy, coverBusy, coverLoaded           bool
	lyricFailure, coverFailure                  error

	// pending holds a seek asked for while the track loads.
	pending time.Duration
	// A seek playing fades out, then lands, then fades in: meanwhile the
	// position is where it goes.
	seeking      bool
	seekTo       time.Duration
	seekGen      int
	seekRevision uint64
}

// ahead prepares a track while the one before it plays. It claims the lookup
// before asking for the URL so playback can reuse the request.
type ahead struct {
	id     int64
	level  string
	state  atomic.Uint32
	ready  chan struct{} // closed when dl, info and err can be read
	remote chan struct{} // closed after a cache miss, before requesting its URL
	dl     *download
	info   *netease.Stream
	err    error
	ctx    context.Context
	stop   context.CancelFunc
}

const (
	aheadWaiting uint32 = iota
	aheadStarted
	aheadCanceled
)

func New(post func(func()), resources ...func(func(), func())) *Player {
	resource := func(fn, _ func()) { post(fn) }
	if len(resources) != 0 {
		resource = resources[0]
	}
	p := &Player{post: post, postResource: resource, at: -1, volume: 0.8, gain: 1}
	// Music, mixed far enough ahead to play on while macOS keeps the app
	// waiting, as it does while its appearance changes.
	audio.SetLatency(audio.LatencyPlayback)
	// The media keys, and the controls of Control Center.
	p.offMedia = mygo.NowPlaying.OnCommand(func(cmd mygo.MediaCommand, pos time.Duration) {
		if p.closed {
			return
		}
		switch cmd {
		case mygo.MediaPlay, mygo.MediaPause:
			if (cmd == mygo.MediaPlay) != p.playing {
				p.TogglePlay()
			}
		case mygo.MediaNext:
			p.Next()
		case mygo.MediaPrevious:
			p.Prev()
		case mygo.MediaSeek:
			p.Seek(pos)
		}
		p.post(func() {})
	})
	return p
}

// Close releases the audio output and system controls on the owner thread.
// Pending loads use postResource to close their decoder if dispatch has ended.
func (p *Player) Close() {
	if p.closed {
		return
	}
	p.closed = true
	if p.offMedia != nil {
		p.offMedia()
		p.offMedia = nil
	}
	p.pause()
	p.dropAhead()
	p.cancelAudioLoad()
	p.gen++
	p.seekGen++
	p.playing, p.loading = false, false
	if p.out != nil {
		p.out.Pause()
		p.out.Close()
	}
	p.out, p.stream, p.info = nil, nil, nil
	p.fade.attach(nil, 1)
	p.Changed, p.Playback = nil, nil
}

// sync shows the system, and Changed, where playback is.
func (p *Player) sync() {
	if p.Changed != nil {
		defer p.Changed()
	}
	if p.track == nil {
		mygo.NowPlaying.Clear()
		return
	}
	state := mygo.PlaybackPaused
	if p.playing && !p.cacheChanging {
		state = mygo.PlaybackPlaying
	}
	mygo.NowPlaying.SetPlayback(state, p.Position())
}

// announce shows the system the track, and its cover once loaded.
func (p *Player) announce(t *netease.Track, artwork []byte) {
	p.artwork = artwork
	state := mygo.PlaybackPaused
	if p.playing && !p.cacheChanging {
		state = mygo.PlaybackPlaying
	}
	mygo.NowPlaying.Set(mygo.NowPlayingInfo{
		Title:    t.Name,
		Artist:   t.ArtistNames(),
		Album:    t.Album.Name,
		Artwork:  artwork,
		Duration: t.Length(),
		Position: p.Position(),
		State:    state,
		Commands: mygo.MediaPlay | mygo.MediaPause | mygo.MediaNext | mygo.MediaPrevious | mygo.MediaSeek,
	})
}

func (p *Player) ended() {
	p.finish(Playthrough)
	if p.hasTemporary() {
		if p.at+1 < len(p.order) || p.feed != nil || p.repeat == RepeatAll && len(p.order) > 1 {
			p.Next()
		} else {
			p.stopTemporary()
		}
		return
	}
	if p.repeat == RepeatOne {
		p.out.Seek(0)
		p.out.Play()
		p.begin()
		return
	}
	if p.at+1 >= len(p.order) && p.feed != nil {
		p.awaitFeed()
		return
	}
	if p.at+1 >= len(p.order) && p.repeat == RepeatOff {
		p.playing = false
		p.sync()
		return
	}
	p.Next()
}

// PlayQueue replaces the queue with tracks and plays the one at start.
func (p *Player) PlayQueue(tracks []netease.Track, start int) {
	p.PlayQueueFrom(tracks, start, PlaySource{})
}

// PlayQueueFrom plays a queue and carries where it came from into play logs.
func (p *Player) PlayQueueFrom(tracks []netease.Track, start int, source PlaySource) {
	p.playQueue(tracks, max(start, 0), source)
}

// AppendQueue completes a source snapshot only while the queue is unchanged.
// It reuses the radio's batch deduplication without attaching a radio or restarting audio.
func (p *Player) AppendQueue(tracks []netease.Track, revision uint64) bool {
	if revision != p.queueRevision || len(p.queue) == 0 || p.feed != nil || p.hasTemporary() {
		return false
	}
	before := len(p.order)
	p.appendTracks(tracks)
	if len(p.order) != before {
		if p.shuffle {
			upcoming := p.order[p.at+1:]
			rand.Shuffle(len(upcoming), func(i, j int) { upcoming[i], upcoming[j] = upcoming[j], upcoming[i] })
		}
		if !p.cacheChanging {
			p.prefetch(p.at + 1)
		}
		p.sync()
	}
	return true
}

// QueuePosition finds a song anywhere in play order, preferring the current
// or first upcoming entry over a played one. It returns -1 if absent.
func (p *Player) QueuePosition(key int64) int {
	at := min(max(p.at, 0), len(p.order))
	if position := p.queuePosition(key, at, len(p.order)); position >= 0 {
		return position
	}
	return p.queuePosition(key, 0, at)
}

func (p *Player) queuePosition(key int64, start, end int) int {
	if key != 0 {
		for i := start; i < end; i++ {
			if p.queue[p.order[i]].Key() == key {
				return i
			}
		}
	}
	return -1
}

// Enqueue adds a song after the current song or at the end of play order.
// Existing local entries are reused even after they have played.
func (p *Player) Enqueue(track netease.Track, next bool) {
	if len(p.order) == 0 {
		p.PlayQueue([]netease.Track{track}, 0)
		return
	}
	position := p.QueuePosition(track.Key())
	if position >= 0 && (position >= p.at || track.IsLocal()) {
		if position < p.at {
			p.endRadio()
			p.at--
		} else if !next || position <= p.at+1 {
			return
		}
		target := len(p.order) - 1
		if next {
			target = p.at + 1
		}
		p.moveQueueEntry(position, target)
		p.queueEdited()
		return
	}
	p.endRadio()
	index := len(p.queue)
	p.queue = append(p.queue, track)
	if next {
		p.order = slices.Insert(p.order, p.at+1, index)
	} else {
		p.order = append(p.order, index)
	}
	p.queueEdited()
}

func (p *Player) moveQueueEntry(from, to int) {
	if from != to {
		index := p.order[from]
		order := slices.Delete(slices.Clone(p.order), from, from+1)
		p.order = slices.Insert(order, to, index)
	}
}

// RemoveQueueEntry removes the indexed entry and keeps the current track playing.
func (p *Player) RemoveQueueEntry(index int) {
	position := slices.Index(p.order, index)
	if position < 0 || position == p.at {
		return
	}
	if p.hasTemporary() {
		switch {
		case p.temporaryAnchor == index:
			p.temporaryAnchor = -1
		case p.temporaryAnchor > index:
			p.temporaryAnchor--
		}
	}
	p.queue, p.order = p.withoutQueueEntry(position)
	if position < p.at {
		p.at--
	}
	p.queueEdited()
}

func (p *Player) queueEdited() {
	p.queueRevision++
	if !p.cacheChanging {
		p.prefetch(p.at + 1)
	}
	p.sync()
}

// UpdateLocalTracks keeps the queue display and next loads in sync after a
// batch relink. The index replaces one full queue scan per changed song.
func (p *Player) UpdateLocalTracks(tracks []netease.Track) {
	updates := make(map[int64]netease.Track, len(tracks))
	for _, track := range tracks {
		if track.IsLocal() {
			updates[track.LocalID] = track
		}
	}
	if len(updates) == 0 {
		return
	}
	changed := false
	for i := range p.queue {
		if track, ok := updates[p.queue[i].LocalID]; ok && !p.queue[i].Temporary {
			p.queue[i] = track
			changed = true
		}
	}
	if p.track != nil && !p.track.Temporary {
		if track, ok := updates[p.track.LocalID]; ok {
			p.track = &track
			if p.lyricsLoaded {
				p.preparePureLyrics()
			}
		}
	}
	if changed {
		p.queueRevision++
		p.sync()
	}
}

// PlayShuffledFrom shuffles a queue and carries its source into play logs.
func (p *Player) PlayShuffledFrom(tracks []netease.Track, source PlaySource) {
	if len(tracks) == 0 {
		return
	}
	p.shuffle = true
	p.playQueue(tracks, -1, source)
}

func (p *Player) playQueue(tracks []netease.Track, start int, source PlaySource) {
	if len(tracks) == 0 {
		return
	}
	p.finish(MovedOn)
	p.source = source
	p.endRadio()
	p.step = 0
	p.queueRevision++
	start = min(start, len(tracks)-1)
	p.queue = append([]netease.Track(nil), tracks...)
	p.order = make([]int, len(p.queue))
	for i := range p.order {
		p.order[i] = i
	}
	if p.shuffle {
		p.shuffleOrder(start)
		p.load(0, 1)
		return
	}
	p.load(max(start, 0), 1)
}

// PlayRadio plays tracks in their order, then goes on with those feed
// gives as the queue nears its end, until something else is played. The
// radio's name says which it is. feed calls got on the main thread.
func (p *Player) PlayRadio(name string, tracks []netease.Track, feed func(got func([]netease.Track))) {
	if len(tracks) == 0 {
		return
	}
	// An explicit seed keeps its origin; only the radio's own tracks use FM.
	source := p.source
	if source.Source == "" {
		source.Source = "fm"
	}
	shuffle := p.shuffle
	p.shuffle = false
	p.PlayQueueFrom(tracks, 0, source)
	p.shuffle = shuffle
	p.AttachRadio(name, feed)
}

// RadioFrom makes the track playing the first of a radio's queue, which
// goes on with tracks, then with those feed gives: without starting it
// over.
func (p *Player) RadioFrom(name string, tracks []netease.Track, feed func(got func([]netease.Track))) {
	if p.track == nil {
		return
	}
	p.queue, p.order, p.at = []netease.Track{*p.track}, []int{0}, 0
	p.queueRevision++
	if p.source.Source == "" {
		p.source.Source = "fm"
	}
	p.step = 0
	p.skipDirection = 1
	p.appendTracks(tracks)
	if p.shuffle {
		// The current track stays first; the radio's order must agree
		// with the shuffle mode the listener sees.
		p.shuffleOrder(0)
	}
	p.AttachRadio(name, feed)
}

// AttachRadio makes the queue the radio name's, which feed goes on with,
// as after restoring a session that played it.
func (p *Player) AttachRadio(name string, feed func(got func([]netease.Track))) {
	p.endRadio()
	p.radio, p.feed = name, feed
	p.refill()
}

// EndRadio stops the radio playing: the song playing plays on, but the
// songs the radio queued after it go, and it adds no more.
func (p *Player) EndRadio() {
	if p.radio == "" && p.feed == nil {
		return
	}
	awaiting := p.awaiting
	p.endRadio()
	if p.at >= 0 && p.at+1 < len(p.order) {
		kept := make([]netease.Track, p.at+1)
		if p.hasTemporary() {
			p.temporaryAnchor = slices.Index(p.order[:p.at+1], p.temporaryAnchor)
		}
		for i, k := range p.order[:p.at+1] {
			kept[i] = p.queue[k]
		}
		p.queue, p.order = kept, make([]int, len(kept))
		p.queueRevision++
		for i := range p.order {
			p.order[i] = i
		}
	}
	if awaiting {
		// At its end, waiting for more: nothing plays on.
		p.playing = false
		p.sync()
	}
}

func (p *Player) endRadio() {
	p.radioGen++
	p.radio, p.feed, p.feeding, p.awaiting = "", nil, false, false
}

// Radio returns the name of the radio playing, or "".
func (p *Player) Radio() string { return p.radio }

// refill asks the radio for more once the queue is near its end.
func (p *Player) refill() {
	if p.feed == nil || p.feeding || p.at < len(p.order)-2 {
		return
	}
	p.feeding = true
	gen := p.radioGen
	p.feed(func(more []netease.Track) {
		if gen != p.radioGen {
			return
		}
		p.feeding = false
		p.appendTracks(more)
		switch {
		case !p.awaiting:
		case p.at+1 < len(p.order):
			p.awaiting = false
			p.step = 1
			// The feed arrives after its seed; its tracks belong to this radio.
			p.source = PlaySource{Source: "fm"}
			p.loadWithIntent(p.at+1, 1, p.playing)
		default:
			// The radio has nothing more: it stops at its end.
			if p.hasTemporary() {
				p.stopTemporary()
			}
			p.awaiting, p.playing = false, false
			p.err = "电台暂时没有更多歌曲"
			p.sync()
		}
	})
}

// awaitFeed waits at the end of a radio's queue for what its feed gives.
func (p *Player) awaitFeed() {
	p.awaiting = true
	p.refill()
}

// appendTracks adds tracks to the end of the queue, but those in it.
func (p *Player) appendTracks(tracks []netease.Track) {
	before := len(p.queue)
	in := make(map[int64]bool, len(p.queue))
	for _, t := range p.queue {
		in[t.Key()] = true
	}
	for _, t := range tracks {
		if !in[t.Key()] {
			in[t.Key()] = true
			p.order = append(p.order, len(p.queue))
			p.queue = append(p.queue, t)
		}
	}
	if len(p.queue) != before {
		p.queueRevision++
	}
}

// shuffleOrder keeps first at the head, or allows any head when first is -1.
func (p *Player) shuffleOrder(first int) {
	rand.Shuffle(len(p.order), func(i, j int) { p.order[i], p.order[j] = p.order[j], p.order[i] })
	for i, v := range p.order {
		if v == first {
			p.order[0], p.order[i] = p.order[i], p.order[0]
		}
	}
}

func (p *Player) ToggleShuffle() {
	p.SetShuffle(!p.shuffle)
}

// SetShuffle changes the mode without moving the current song. Selecting the
// active mode leaves the existing traversal order and queue revision intact.
func (p *Player) SetShuffle(enabled bool) {
	if p.shuffle == enabled {
		return
	}
	p.shuffle = enabled
	if len(p.order) > 0 {
		p.queueRevision++
		cur := p.order[max(p.at, 0)]
		if p.shuffle {
			p.shuffleOrder(cur)
			p.at = 0
		} else {
			for i := range p.order {
				p.order[i] = i
			}
			p.at = cur
		}
		if p.out != nil && !p.loading && !p.cacheChanging {
			p.prefetch(p.at + 1)
		} else {
			p.dropAhead()
		}
	}
	if p.Changed != nil {
		p.Changed()
	}
}

func (p *Player) CycleRepeat() { p.SetRepeat((p.repeat + 1) % 3) }

// SetRepeat selects a supported repeat mode without restarting playback.
func (p *Player) SetRepeat(mode RepeatMode) {
	if mode < RepeatOff || mode > RepeatOne || mode == p.repeat {
		return
	}
	p.repeat = mode
	if p.Changed != nil {
		p.Changed()
	}
}

// Current returns the track playing or loading, or nil.
func (p *Player) Current() *netease.Track { return p.track }

// Queue returns the read-only tracks queued, in the order they were given.
func (p *Player) Queue() []netease.Track { return p.queue }

// Playing reports what the listener wants: false while paused.
func (p *Player) Playing() bool { return p.playing }

// Loading reports whether the current track is still loading.
func (p *Player) Loading() bool { return p.loading || p.awaiting }

// Buffering excludes looking up and opening complete cached audio. Loading
// remains true during that work, so controls still wait until audio is ready.
func (p *Player) Buffering() bool {
	return p.awaiting || p.loading && (p.buffering || p.cacheChanging)
}

// Ready reports whether the current track has loaded, to play.
func (p *Player) Ready() bool { return p.out != nil }

// Err returns why the current track did not play, or "".
func (p *Player) Err() string {
	if p.offlineAudioError && !netease.Offline() {
		return "播放中断"
	}
	return p.err
}

// PlaybackRetryable offers an explicit restart after reconnecting; a system
// event alone never starts audio or moves the listener's saved position.
func (p *Player) PlaybackRetryable() bool {
	return p.offlineAudioError && !netease.Offline() && !p.Loading() && !p.cacheChanging
}

// Stream returns what the current track streams, once loaded, or nil.
func (p *Player) Stream() *netease.Stream { return p.info }

func (p *Player) Shuffle() bool      { return p.shuffle }
func (p *Player) Repeat() RepeatMode { return p.repeat }

// Lyrics returns the current track's lyrics, and whether they have loaded.
func (p *Player) Lyrics() ([]lyrics.Line, bool) { return p.lyrics, p.lyricsLoaded }

func (p *Player) LyricsDisplay() (lyrics.Display, bool) { return p.lyricDisplay, p.lyricsLoaded }

// LyricLanguage is computed when the current lyrics change.
func (p *Player) LyricLanguage() string { return p.lyricScript.Language() }

func (p *Player) LyricScripts() (original, translation lyrics.Script) {
	return p.lyricScript, p.lyricTranslationScript
}

// Downloaded returns the share of the current track downloaded so far, or
// false before it has started to.
func (p *Player) Downloaded() (float64, bool) {
	if p.stream == nil {
		return 0, false
	}
	dl, _ := p.stream.source()
	return dl.Progress(), true
}

// Audio is the current track's sound decoded apart from what plays:
// interleaved stereo at its rate, read as it downloads.
type Audio interface {
	SampleRate() int
	Channels() int
	Read(dst []float32) (int, error)
	// SetPosition goes to a frame, of SampleRate a second.
	SetPosition(frame int64) error
	Close() error
}

// AudioOpener returns a function that opens the current track's sound again
// for decoding apart from playback, as for transcribing an episode. Call it
// on a worker: opening reads the first bytes and may wait for the network.
// The audio shares the download and must be closed when done.
func (p *Player) AudioOpener() (open func() (Audio, error), err error) {
	if p.stream == nil || p.track == nil {
		return nil, errors.New("player: nothing loaded")
	}
	dl, _ := p.stream.source()
	duration := p.track.Duration
	return func() (Audio, error) { return openShared(dl, duration) }, nil
}

// PlayOrder returns the read-only queue indices in play order, and where the
// current track is among them, -1 for none.
func (p *Player) PlayOrder() ([]int, int) { return p.order, p.at }

// AdjacentTracks returns the neighboring tracks in play order.
// At the end of a radio, Next must wait for the feed.
func (p *Player) AdjacentTracks() (next, prev *netease.Track) {
	if p.at < 0 || p.at >= len(p.order) {
		return nil, nil
	}
	if at := p.nextIndex(); at >= 0 {
		next = &p.queue[p.order[at]]
	}
	return next, &p.queue[p.order[p.prevIndex()]]
}

// StepDirection is the latest move in play order: 1 forward, -1 backward,
// or 0 for a replacement or reselecting the same entry. Record it before
// loading, while the old position is known; song IDs can repeat, and
// two-song steps are ambiguous.
func (p *Player) StepDirection() int { return p.step }

func (p *Player) Next() {
	if len(p.order) == 0 {
		return
	}
	at := p.nextIndex()
	if at < 0 {
		p.finish(MovedOn)
		if p.feed == nil {
			p.stopTemporary()
			return
		}
		p.stop()
		p.playing = true
		p.awaitFeed()
		return
	}
	p.step = 1
	p.load(at, 1)
}

func (p *Player) nextIndex() int {
	if at := p.at + 1; at < len(p.order) {
		return at
	}
	if p.feed != nil {
		return -1
	}
	if len(p.order) == 1 && p.hasTemporary() {
		return -1
	}
	return 0
}

// Prev restarts the current song once three seconds in. Position already
// reflects a pending seek, so another press can skip even during fade-out.
func (p *Player) Prev() {
	if p.track != nil && !p.awaiting && p.err == "" && p.Position() >= 3*time.Second &&
		(p.RestartOnPrevious == nil || p.RestartOnPrevious()) {
		p.Seek(0)
		return
	}
	p.SkipPrevious()
}

// SkipPrevious moves directly to the preceding entry, as a cover swipe does.
func (p *Player) SkipPrevious() {
	if len(p.order) == 0 {
		return
	}
	p.step = -1
	p.load(p.prevIndex(), -1)
}

func (p *Player) prevIndex() int {
	if p.at > 0 {
		return p.at - 1
	}
	return len(p.order) - 1
}

// Jump plays the queue's track i.
func (p *Player) Jump(i int) {
	for k, v := range p.order {
		if v == i {
			p.step = cmp.Compare(k, p.at)
			p.load(k, 1)
			return
		}
	}
}

// TogglePlay pauses, fading out, or plays, fading in.
func (p *Player) TogglePlay() {
	if p.cacheChanging || p.awaiting || p.retrying {
		if len(p.order) == 0 {
			return
		}
		// Waiting for the next usable output: leave the old one stopped.
		p.playing = !p.playing
		p.sync()
		return
	}
	if p.out == nil {
		switch {
		case p.loading:
			// It plays once loaded, or not.
			p.playing = !p.playing
			p.sync()
		case len(p.order) > 0:
			p.tries = 0
			p.loadSkipping(max(p.at, 0), 0, true, p.pending)
		}
		return
	}
	out := p.out
	if p.playing {
		p.pause()
		p.playing = false
		p.fade.fade(0, fadeOut, func() {
			p.post(func() {
				if p.out == out && !p.playing {
					out.Pause()
					p.sync()
				}
			})
		})
		p.sync()
		return
	}
	p.playing = true
	if !p.seeking && !out.Playing() {
		duration := out.Duration()
		if duration <= 0 {
			duration = p.Duration()
		}
		if duration > 0 && out.Position() >= duration-time.Second {
			out.Seek(0)
			p.pause()
		}
		out.Play()
	}
	if !p.seeking {
		// A quick resume can reverse the fade before the output pauses.
		// The listening clock was already paused in either case.
		p.begin()
	}
	p.fade.fade(1, fadeIn, nil)
	// A session picked up again was loaded paused: its next track may
	// still be fetched while this one plays.
	p.prefetch(p.at + 1)
	p.sync()
}

// seekGap is how long a seek waits for what plays to fade out, which the
// audio player does over 5 ms, as it pauses: within the next buffer or
// two it sends the system.
const seekGap = 30 * time.Millisecond

// SeekRevision changes for explicit seeks, including media controls and
// seeks made before the audio output is available.
func (p *Player) SeekRevision() uint64 { return p.seekRevision }

// Seek moves to t. Playing, it pauses and plays again around the jump,
// which the audio player fades over a few milliseconds, rather than
// cutting from one sound to the other with a click.
func (p *Player) Seek(t time.Duration) {
	p.seekRevision++
	if p.out == nil {
		p.pending = t
		if p.track != nil {
			p.sync()
		}
		return
	}
	out := p.out
	// Paused, it jumps at once; but a seek on its way paused it only for
	// the jump, and this one takes its place, playing on from there.
	if !out.Playing() && !p.seeking {
		out.Seek(t)
		p.sync()
		return
	}
	p.seekGen++
	gen := p.seekGen
	p.pause()
	p.seeking, p.seekTo = true, t
	out.Pause()
	time.AfterFunc(seekGap, func() {
		p.post(func() {
			if gen != p.seekGen || p.out != out {
				return
			}
			p.seeking = false
			out.Seek(t)
			if p.playing || !p.fade.silent() {
				out.Play()
			}
			if p.playing {
				p.begin()
			}
			p.sync()
		})
	})
	p.sync()
}

func (p *Player) SetVolume(v float64) {
	p.volume = v
	p.applyGain()
}

// SetSystemVolume tells the player whether the system's mixer applies the
// listener's volume. It does once the system holds a volume for the app, as
// the Windows mixer and PulseAudio do: the player then leaves the volume out
// of what it mixes, keeping only the track's gain and the fades, so that it
// plays as loud as the mixer shows rather than at both volumes together.
func (p *Player) SetSystemVolume(on bool) {
	p.systemVolume = on
	p.applyGain()
}

// applyGain sets the volume of what plays: the listener's, and the track's
// gain, if normalizing. The listener's volume is the amplitude itself, the
// number the slider shows, which is the number the system's mixer shows for
// the app as well.
func (p *Player) applyGain() {
	g := 1.0
	if !p.systemVolume {
		g = p.volume
	}
	if p.Normalize != nil && p.Normalize() {
		g *= p.gain
	}
	p.fade.setGain(g)
}

// normPreamp lifts normalized tracks, which NetEase brings to the quiet
// loudness of ReplayGain, nearer to how loud music plays elsewhere.
const normPreamp = 4

// normGain is the gain that brings a track as loud as others, as NetEase
// measured it, but never so loud that its peaks would clip.
func normGain(st *netease.Stream) float64 {
	if st == nil || st.Gain == 0 && st.Peak == 0 {
		return 1
	}
	g := math.Pow(10, (st.Gain+normPreamp)/20)
	if st.Peak > 0 {
		g = min(g, 1/st.Peak)
	}
	return g
}

func (p *Player) Position() time.Duration {
	switch {
	case p.out == nil:
		return p.pending
	case p.seeking:
		return p.seekTo
	}
	return p.out.Position()
}

func (p *Player) Duration() time.Duration {
	if p.track == nil {
		return 0
	}
	return p.track.Length()
}

// Levels returns the spectrum of what plays now.
func (p *Player) Levels() ([Bands]float32, bool) {
	spec, frame := p.spectrumAtPosition()
	m, ok := spec.at(frame)
	return m.bands, ok
}

// DetailedLevels returns the 64-band spectrum at the playhead.
func (p *Player) DetailedLevels() ([DetailBands]float32, bool) {
	if p.seeking {
		return [DetailBands]float32{}, false
	}
	spec, frame := p.spectrumAtPosition()
	m, ok := spec.at(frame)
	return m.detail, ok
}

func (p *Player) spectrumAtPosition() (*spectrum, int64) {
	if p.stream == nil || p.out == nil || !p.playing {
		return nil, 0
	}
	_, spec := p.stream.source()
	frame := int64(p.Position().Seconds() * float64(p.stream.SampleRate()))
	return spec, frame
}

func (p *Player) stop() {
	p.dropAhead()
	p.cancelAudioLoad()
	if out := p.out; out != nil {
		// Paused first, it fades out over a few milliseconds, rather than
		// stopping with a click.
		out.Pause()
		time.AfterFunc(100*time.Millisecond, out.Close)
	}
	p.out, p.stream, p.info = nil, nil, nil
	p.seeking = false
	p.fade.attach(nil, 1)
	p.gen++ // Invalidate all pending callbacks.
	// Invalidated metadata callbacks cannot clear their own busy flags later.
	p.lyricBusy, p.coverBusy = false, false
}

// Cancelling the download wakes an in-flight decoder Read. Closing only the
// output would leave its worker waiting for that Read before closing the source.
func (p *Player) cancelAudioLoad() {
	if p.lyricCancel != nil {
		p.lyricCancel()
		p.lyricCancel = nil
	}
	if p.loadCancel != nil {
		p.loadCancel()
		p.loadCancel = nil
	}
	if p.stream != nil {
		if dl, _ := p.stream.source(); dl != nil {
			dl.Close()
		}
	}
}

// begin starts or resumes a play session only after audio is ready to be heard.
func (p *Player) begin() {
	if p.track == nil {
		return
	}
	p.resume()
	if p.active {
		return
	}
	p.active = true
	p.played = 0
	source := p.source
	if source.Alg == "" {
		source.Alg = p.track.Alg
	}
	bitrate, level := p.quality()
	p.emit(PlaybackEvent{Track: *p.track, Source: source, Started: true, Bitrate: bitrate, Level: level})
}

// heardTime excludes pauses, seeks and loading from the reported listening time.
func (p *Player) heardTime() time.Duration {
	heard := p.played
	if !p.heardSince.IsZero() {
		heard += p.time().Sub(p.heardSince)
	}
	return heard
}

func (p *Player) time() time.Time {
	if p.now != nil {
		return p.now()
	}
	return time.Now()
}

func (p *Player) resume() {
	p.heardSince = p.time()
}

func (p *Player) pause() {
	if !p.active {
		return
	}
	p.played = p.heardTime()
	p.heardSince = time.Time{}
}

// finish closes the current session with the transition's actual cause.
func (p *Player) finish(end PlayEnd) {
	if !p.active || p.track == nil {
		return
	}
	p.pause()
	p.active = false
	source := p.source
	if source.Alg == "" {
		source.Alg = p.track.Alg
	}
	bitrate, level := p.quality()
	p.emit(PlaybackEvent{Track: *p.track, Source: source, End: end,
		Position: p.Position(), Played: p.played, Bitrate: bitrate, Level: level})
}

// quality reports the actual stream selected for this session.
func (p *Player) quality() (int, string) {
	if p.info == nil {
		return 0, ""
	}
	return p.info.Bitrate / 1000, p.info.Level
}

func (p *Player) emit(event PlaybackEvent) {
	if p.Playback != nil {
		p.Playback(event)
	}
}

// Finish closes an active session without moving its position, as on exit.
func (p *Player) Finish() { p.finish(Interrupted) }

// load plays the track at order[at], skipping those that cannot play.
func (p *Player) load(at, direction int) {
	p.loadWithIntent(at, direction, true)
}

func (p *Player) loadWithIntent(at, direction int, play bool) {
	// A direct selection can animate backward while its unavailable fallback
	// still searches forward. Keep that policy separate from the visual step.
	p.skipDirection = direction
	p.finish(MovedOn)
	if p.hasTemporary() && at != p.at {
		p.removeTemporary()
		if at > p.at {
			at--
		}
	}
	p.tries = 0
	p.loadSkipping(at, 0, play, 0)
}

// loadSkipping loads the track at order[at], to play or not, from from,
// skipping those that cannot play: skipped of them so far.
func (p *Player) loadSkipping(at, skipped int, play bool, from time.Duration) {
	p.loadTrack(at, skipped, play, from, nil, false)
}

func (p *Player) restorePaused(at int, from time.Duration) {
	p.loadTrack(at, 0, false, from, nil, true)
}

func (p *Player) loadTrack(at, skipped int, play bool, from time.Duration, local *LocalAudio, cacheOnly bool) {
	// A retry replaces the audio, not the listening session. Otherwise loading
	// and pause-resume discard time already heard.
	p.pause()
	t := p.queue[p.order[at]]
	level := p.level()
	var ahead *ahead
	if cacheOnly {
		p.dropAhead()
	} else {
		ahead = p.takeAhead(t.ID, level)
	}
	p.stop()
	p.gen++
	gen := p.gen
	ask := songURL
	// Taken here, as the load opens the song on another goroutine, where
	// the folder it plays from may change under it.
	cache := p.Cache
	p.at = at
	p.track = &t
	p.loading, p.playing, p.err = true, play, ""
	p.buffering = false
	p.offlineAudioError, p.offlineLyricsError = false, false
	p.retrying = false
	p.lyricsErr = ""
	p.awaiting = false
	p.lyrics, p.lyricsLoaded, p.lyricScript = nil, false, lyrics.UnknownScript
	p.lyricTranslationScript = lyrics.UnknownScript
	p.lyricDisplay = lyrics.Display{}
	p.pureLyricDisplay = lyrics.Display{}
	p.pureLyricScript, p.pureLyricTranslationScript = lyrics.UnknownScript, lyrics.UnknownScript
	p.lyricBusy, p.coverBusy, p.coverLoaded = false, false, false
	p.lyricFailure, p.coverFailure = nil, nil
	p.pending = from
	p.announce(&t, nil)
	// Publish the selection and play intent before asynchronous audio opens,
	// including when a cache relocation defers loading altogether.
	if p.Changed != nil {
		p.Changed()
	}
	if p.closed || gen != p.gen || p.cacheChanging {
		// A notification may close the player or replace this selection.
		// Retire resources still owned by this load before starting workers.
		// Cache relocation similarly defers loading until the move completes.
		if ahead != nil {
			ahead.cancel()
		}
		if local != nil {
			local.Close()
		}
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.loadCancel = func() {
		cancel()
		if ahead != nil {
			ahead.cancel()
		}
	}
	p.refill()

	p.RetryMetadata()
	var localPath string
	if t.IsLocal() && p.LocalPath != nil {
		localPath = p.LocalPath(t.LocalID)
	}

	go func() {
		var info *netease.Stream
		var s stream
		var err error
		if local != nil {
			info, s = local.info, local.stream
		} else if t.IsLocal() {
			info, s, err = openLocal(localPath)
		} else if cacheOnly {
			// A paused session can warm a cached song. It has no reason
			// to request a URL or audio until the listener presses Play.
			var dl *download
			if netease.Offline() {
				dl, info, _ = cache.lookupOffline(t.ID, level)
			} else {
				dl, info, _ = cache.lookup(t.ID, level)
			}
			if dl != nil {
				s, _ = openDownload(ctx, dl, t.Duration)
			}
		} else {
			info, s, err = p.open(ctx, t, level, ahead, ask, cache, func() {
				p.post(func() {
					if p.gen == gen && p.loading && !p.buffering {
						p.buffering = true
						p.sync()
					}
				})
			})
		}
		p.postResource(func() {
			if p.closed || gen != p.gen {
				if s != nil {
					s.Close()
				}
				return
			}
			p.loading = false
			if err != nil {
				p.failed(p.at, skipped, t, p.pending, err)
				return
			}
			if s == nil {
				if p.playing {
					p.loadSkipping(p.at, skipped, true, p.pending)
				} else {
					p.sync()
				}
				return
			}
			// WAV uploads can have no catalog duration. The decoder already
			// knows the frame count from the header, even during streaming.
			if p.track.Duration <= 0 && s.Len() > 0 {
				ms := frameDuration(s.Len(), s.SampleRate()).Milliseconds()
				if ms > 0 {
					p.track.Duration = ms
					// This changes no queue membership or pending append revision.
					p.queue[p.order[p.at]].Duration = ms
					p.announce(p.track, p.artwork)
				}
			}
			p.stream, p.info = s, info
			p.gain = normGain(info)
			p.out = audio.NewPlayer(s)
			// From its middle, as a session picked up again, it fades in.
			lvl := 1.0
			if p.pending > 0 {
				lvl = 0
			}
			p.fade.attach(p.out, lvl)
			p.applyGain()
			p.out.OnEnd(func() {
				p.post(func() {
					if gen == p.gen {
						p.cutOff()
					}
				})
			})
			if p.pending > 0 {
				p.out.Seek(p.pending)
				p.pending = 0
			}
			if p.playing {
				p.out.Play()
				p.begin()
				p.fade.fade(1, fadeIn, nil)
			}
			// The one after it is fetched while this one plays, so that
			// it starts at once when this one ends.
			p.prefetch(p.at + 1)
			p.sync()
		}, func() {
			if s != nil {
				s.Close()
			}
		})
	}()
}

// failed handles a track that could not be loaded: tried again if it may
// come now, skipped if it cannot play at all, and else left where it is
// for the listener to play again.
func (p *Player) failed(at, skipped int, t netease.Track, from time.Duration, err error) {
	if t.IsLocal() {
		p.playing, p.loading = false, false
		p.err = "无法播放本地歌曲"
		if errors.Is(err, errLocalFile) {
			p.err = "文件已移动或不可访问"
			if p.LocalMissing != nil {
				p.LocalMissing(t.LocalID)
			}
		}
		p.sync()
		return
	}
	p.offlineAudioError = errors.Is(err, netease.ErrOffline)
	if errors.Is(err, netease.ErrOffline) {
		p.loading, p.playing = false, false
		p.pause()
		p.err = "未缓存"
		p.sync()
		return
	}
	if errors.Is(err, netease.ErrNotLoggedIn) {
		// Asked for again it would be turned down again, and the song
		// plays once the listener is signed in: nothing is skipped.
		p.err = "登录已过期，请重新登录"
		p.pause()
		p.playing = false
		p.sync()
		return
	}
	if errors.Is(err, netease.ErrRiskControl) {
		if p.tries < riskTries {
			p.retry(skipped, from, err)
			return
		}
		p.err = "网易云正在校验网络，请稍后重试"
		p.pause()
		p.playing = false
		p.sync()
		return
	}
	if !errors.Is(err, netease.ErrUnavailable) {
		// What did not come now may come again: a stream URL gone stale,
		// or a connection dropped, is asked for again a moment later.
		if p.tries < loadTries {
			p.retry(skipped, from, err)
			return
		}
		p.err = "加载失败，请重试"
		p.pause()
		p.playing = false
		p.sync()
		return
	}
	if t.ProgramID != 0 {
		p.err = "这期节目需要购买才能收听"
	} else {
		p.err = "这首歌需要 VIP 才能播放"
	}
	// Skip what cannot play, unless nothing in the queue can.
	if skipped+1 < len(p.order) {
		direction := 1
		if p.skipDirection < 0 {
			direction = -1
		}
		next := (at + direction + len(p.order)) % len(p.order)
		p.tries = 0
		p.step = direction
		p.loadSkipping(next, skipped+1, p.playing, 0)
		return
	}
	p.pause()
	p.playing = false
	p.sync()
}

// loadTries is how many times a track is tried before it is left for the
// listener to play again: a network down for a moment is back within them,
// where two tries a second apart left the listener with a song that would
// have played had it been asked for once more.
const loadTries = 5

// riskTries keeps a prolonged account or network refusal from becoming a
// continuous stream of requests. The other gateway was already tried by
// SongURL before this retry.
const riskTries = 1

// lyricTries is how many times the words of a song are asked for before they
// are given up on: a request that fails is not a song without words.
const lyricTries = 3

// retry loads the current track again in a moment, still loading as it
// waits: a stream URL gone stale, or a connection dropped, may work once
// more.
func (p *Player) retry(skipped int, from time.Duration, err error) {
	p.pause()
	p.tries++
	p.retrying = true
	p.loading = true
	p.buffering = true
	gen, tries, seek := p.gen, p.tries, p.seekRevision
	time.AfterFunc(loadGap(tries, err), func() {
		p.post(func() {
			if gen == p.gen {
				// A restart or manual seek during backoff supersedes the saved position.
				if p.seekRevision != seek {
					from = p.Position()
				}
				p.loadSkipping(p.at, skipped, p.playing, from)
			}
		})
	})
	p.sync()
}

// retryGap is how long the try after n tries waits: a moment longer each
// time, for a network that may be back by then.
func retryGap(n int) time.Duration { return (400 << (n - 1)) * time.Millisecond }

// loadGap gives NetEase's risk check six seconds between immediate tries,
// rather than the shorter gaps used for an ordinary connection failure.
func loadGap(n int, err error) time.Duration {
	if errors.Is(err, netease.ErrRiskControl) {
		return 6 * time.Second
	}
	return retryGap(n)
}

// prefetchGap gives a background risk-check retry ten seconds, without
// changing the backoff for other failures.
func prefetchGap(n int, err error) time.Duration {
	if errors.Is(err, netease.ErrRiskControl) {
		return 10 * time.Second
	}
	return retryGap(n)
}

// cutOff runs as what plays comes to its end: the song's, or the
// download's, cut off, which is played again from where it stopped.
func (p *Player) cutOff() {
	if p.stream == nil || p.stream.cut() == nil {
		p.ended()
		return
	}
	err := p.stream.cut()
	p.offlineAudioError = errors.Is(err, netease.ErrOffline)
	dl, _ := p.stream.source()
	dl.discard()
	if !p.track.IsLocal() && p.tries < loadTries && !errors.Is(err, netease.ErrOffline) {
		p.retry(0, p.Position(), err)
		return
	}
	// It cannot be had: stop where it stopped, for the listener to play
	// again.
	p.err = "播放中断，请重试"
	if errors.Is(err, netease.ErrOffline) {
		p.err = "播放中断"
	}
	var decoded *decodeError
	if errors.As(err, &decoded) && !p.offlineAudioError {
		p.err = "音频解码失败，请重试或切换音质"
	}
	p.playing = false
	p.pending = p.Position()
	p.finish(Exception)
	p.stop()
	p.sync()
}

// prefetch prepares the track at order[at] once this one has come in whole.
// It opens a cached copy or prepares the playback URL.
func (p *Player) prefetch(at int) {
	if at < 0 || at >= len(p.order) || !p.playing {
		p.dropAhead()
		return
	}
	t := p.queue[p.order[at]]
	if t.IsLocal() {
		p.dropAhead()
		return
	}
	level := p.level()
	if a := p.ahead; a != nil && a.id == t.ID && a.level == level {
		return // fetched already, or coming in
	}
	p.dropAhead()
	p.startPrefetch(t.ID, level, p.stream, songURL, 0)
}

func (p *Player) startPrefetch(id int64, level string, now stream, ask asker, try int) {
	ctx, cancel := context.WithCancel(context.Background())
	a := &ahead{id: id, level: level, ready: make(chan struct{}), remote: make(chan struct{}), ctx: ctx, stop: cancel}
	p.ahead = a
	go p.prefetching(p.gen, a, now, ask, p.Cache, try)
}

// prefetchTries limits playback URL retries before leaving the request for
// when the track is due. Account risk checks have their own smaller budget.
const prefetchTries = 3

// prepare publishes the cache hit or the result of the URL request to ready.
// Only the foreground load downloads audio on a cache miss.
func (a *ahead) prepare(now stream, ask asker, cache *Cache) error {
	if netease.Offline() {
		return nil
	}
	if now != nil {
		if playing, _ := now.source(); playing != nil {
			// Wait for the cache entry to be kept, including when the next
			// queue entry is the same song.
			if err := playing.waitComplete(a.ctx); err != nil {
				// Let go of, not come in whole: it is not this one's turn
				// to be fetched ahead.
				return nil
			}
		}
	}
	if !a.state.CompareAndSwap(aheadWaiting, aheadStarted) {
		return nil
	}
	a.dl, a.info, _ = cache.lookup(a.id, a.level)
	if a.dl != nil || a.state.Load() == aheadCanceled {
		return nil
	}
	if a.remote != nil {
		close(a.remote)
	}
	info, err := ask(a.ctx, a.id, a.level)
	if err != nil {
		return err
	}
	a.info = info
	return nil
}

func (p *Player) prefetching(gen int, a *ahead, now stream, ask asker, cache *Cache, try int) {
	a.err = a.prepare(now, ask, cache)
	close(a.ready)
	if a.state.Load() == aheadCanceled {
		a.cancel()
		return
	}
	err := a.err
	if err == nil && a.info != nil {
		return
	}
	if err == nil || errors.Is(err, netease.ErrUnavailable) || errors.Is(err, netease.ErrNotLoggedIn) ||
		errors.Is(err, netease.ErrOffline) || try >= prefetchTries || (errors.Is(err, netease.ErrRiskControl) && try >= riskTries) {
		p.post(func() {
			if p.ahead == a {
				p.dropAhead()
			}
		})
		return
	}
	time.AfterFunc(prefetchGap(max(try, 1), err), func() {
		p.post(func() {
			if p.ahead == a && gen == p.gen {
				p.dropAhead()
				p.startPrefetch(a.id, a.level, nil, ask, try+1)
			}
		})
	})
}

// takeAhead returns the track fetched ahead, if it plays as id at level,
// and lets go of what was fetched for another track, or another level.
func (p *Player) takeAhead(id int64, level string) *ahead {
	a := p.ahead
	p.ahead = nil
	if a == nil {
		return nil
	}
	if a.id != id || a.level != level {
		a.cancel()
		return nil
	}
	// If prefetch is still waiting for the previous song, playback should
	// start immediately. Only one of the two can claim the fetch.
	if a.state.CompareAndSwap(aheadWaiting, aheadCanceled) {
		a.cancel()
		return nil
	}
	return a
}

// dropAhead lets go of the track fetched ahead, if any.
func (p *Player) dropAhead() {
	a := p.ahead
	p.ahead = nil
	if a != nil {
		a.cancel()
	}
}

// cancel closes the download if published. If prepare is still running, it
// sees the canceled state after publishing and closes the download itself.
func (a *ahead) cancel() {
	a.state.Store(aheadCanceled)
	if a.stop != nil {
		a.stop()
	}
	select {
	case <-a.ready:
		if a.dl != nil {
			a.dl.Close()
		}
	default:
	}
}

// level returns the stream level to load, as the settings say.
func (p *Player) level() string {
	if p.Quality != nil {
		return p.Quality()
	}
	return "exhigh"
}

// open opens track t's audio at level: from what was fetched ahead of it,
// kept in the cache cache, or else streamed into it, and kept once it has all
// come in. ask is where its URL comes from, and cache is the folder it is
// kept in: both taken on the main thread.
func (p *Player) open(ctx context.Context, t netease.Track, level string, ahead *ahead, ask asker, cache *Cache, buffering func()) (*netease.Stream, stream, error) {
	dl, info, err := p.fetch(ctx, t, level, ahead, ask, cache, buffering)
	if err != nil {
		return nil, nil, err
	}
	s, err := openDownload(ctx, dl, t.Duration)
	if err != nil {
		return nil, nil, err
	}
	resolved := *info
	dl.mu.Lock()
	if dl.format != "" {
		resolved.Type = dl.format
	}
	dl.mu.Unlock()
	return &resolved, s, nil
}

func openDownload(ctx context.Context, dl *download, duration int64) (stream, error) {
	if err := ctx.Err(); err != nil {
		dl.Close()
		return nil, err
	}
	// Remain attached through result dispatch and playback. Cancellation may
	// precede output creation, when Player has no stream to close directly.
	stop := context.AfterFunc(ctx, dl.Close)
	s, err := openStream(dl, duration)
	if err != nil {
		stop()
		if cancelled := ctx.Err(); cancelled != nil {
			err = cancelled
		} else {
			dl.discard()
		}
		dl.Close()
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		stop()
		s.Close()
		return nil, err
	}
	return s, nil
}

// fetch returns the download of track t at level, and what it streams: the
// one fetched ahead, the one the cache cache keeps, or one started now.
func (p *Player) fetch(ctx context.Context, t netease.Track, level string, ahead *ahead, ask asker, cache *Cache, buffering func()) (*download, *netease.Stream, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	notify := func() {
		if buffering != nil {
			buffering()
			buffering = nil
		}
	}
	if ahead != nil && !netease.Offline() {
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-ahead.ready:
		case <-ahead.remote:
			notify()
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-ahead.ready:
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if netease.Offline() {
		if ahead != nil {
			ahead.cancel()
		}
		return cache.lookupOffline(t.ID, level)
	}
	if ahead != nil {
		if ahead.dl != nil {
			if ahead.dl.Err() == nil {
				return ahead.dl, ahead.info, nil
			}
			ahead.dl.Close()
		} else if ahead.info != nil {
			notify()
			return cache.download(t.ID, level, ahead.info), ahead.info, nil
		} else if ahead.err != nil {
			if errors.Is(ahead.err, netease.ErrOffline) {
				return cache.lookupOffline(t.ID, level)
			}
			return nil, nil, ahead.err
		}
	}
	dl, info, ok := cache.lookup(t.ID, level)
	if ok {
		return dl, info, nil
	}
	notify()
	info, err := ask(ctx, t.ID, level)
	if errors.Is(err, netease.ErrOffline) {
		return cache.lookupOffline(t.ID, level)
	}
	if err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return cache.download(t.ID, level, info), info, nil
}

// Session is where playback was left, to pick up again.
type Session struct {
	Queue    []netease.Track `json:"queue"`
	Order    []int           `json:"order"`
	At       int             `json:"at"`
	Shuffle  bool            `json:"shuffle"`
	Repeat   RepeatMode      `json:"repeat"`
	Position int64           `json:"position"` // milliseconds
	Radio    string          `json:"radio,omitempty"`
}

// deduplicateLocalQueue prefers the current song, the earliest upcoming
// entry, then the most recent played entry. Order and At are validated.
func (s *Session) deduplicateLocalQueue() {
	seen := make(map[int64]bool)
	var removed map[int]bool
	keep := func(index int) {
		id := s.Queue[index].LocalID
		if id <= 0 {
			return
		}
		if seen[id] {
			if removed == nil {
				removed = make(map[int]bool)
			}
			removed[index] = true
		}
		seen[id] = true
	}
	for _, index := range s.Order[s.At:] {
		keep(index)
	}
	for i := s.At - 1; i >= 0; i-- {
		keep(s.Order[i])
	}
	if len(removed) == 0 {
		return
	}

	queue := make([]netease.Track, 0, len(s.Queue)-len(removed))
	newIndex := make([]int, len(s.Queue))
	for i, track := range s.Queue {
		if !removed[i] {
			newIndex[i] = len(queue)
			queue = append(queue, track)
		}
	}
	order := make([]int, 0, len(queue))
	current := s.Order[s.At]
	for _, i := range s.Order {
		if !removed[i] {
			if i == current {
				s.At = len(order)
			}
			order = append(order, newIndex[i])
		}
	}
	s.Queue, s.Order = queue, order
}

// QueueRevision identifies the current queue and play order. Position,
// repeat mode, and playback state do not change it.
func (p *Player) QueueRevision() uint64 { return p.queueRevision }

// Session returns where playback is, or false with nothing queued. Queue
// and Order are borrowed; copy them before handing the session to a worker.
func (p *Player) Session() (Session, bool) {
	if p.track == nil || p.at < 0 {
		return Session{}, false
	}
	s := Session{
		Queue:    p.queue,
		Order:    p.order,
		At:       p.at,
		Shuffle:  p.shuffle,
		Repeat:   p.repeat,
		Position: p.Position().Milliseconds(),
		Radio:    p.radio,
	}
	if p.hasTemporary() {
		s.Queue, s.Order = p.withoutQueueEntry(p.at)
		if len(s.Queue) == 0 {
			return Session{}, false
		}
		at, pos := p.temporaryCheckpoint()
		s.At, s.Position = at, pos.Milliseconds()
	}
	return s, true
}

// Restore picks up a session where it was left, paused, and loads its
// track to play at once when asked.
func (p *Player) Restore(s Session) {
	n := len(s.Queue)
	if n == 0 || len(s.Order) != n || s.At < 0 || s.At >= n {
		return
	}
	seen := make([]bool, n)
	for _, i := range s.Order {
		if i < 0 || i >= n || seen[i] {
			return
		}
		seen[i] = true
	}
	s.deduplicateLocalQueue()
	p.queue, p.order = s.Queue, s.Order
	p.queueRevision++
	p.step = 0
	p.shuffle, p.repeat = s.Shuffle, s.Repeat%3
	p.skipDirection = 1
	p.tries = 0
	p.restorePaused(s.At, time.Duration(s.Position)*time.Millisecond)
}
