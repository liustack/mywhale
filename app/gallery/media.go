package gallery

import (
	"errors"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/ebitengine/purego/objc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// A Player plays: a video's view, or a sound's page. It does not play as
// it comes; Option-Space plays it or pauses it, and the stage pauses it as
// it turns away.
type Player interface {
	Playing() bool
	Play()
	Pause()
	// At is where it plays, and how long it is.
	At() (at, length time.Duration)
	Seek(at time.Duration)
}

// A Readier is a view of the system's that tells when it drew what it
// shows: the still over it waits for that.
type Readier interface {
	Ready() bool
}

// cmtime is Core Media's time: value over scale seconds.
type cmtime struct {
	Value int64
	Scale int32
	Flags uint32
	Epoch int64
}

const cmValid = 1 // kCMTimeFlags_Valid

func (t cmtime) duration() time.Duration {
	if t.Flags&cmValid == 0 || t.Scale == 0 {
		return 0
	}
	return time.Duration(float64(t.Value) / float64(t.Scale) * float64(time.Second))
}

func cmAt(d time.Duration) cmtime {
	const scale = 600
	return cmtime{Value: int64(math.Round(d.Seconds() * scale)), Scale: scale, Flags: cmValid}
}

// errNoMedia is a file AVFoundation cannot play.
var errNoMedia = errors.New("gallery: AVFoundation cannot play the file")

// measureFilm is a video's size, upright, in points: its pixels, as a
// player shows them at their own size.
func measureFilm(path string) (m Measure, err error) {
	pool(func() {
		asset := class("AVURLAsset").Send(sel("URLAssetWithURL:options:"), fileURL(path), id(0))
		tracks := asset.Send(sel("tracksWithMediaType:"), str("vide"))
		if tracks == 0 || objc.Send[uint](tracks, sel("count")) == 0 {
			err = errNoMedia
			return
		}
		track := tracks.Send(sel("objectAtIndex:"), uint(0))
		n := objc.Send[size](track, sel("naturalSize"))
		t := objc.Send[struct{ A, B, C, D, X, Y float64 }](track, sel("preferredTransform"))
		w, h := n.W, n.H
		if t.B != 0 || t.C != 0 { // a quarter turn
			w, h = h, w
		}
		if w <= 0 || h <= 0 {
			err = errNoMedia
			return
		}
		m = Measure{W: float32(w), H: float32(h), Pixels: int(math.Max(w, h))}
	})
	return m, err
}

// filmView is AVFoundation's player in a layer of a view of its own: the
// picture of a video, which the stage's controls lie over.
type filmView struct{ view, player, layer id }

func newFilm(ground s.Color) Live {
	v := framed("NSView", rect{size: size{400, 300}})
	player := class("AVPlayer").Send(sel("alloc")).Send(sel("init"))
	layer := class("AVPlayerLayer").Send(sel("playerLayerWithPlayer:"), player)
	layer.Send(sel("setVideoGravity:"), str("AVLayerVideoGravityResizeAspect"))
	layer.Send(sel("setBackgroundColor:"), nscolor(ground).Send(sel("CGColor")))
	v.Send(sel("setLayer:"), layer) // a view that hosts the layer
	v.Send(sel("setWantsLayer:"), true)
	return &filmView{view: v, player: player, layer: layer}
}

func (f *filmView) NativeView() uintptr { return uintptr(f.view) }

func (f *filmView) Show(path string) error {
	item := class("AVPlayerItem").Send(sel("playerItemWithURL:"), fileURL(path))
	if item == 0 {
		return errNoMedia
	}
	f.player.Send(sel("replaceCurrentItemWithPlayerItem:"), item)
	f.player.Send(sel("pause"))
	return nil
}

func (f *filmView) Clear() {
	f.player.Send(sel("pause"))
	f.player.Send(sel("replaceCurrentItemWithPlayerItem:"), id(0))
}

func (f *filmView) Close() {
	parted(f)
	f.Clear()
	f.player.Send(sel("release"))
	f.view.Send(sel("release"))
	f.view, f.player, f.layer = 0, 0, 0
}

func (f *filmView) Ready() bool { return objc.Send[bool](f.layer, sel("isReadyForDisplay")) }

func (f *filmView) Playing() bool { return playing(f.player) }
func (f *filmView) Play()         { play(f.player) }
func (f *filmView) Pause()        { f.player.Send(sel("pause")) }
func (f *filmView) At() (time.Duration, time.Duration) {
	return where(f.player)
}
func (f *filmView) Seek(at time.Duration) { f.player.Send(sel("seekToTime:"), cmAt(at)) }

func playing(p id) bool { return p != 0 && objc.Send[float32](p, sel("rate")) != 0 }

// play plays from the start again what played to its end.
func play(p id) {
	if at, length := where(p); length > 0 && at >= length {
		p.Send(sel("seekToTime:"), cmAt(0))
	}
	p.Send(sel("play"))
}

func where(p id) (at, length time.Duration) {
	item := p.Send(sel("currentItem"))
	if item == 0 {
		return 0, 0
	}
	return objc.Send[cmtime](p, sel("currentTime")).duration(), objc.Send[cmtime](item.Send(sel("asset")), sel("duration")).duration()
}

// A sound, on a card of its own: its name, how long it is, what it is, and
// the bar it plays on.
func readSound(path string) (Page, error) {
	var length time.Duration
	var err error
	pool(func() {
		asset := class("AVURLAsset").Send(sel("URLAssetWithURL:options:"), fileURL(path), id(0))
		tracks := asset.Send(sel("tracksWithMediaType:"), str("soun"))
		if tracks == 0 || objc.Send[uint](tracks, sel("count")) == 0 {
			err = errNoMedia
			return
		}
		length = objc.Send[cmtime](asset, sel("duration")).duration()
	})
	if err != nil {
		return nil, err
	}
	return &soundPage{path: path, length: length}, nil
}

type soundPage struct {
	path   string
	length time.Duration
	player id // made as the page shows, on the main thread
}

func (p *soundPage) View(h Here) {
	if p.player == 0 {
		p.player = class("AVPlayer").Send(sel("alloc")).Send(sel("initWithURL:"), fileURL(p.path))
	}
	ui.OnCleanup(func() {
		if p.player != 0 {
			p.player.Send(sel("pause"))
			p.player.Send(sel("release"))
			p.player = 0
		}
	})
	ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(p.path), "."))
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		kit.Raise(ui.Column(), theme.Float).Style(s.Width(s.Fill), s.MaxWidth(theme.SoundCard), s.Gap(theme.SM), s.Padding(theme.SheetPad)).Children(func() {
			ui.Row().Style(s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
				kit.Icon(kit.SymWave, theme.IconHead, theme.Secondary)
				ui.Text(filepath.Base(p.path)).Style(theme.Body, s.FontWeight(s.Semibold), s.SingleLine(true)).TruncateMiddle()
			})
			ui.Text(locales.GallerySoundAbout(kit.Clip(p.length), ext)).Style(theme.Note, s.TextColor(theme.Secondary))
			playbar(p, h, ui.NewSignal(false), theme.Label, theme.Secondary)
		})
	})
}

func (p *soundPage) Playing() bool { return playing(p.player) }
func (p *soundPage) Play() {
	if p.player != 0 {
		play(p.player)
	}
}
func (p *soundPage) Pause() {
	if p.player != 0 {
		p.player.Send(sel("pause"))
	}
}
func (p *soundPage) At() (time.Duration, time.Duration) {
	if p.player == 0 {
		return 0, p.length
	}
	return where(p.player)
}
func (p *soundPage) Seek(at time.Duration) {
	if p.player != 0 {
		p.player.Send(sel("seekToTime:"), cmAt(at))
	}
}

// playbar is what plays a Player and tells where it is: a button, the time,
// a bar to go anywhere along, and how long it is. It follows the player
// while it shows, a few times a second, and on whether it plays.
func playbar(p Player, h Here, on *ui.Signal[bool], ink, soft s.Color) {
	pos := ui.NewSignal(0.0)
	length := ui.NewSignal(time.Duration(0))
	c := ui.Current()
	var again func()
	var look func()
	look = func() {
		at, n := p.At()
		pos.Set(at.Seconds())
		length.Set(n)
		on.Set(p.Playing())
		again = c.After(theme.PlayLook, look)
	}
	c.Post(look)
	ui.OnCleanup(func() {
		if again != nil {
			again()
		}
	})
	ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
		ui.DynamicOn(on.Get, func(playing bool) {
			icon, label := kit.SymPlay, locales.GalleryPlay()
			if playing {
				icon, label = kit.SymPause, locales.GalleryPause()
			}
			ui.ButtonBase().Label(label).Tooltip(label).OnClick(func() {
				if p.Playing() {
					p.Pause()
				} else {
					p.Play()
				}
				on.Set(p.Playing())
			}).Style(s.Width(theme.Pt(theme.Tool)), s.Height(theme.Pt(theme.Tool)), s.Radius(theme.RadiusRound), s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(theme.Hover)), s.Pressed(s.Background(theme.Held))).
				Children(func() { kit.Icon(icon, theme.IconRow, ink) })
		})
		ui.Text(func() string { return kit.Clip(time.Duration(pos.Get() * float64(time.Second))) }).Style(theme.Note, theme.Figures, s.TextColor(soft))
		ui.DynamicOn(length.Get, func(n time.Duration) {
			ui.Slider(pos, 0, max(n.Seconds(), 1)).Label(locales.GalleryPlace()).OnChange(func() {
				p.Seek(time.Duration(pos.Peek() * float64(time.Second)))
			}).Style(s.Grow(1))
		})
		ui.Text(func() string { return kit.Clip(length.Get()) }).Style(theme.Note, theme.Figures, s.TextColor(soft))
	})
}

// readyLook is how often the stage asks a view of the system's whether it
// drew.
const readyLook = 50 * time.Millisecond

// player is what plays of the file i, nil for a file that does not play.
func (sit *sitting) player(i int) Player {
	l := sit.pages[i]
	if l == nil {
		return nil
	}
	if p, ok := l.live.Peek().(Player); ok {
		return p
	}
	if p, ok := l.drawn.Peek().(Player); ok {
		return p
	}
	return nil
}

// film is the video of the file i, in its view of the system's, nil for a
// file that is no video.
func (sit *sitting) film(i int) Player {
	l := sit.pages[i]
	if l == nil {
		return nil
	}
	p, _ := l.live.Peek().(Player)
	return p
}

// CanPlay reports whether the file that shows plays, as what reads it
// follows; PlayPause plays it or pauses it.
func (v *Viewer) CanPlay() bool {
	sit := v.now.Get()
	if sit == nil || sit.at == nil || sit.leaving.Get() {
		return false
	}
	l := sit.pages[sit.at.Get()]
	if l == nil {
		return false
	}
	_, live := l.live.Get().(Player)
	_, drawn := l.drawn.Get().(Player)
	return live || drawn
}

func (v *Viewer) PlayPause() {
	if sit := v.now.Peek(); sit != nil {
		sit.playPause()
	}
}

// playPause plays what shows, or pauses it (Option-Space).
func (sit *sitting) playPause() bool {
	p := sit.player(sit.at.Peek())
	if p == nil {
		return false
	}
	if p.Playing() {
		p.Pause()
	} else {
		p.Play()
	}
	return true
}

// filmBar is the bar a video plays on, along the foot of its picture, which
// comes and goes with the stage's controls. It comes by itself as the video
// i shows and waits, turned to, paused or played to its end: the bar is the
// way to play it.
func (sit *sitting) filmBar(i int, p Player) {
	on := ui.NewSignal(false)
	waits := func() bool { return sit.at.Get() == i && !on.Get() }
	come := func(yes, _ bool) {
		if yes {
			sit.poke(true)
		}
	}
	ui.Watch(waits, come)
	come(ui.Untrack(waits), false)
	kit.Raise(ui.Box(), theme.Float).Style(s.Position(s.Absolute), s.Left(theme.SM), s.Right(theme.SM), s.Bottom(theme.SM), s.Padding(theme.XS, theme.SM), ui.LiveOpacity(sit.shown)).
		IgnoreInput(func() bool { return sit.shown.Target() == 0 }).Children(func() {
		playbar(p, Here{Back: func() { sit.root.Focus() }}, on, theme.Label, theme.Secondary)
	})
}

// playKept is how far a video played.
type playKept time.Duration

func (f *filmView) Keep() any {
	at, _ := f.At()
	if at <= 0 {
		return nil
	}
	return playKept(at)
}

func (f *filmView) Restore(v any) {
	if at, ok := v.(playKept); ok {
		f.Seek(time.Duration(at))
	}
}
