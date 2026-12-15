/*
绘制可倾斜和拖拽的正在播放封面，处理甩动切歌与回弹动画。
*/

package playback

import (
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"netease-music-mygo/internal/features/netease"
	"netease-music-mygo/internal/ui/view/components"
)

// The cover of Now Playing is a thing to touch. It tilts toward the
// pointer in depth, a glare following the pointer over it as light over a
// card held up. Dragged or swiped across, it swings as it goes, and flung
// far enough it flies off: to the left for the next song, to the right
// for the one before, and the new cover comes in from the other side. A
// fling too weak springs back. Another song played by the buttons, the
// keys or the queue slides in the same way, the cover before sliding off.
// Asked for less motion, it neither tilts nor swings, and a song coming
// fades in over the one going.

// coverState is the cover as the pointer and the trackpad move it.
type coverState struct {
	off   ui.Point // where Draggable rests it, from its place
	gen   int      // counts the flings, each cover after one a new element
	flung int      // 1 flying off for the next song, -1 for the one before
	enter float32  // where the next cover comes in from, 0 for none
	// A trackpad's swipe: how far it has gone, when it last moved, and
	// whether it was decided, the momentum after it swallowed.
	swipe   float32
	swipeAt time.Time
	decided bool
	// The requested song and the artwork actually shown. While a cover
	// loads, keep the last one. Each ready image gets an incoming layer;
	// its predecessor keeps its identity and motion while leaving.
	track, Shown  int64
	Art, Previous components.Image
	Slide         int
	PreviousSlide int
	previousCard  coverKey
	Direction     float32
	changedAt     time.Time
	Switching     bool
}

type coverLayerKey struct {
	slide int
}

type coverKey struct {
	id  int64
	gen int
}

// glareSource paints the glare as the shadow of a point, grown by Core
// and blurred by Sigma, would be: the blur of a square Core from Center
// each way. It rounds the cover's corners itself, where a clip would be
// rasterized anew each frame the cover tilts in depth.
const glareSource = `package main

var Center vec2
var Core float
var Sigma float
var Alpha float

// erf approximates the error function, within 0.0002.
func erf(x float) float {
	x2 := x * x
	return sign(x) * sqrt(1.0-exp(-x2*(1.2732395+0.147*x2)/(1.0+0.147*x2)))
}

// spread is how much of a line of length 2*Core around 0, blurred, is at d.
func spread(d float) float {
	k := 0.70710678 / Sigma
	return 0.5 * (erf((d+Core)*k) - erf((d-Core)*k))
}

func Fragment(dst vec4, pos vec2) vec4 {
	d := pos - Center
	a := Alpha * spread(d.x) * spread(d.y)
	return vec4(a, a, a, a)
}
`

var glareShader = sync.OnceValue(func() *shader.Shader { return shader.MustCompile(glareSource) })

// coverSwing is how the cover goes to rest, or off.
var coverSwing = ui.Animation{Spring: ui.SpringOptions{Duration: 480 * time.Millisecond, Bounce: 0.18}}

var coverBreath = ui.Animation{Spring: ui.SpringOptions{Duration: 600 * time.Millisecond, Bounce: 0.25}}

// coverSlideFor bounds the outgoing layer's lifetime.
const coverSlideFor = 520 * time.Millisecond

// coverSlide moves both layers together as the song changes.
var coverSlide = ui.Animation{Spring: ui.SpringOptions{Duration: coverSlideFor, Bounce: 0.12}}

// swipeRest is how long a swipe is still before it is let go, for a
// trackpad that sends no momentum after it.
const swipeRest = 140 * time.Millisecond

// NPCover keeps at most two cover layers. Every ready selection starts a
// fresh entrance; the preceding incoming layer becomes the outgoing one
// with the same identity, so AnimatePose retains its position and velocity.
func (a *View) NPCover(c *ui.Context, tr *netease.Track, art components.Image, size float32) {
	cs := &a.NPCoverState
	lastTrack := cs.track
	if cs.Switching && c.Now().Sub(cs.changedAt) >= coverSlideFor {
		cs.Previous, cs.Switching = nil, false
	}
	entering := cs.enter != 0
	if cs.track != tr.Key() {
		cs.track = tr.Key()
		cs.swipe, cs.decided = 0, false
		if !entering {
			cs.off, cs.flung = ui.Point{}, 0
		}
	}
	ready := art != nil || !a.HasTrackCover(tr)
	if ready && cs.Shown != tr.Key() {
		dir := a.coverDirection()
		if cs.Shown != 0 && !entering {
			cs.Previous, cs.Direction = cs.Art, dir
			cs.PreviousSlide = cs.Slide
			cs.previousCard = coverKey{lastTrack, cs.gen}
			cs.Switching = true
			cs.Slide++
			cs.changedAt = c.Now()
		} else {
			cs.Previous = nil
			cs.Switching = false
		}
		cs.Art, cs.Shown = art, tr.Key()
	} else if ready {
		cs.Art = art
	}
	// A fling has already taken the old picture away. Its incoming card
	// uses Draggable's motion, even when its new image is not ready yet.
	if entering {
		cs.Previous, cs.Shown = nil, tr.Key()
		cs.Switching = false
	}
	// A view can build more than once in its first frame. Keep the seed
	// pose for that whole timestamp, then head to rest at the next refresh.
	started := cs.Switching && cs.changedAt.Equal(c.Now())
	// Keep the full cards and their shadows visible throughout the slide.
	slot := ui.Box(c.Key("cover-slot")).Size(size, size).AlignSelf(ui.Center)
	if cs.Switching {
		c.After(coverSlideFor - c.Now().Sub(cs.changedAt))
	}
	slot.Children(func() {
		if cs.Switching {
			old, first := npCoverLayer(c, cs.PreviousSlide)
			old.PassThrough()
			pose := ui.Pose{X: -cs.Direction * size * 0.5, Scale: 0.92, Fade: 1}
			if first {
				// Returning from a pane without covers has no live pose to
				// inherit; seed the held picture visibly before it leaves.
				pose = ui.Pose{}
			}
			old.AnimatePose(pose, coverSlide).Children(func() {
				scale := float32(1)
				if !a.Player().Playing() {
					scale = 0.88
				}
				// Keep the card's inner pose too, including its paused scale.
				ui.Box(c.Key(cs.previousCard)).Size(size, size).AlignSelf(ui.Center).Children(func() {
					card := ui.Box(c).Fill().Radius(16).
						Shadow(0, 30, 60, -12, ui.RGBA(0, 0, 0, 0.55))
					card.AnimatePose(ui.Pose{Scale: scale}, coverBreath)
					if components.Bitmap(cs.Previous) == nil {
						card.Background(White.Alpha(0.08))
					}
					card.Children(func() { components.ArtImage(c, components.Bitmap(cs.Previous), 16, 1) })
				})
			})
		}
		incoming, _ := npCoverLayer(c, cs.Slide)
		pose := ui.Pose{}
		if started {
			pose = ui.Pose{X: cs.Direction * size * 0.5, Scale: 0.92, Fade: 1}
			// Seed both poses once, then let the painter move them without
			// rebuilding the view at the display's refresh rate.
			c.AnimationFrame()
		}
		incoming.AnimatePose(pose, coverSlide).Children(func() { a.npCoverCard(c, tr, cs.Art, size) })
	})
}

// npCoverLayer keeps identity and first appearance independent of whether
// the picture is arriving or leaving. Hidden panes drop the element's Local.
func npCoverLayer(c *ui.Context, slide int) (ui.Element, bool) {
	layer := ui.Box(c.Key(coverLayerKey{slide})).Absolute().Fill()
	now := c.Now()
	born := ui.Local(layer, "born", func() time.Time { return now })
	return layer, born.Equal(now)
}

// Playback records direction before moving, including direct selections,
// radio continuations and skips. Never infer queue positions from song IDs:
// duplicate songs and replacement queues make that lookup ambiguous.
func (a *View) coverDirection() float32 {
	if dir := a.Player().StepDirection(); dir != 0 {
		return float32(dir)
	}
	return 1
}

// npCoverCard is the current cover's tilt, glare and drag gestures. Its
// switch animation belongs to the pair above, never to an exit snapshot.
func (a *View) npCoverCard(c *ui.Context, tr *netease.Track, art components.Image, size float32) {
	cs, pl := &a.NPCoverState, a.Player()
	far := size * 1.5 // where a cover flies off to
	fling := func(dir int) {
		cs.flung = dir
		cs.off = ui.Point{X: -float32(dir) * far}
	}
	wrap := ui.Box(c.Key(coverKey{tr.Key(), cs.gen})).Size(size, size).AlignSelf(ui.Center).Label("专辑封面")
	entering := cs.enter != 0
	if entering {
		// A new cover's first frame: it shows where it comes in from.
		cs.off, cs.enter = ui.Point{X: cs.enter}, 0
	}
	wrap.Draggable(&cs.off, ui.DraggableOptions{
		Axis: ui.Horizontal,
		Snap: func(p ui.Point) ui.Point {
			switch {
			case p.X < -size*0.4:
				fling(1)
			case p.X > size*0.4:
				fling(-1)
			default:
				return ui.Point{}
			}
			return cs.off
		},
		Animation: coverSwing,
	})
	if entering {
		cs.off = ui.Point{}
		c.AnimationFrame()
	}
	// Two fingers swiping across the trackpad move it as a drag does.
	wrap.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind != ui.InputScroll || !ev.Precise || cs.flung != 0 {
			return false
		}
		if ev.Momentum {
			if cs.swipe != 0 {
				a.letSwipeGo(size, fling)
			}
			return cs.decided
		}
		if cs.swipe == 0 && math.Abs(float64(ev.DX)) <= math.Abs(float64(ev.DY)) {
			return false
		}
		cs.decided = false
		cs.swipe -= ev.DX
		cs.swipeAt = ev.Time
		cs.off = ui.Point{X: rubber(cs.swipe, size)}
		return true
	})
	if cs.swipe != 0 {
		if c.Now().Sub(cs.swipeAt) >= swipeRest {
			a.letSwipeGo(size, fling)
		} else {
			c.After(swipeRest)
		}
	}

	at := wrap.DragOffset()
	if cs.flung != 0 && math.Abs(float64(at.X)) >= float64(far)*0.97 {
		// Gone: the next cover comes in from the other side.
		dir := cs.flung
		cs.flung, cs.gen, cs.enter = 0, cs.gen+1, float32(dir)*far
		if dir > 0 {
			pl.Next()
		} else {
			pl.SkipPrevious()
		}
	}

	// It tilts toward the pointer, and swings as it is dragged.
	px, py, over := wrap.PointerPosition()
	tx, ty := float32(0), float32(0)
	if over && !wrap.Dragging() {
		tx = clamp1(px/size*2 - 1)
		ty = clamp1(py/size*2 - 1)
	}
	swing := clamp1(at.X/size) * 16
	if c.Preferences().ReduceMotion {
		tx, ty, swing = 0, 0, 0
	}
	tilt := ui.Animation{Spring: ui.SpringOptions{Duration: 500 * time.Millisecond, Bounce: 0.2}}
	ry := wrap.AnimateTo("ry", tx*7+swing, tilt)
	rx := wrap.AnimateTo("rx", -ty*7, tilt)
	shine := float32(0)
	if over {
		shine = 1
	}
	shine = wrap.AnimateTo("shine", shine, ui.Animation{Duration: 300 * time.Millisecond})
	gx, gy := px, py
	if over || shine > 0.01 {
		// An invisible glare need not chase pointer coordinates while its
		// parent slides: that kept rebuilding after the cover had settled.
		gx = wrap.AnimateTo("gx", px, tilt)
		gy = wrap.AnimateTo("gy", py, tilt)
	}
	if over || wrap.Dragging() {
		wrap.Cursor(ui.CursorGrab)
	}
	// Flying off, it fades.
	if f := float32(math.Abs(float64(at.X))) / far; f > 0.01 {
		wrap.Opacity(1 - 0.85*min(f, 1))
	}

	wrap.Children(func() {
		// The cover breathes: smaller while paused, a little nearer under
		// the pointer.
		scale := float32(1)
		if !pl.Playing() {
			scale = 0.88
		}
		if over {
			scale *= 1.02
		}
		box := ui.Box(c).Fill().Radius(16).Shadow(0, 30, 60, -12, ui.RGBA(0, 0, 0, 0.55))
		if math.Abs(float64(rx))+math.Abs(float64(ry)) > 0.05 {
			// In depth only while tilted: flat, it draws as an image does.
			box.RotateX(rx).RotateY(ry).Perspective(900)
		}
		box.AnimatePose(ui.Pose{Scale: scale}, coverBreath)
		in := components.ArtIn(box, components.Bitmap(art))
		box.Children(func() {
			components.CoverPlaceholder(c, size, 16, 1-in, White.Alpha(0.08), White.Alpha(0.35))
			components.ArtImage(c, components.Bitmap(art), 16, in)
			if shine > 0.01 {
				ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).PassThrough().Draw(func(p *ui.Painter, r ui.Rect) {
					glareShader().Draw(p, r, shader.Options{Radius: 16, Uniforms: map[string]any{
						"Center": [2]float32{gx, gy}, "Core": r.W * 0.16, "Sigma": r.W * 0.225, "Alpha": 0.26 * shine,
					}})
				})
			}
		})
	})
}

// letSwipeGo ends a trackpad's swipe: flung if it went far enough,
// springing back if not.
func (a *View) letSwipeGo(size float32, fling func(int)) {
	cs := &a.NPCoverState
	switch {
	case cs.swipe < -size*0.3:
		fling(1)
	case cs.swipe > size*0.3:
		fling(-1)
	default:
		cs.off = ui.Point{}
	}
	cs.swipe, cs.decided = 0, true
}

// rubber holds a swipe's travel back past where it would fling, as a
// drag past an edge.
func rubber(d, size float32) float32 {
	return ui.Rubberband(d, -size*0.5, size*0.5, size)
}

func clamp1(v float32) float32 { return max(-1, min(v, 1)) }
