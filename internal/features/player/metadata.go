/*
刷新歌曲元数据与歌词，保留播放状态并隔离过期请求。
*/

package player

import (
	"context"
	"errors"
	"netease-music-mygo/internal/features/lyrics"
	"netease-music-mygo/internal/features/netease"
	"time"
)

// MetadataPending excludes an in-flight request: recovery never starts a
// second copy, and it never restarts audio or changes pause/seek state.
func (p *Player) MetadataPending() bool {
	return p.track != nil && !p.track.IsLocal() && !p.cacheChanging && (!p.lyricsLoaded && !p.lyricBusy && metadataRecoverable(p.lyricFailure) || !p.coverLoaded && !p.coverBusy && netease.CoverURL(p.track.Album.PicURL) != "" && metadataRecoverable(p.coverFailure))
}
func metadataRecoverable(err error) bool { return err == nil || netease.RetryableError(err) }

// RetryMetadata is also the explicit lyric refresh action; RecoverMetadata
// is used by background recovery and leaves permanent failures alone.
func (p *Player) RetryMetadata()   { p.retryMetadata(true) }
func (p *Player) RecoverMetadata() { p.retryMetadata(false) }
func (p *Player) retryMetadata(manual bool) {
	if p.track == nil || p.cacheChanging {
		return
	}
	t, gen := *p.track, p.gen
	if t.IsLocal() {
		if !p.lyricsLoaded {
			p.loadLocalLyrics(t, gen)
		}
		return
	}
	if !p.coverLoaded && !p.coverBusy && netease.CoverURL(t.Album.PicURL) != "" && (manual || metadataRecoverable(p.coverFailure)) {
		p.coverBusy = true
		go func() {
			cover, err := netease.Fetch(netease.Sized(t.Album.PicURL, 600))
			p.post(func() {
				if p.gen != gen {
					return
				}
				p.coverBusy = false
				p.coverFailure = err
				if err == nil {
					p.coverLoaded = true
					p.announce(p.track, cover)
				}
			})
		}()
	}
	if p.lyricsLoaded || p.lyricBusy || !manual && !metadataRecoverable(p.lyricFailure) {
		return
	}
	p.lyricBusy = true
	if p.lyricCancel != nil {
		p.lyricCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.lyricCancel = cancel // also owns any stale-cache refresh after the first result
	revision := p.lyricRevision
	words := lyricsOf
	if p.FetchLyrics != nil {
		fetch := p.FetchLyrics
		words = func(_ context.Context, id int64) (string, string, string, error) { return fetch(id) }
	} else if cached := p.FetchCachedLyrics; cached != nil {
		words = func(ctx context.Context, id int64) (string, string, string, error) {
			return cached(ctx, id, func(lines []lyrics.Line, display lyrics.Display) {
				if p.gen == gen && p.lyricRevision == revision {
					p.applyRefreshedLyrics(id, lines, display)
				}
			})
		}
	}
	go func() {
		var lines []lyrics.Line
		var display lyrics.Display
		var success bool
		var failure error
		for try := 1; try <= lyricTries; try++ {
			if ctx.Err() != nil {
				return
			}
			lrc, trans, yrc, err := words(ctx, t.ID)
			if ctx.Err() != nil {
				return
			}
			if err == nil {
				lines, display = lyrics.BuildDisplay(lrc, trans, yrc)
				success = true
				break
			}
			failure = err
			if !netease.RetryableError(err) || errors.Is(err, netease.ErrOffline) {
				break
			}
			if try < lyricTries {
				select {
				case <-ctx.Done():
					return
				case <-time.After(retryGap(try)):
				}
			}
		}
		p.post(func() {
			if p.gen != gen {
				return
			}
			p.lyricBusy = false
			if p.lyricRevision != revision {
				return
			}
			p.lyricFailure = failure
			if success {
				p.setLyrics(lines, display)
				p.lyricsErr = ""
				p.offlineLyricsError = false
			} else if !p.lyricsLoaded {
				p.offlineLyricsError = errors.Is(failure, netease.ErrOffline)
				p.lyricsErr = "歌词加载失败"
				if errors.Is(failure, netease.ErrOffline) {
					p.lyricsErr = "暂无缓存歌词"
				}
			}
		})
	}()
}

func (p *Player) applyRefreshedLyrics(id int64, lines []lyrics.Line, display lyrics.Display) {
	if p.track == nil || p.track.ID != id {
		return
	}
	p.lyricsErr = ""
	p.offlineLyricsError = false
	p.lyricFailure = nil
	p.lyricRevision++
	p.setLyrics(lines, display)
}

func (p *Player) setLyrics(lines []lyrics.Line, display lyrics.Display) {
	p.lyrics, p.lyricsLoaded, p.lyricScript = lines, true, lyrics.OriginalScript(display.Lines)
	p.lyricTranslationScript = lyrics.TranslationScript(display.Lines)
	p.lyricDisplay = display
	p.preparePureLyrics()
}

func (p *Player) MetadataLoading() bool { return p.lyricBusy || p.coverBusy }

func (p *Player) LyricsError() string {
	if p.offlineLyricsError && !netease.Offline() {
		if p.lyricBusy {
			return "加载中…"
		}
		return "歌词加载失败"
	}
	return p.lyricsErr
}

// LyricsRetryable hides the action while a request is running or the network
// is offline. Retrying metadata leaves audio and its playback position alone.
func (p *Player) LyricsRetryable() bool {
	return p.track != nil && !p.cacheChanging && !netease.Offline() && !p.lyricsLoaded && !p.lyricBusy && p.lyricsErr != ""
}

// A disconnected retry timer or radio feed is no longer active buffering.
// Downloads cancel through netease.SetOffline; a complete local song and
// already decoded audio keep playing until their own end/failure callback.
func (p *Player) NetworkOffline() {
	if !p.lyricsLoaded && (p.track == nil || !p.track.IsLocal()) {
		p.offlineLyricsError = true
		p.lyricsErr = "暂无缓存歌词"
	}
	if !p.retrying && !p.awaiting {
		return
	}
	// A failed stream can still own an output during retry backoff.
	// A later explicit retry must open a fresh stream at this position.
	p.pending = p.Position()
	p.pause()
	p.stop()
	p.radioGen++
	p.retrying, p.loading, p.awaiting, p.feeding, p.playing = false, false, false, false, false
	p.err = "播放中断"
	p.offlineAudioError = true
	p.sync()
}
