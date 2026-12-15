/*
在缓存迁移前暂停维护、关闭读写资源，并保留可恢复的播放状态。
*/

package player

// Cache relocation closes readers and downloads before moving files, while
// retaining playback state for resumption on the main thread.

// trackLocked registers a download before it can open or use cache files.
func (c *Cache) trackLocked(d *download) {
	if c.active == nil {
		c.active = map[*download]string{}
	}
	c.active[d] = d.part // immutable snapshot, never take d.mu under c.mu
	d.cache = c
	d.onRelease = func() {
		c.mu.Lock()
		delete(c.active, d)
		c.mu.Unlock()
	}
}

// Quiesce blocks new cache access and waits for active downloads to close.
// The returned closure reopens the original cache if relocation fails.
func (c *Cache) Quiesce() func() {
	if c == nil {
		return func() {}
	}
	c.mu.Lock()
	c.blocked = true
	active := make([]*download, 0, len(c.active))
	for d := range c.active {
		active = append(active, d)
	}
	c.mu.Unlock()
	// halt invokes onRelease, which takes the same lock.
	for _, d := range active {
		d.halt()
	}
	return func() {
		c.mu.Lock()
		c.blocked = false
		c.mu.Unlock()
	}
}

// SuspendCache closes audio before relocation and retains its position.
// Queue, seek and play controls still update state; the returned closure
// applies that state after relocation. Both calls belong on the main thread.
func (p *Player) SuspendCache() func() {
	position := p.Position()
	// Relocating files does not end the Dawn session. Settle only the audible
	// interval so the inactive reload cannot add wall-clock time.
	p.pause()
	p.cacheChanging = true
	// Old callbacks may refer to the moving directory. Invalidate their
	// generation and settle busy flags even if resume does not reload audio.
	p.gen++
	p.lyricBusy, p.coverBusy = false, false
	p.dropAhead()
	p.cancelAudioLoad()
	if p.out != nil {
		p.out.Close()
	}
	p.out, p.stream, p.info = nil, nil, nil
	p.fade.attach(nil, 1)
	p.seeking = false
	p.pending = position
	p.loading = p.track != nil
	p.sync()
	return func() {
		p.cacheChanging = false
		if p.awaiting || p.track == nil || p.at < 0 || p.at >= len(p.order) {
			p.loading = false
			p.sync()
			return
		}
		if p.playing {
			p.loadSkipping(p.at, 0, true, p.pending)
		} else {
			p.restorePaused(p.at, p.pending)
		}
	}
}
