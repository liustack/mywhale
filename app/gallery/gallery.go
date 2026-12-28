// Package gallery shows files one by one in a page of the window: a column
// of thumbnails at the left, as Preview has, and a stage of mygo's at the
// right, on which a kind of file draws the file and nothing more, and which
// turns them with the arrows and with two fingers.
package gallery

import (
	"image"
	"math"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Options are what the gallery is given of the window and the system.
type Options struct {
	// Kinds tells how a file shows, nil for the system's kinds (System).
	Kinds func(path string) Kind
	// Window is the window's NSWindow*, and Forward hands the content a
	// scroll found over a view of the system's (mygo's Window.ForwardEvent).
	// Without them, as in tests, no event monitor watches the window, and
	// the keys and swipes over the system's views stay theirs.
	Window  func() uintptr
	Forward func(event uintptr) bool
	// Open opens a file in its default app, Reveal shows it in Finder.
	Open, Reveal func(path string) error
	// Lead is how much room the head of the page leaves at its left, for
	// what the window has there: the traffic lights, as the sidebar is
	// folded. Nil leaves a little.
	Lead func() float32
	// Talk is how one talks to a whale about the file that shows.
	Talk  kit.PageTalk
	Trial Trial
}

// Viewer lays the gallery in the box it is laid out in, and takes it away
// again.
type Viewer struct {
	o     Options
	now   *ui.Signal[*sitting]
	box   ui.Element             // the box View lays it out in, always there
	size  ui.Reader[ui.Size]     // the box's
	dark  *ui.Signal[bool]       // the squares under a see-through picture are dark, from one time to the next
	kept  map[string]any         // where one was in each file, as long as the app runs (Keeper)
	goals map[string]kit.Pointed // the places in files to go to as they show
	talk  *ui.Signal[float32]    // how high the field to talk in is, under the strip
	// again opens the gallery as it was, once the window is made anew, as when
	// the language changes. Nil while nothing was open.
	again func()
}

// NewViewer makes the gallery of a window, closed.
func NewViewer(o Options) *Viewer {
	if o.Kinds == nil {
		o.Kinds = System
	}
	if o.Lead == nil {
		o.Lead = func() float32 { return theme.SM }
	}
	return &Viewer{o: o, now: ui.NewSignal[*sitting](nil), dark: ui.NewSignal(false), kept: map[string]any{}, goals: map[string]kit.Pointed{}, talk: ui.NewSignal[float32](0)}
}

// Showing reports whether the gallery is open, as what reads it follows.
func (v *Viewer) Showing() bool {
	sit := v.now.Get()
	return sit != nil && !sit.leaving.Get()
}

// Show opens the gallery on paths, at showing first. from is where the file
// i shows in the window, false when it does not: the gallery grows out of it
// and goes back into it. Call it on the UI thread.
func (v *Viewer) Show(paths []string, at int, from func(i int) (ui.Rect, bool)) {
	if len(paths) == 0 {
		return
	}
	if from == nil {
		from = func(int) (ui.Rect, bool) { return ui.Rect{}, false }
	}
	if was := v.now.Peek(); was != nil {
		was.end()
	}
	at = min(max(at, 0), len(paths)-1)
	sit := &sitting{v: v, paths: paths, start: at, place: from, opened: time.Now()}
	sit.from = func(i int) (ui.Rect, bool) { // where the window has it, on the stage
		r, ok := from(i)
		o := sit.origin()
		return ui.Rect{X: r.X - o.X, Y: r.Y - o.Y, W: r.W, H: r.H}, ok
	}
	sit.begin()
	v.now.Set(sit)
}

// Hide closes the gallery, as Escape does. Call it on the UI thread.
func (v *Viewer) Hide() {
	if sit := v.now.Peek(); sit != nil {
		sit.leave()
	}
}

// Turn goes by files, -1 the one before: the menu's way.
func (v *Viewer) Turn(by int) {
	if sit := v.now.Peek(); sit != nil {
		sit.turn(by)
	}
}

// CanTurn reports whether there is a file by files away, as what reads it
// follows.
func (v *Viewer) CanTurn(by int) bool {
	sit := v.now.Get()
	if sit == nil || sit.at == nil {
		return false
	}
	to := sit.at.Get() + by
	return to >= 0 && to < len(sit.paths)
}

// Strip reports whether the row of thumbnails shows, ToggleStrip shows or
// hides it (Option-S).
func (v *Viewer) Strip() bool {
	sit := v.now.Get()
	return sit != nil && sit.strip != nil && sit.strip.Get()
}

func (v *Viewer) ToggleStrip() {
	if sit := v.now.Peek(); sit != nil && sit.strip != nil {
		sit.strip.Set(!sit.strip.Peek())
	}
}

// Path is the file that shows, "" while closed.
func (v *Viewer) Path() string {
	sit := v.now.Get()
	if sit == nil || sit.at == nil {
		return ""
	}
	return sit.paths[sit.at.Get()]
}

// Zoomable reports whether the file that shows is a picture that zooms, as
// what reads it follows.
func (v *Viewer) Zoomable() bool {
	sit := v.now.Get()
	if sit == nil || sit.at == nil || sit.leaving.Get() {
		return false
	}
	return sit.zoomable(sit.pages[sit.at.Get()]) || sit.liveZoomer() != nil
}

// Zoom zooms the picture that shows a step in, 1, out, -1, or back to fit,
// 0: Command-Plus, -Minus and -0.
func (v *Viewer) Zoom(way int) {
	if sit := v.now.Peek(); sit != nil {
		sit.zoomBy(way)
	}
}

// ActualSize shows the picture at its own size, or back as it was (Z).
func (v *Viewer) ActualSize() {
	if sit := v.now.Peek(); sit != nil {
		sit.actualSize()
	}
}

// Clear reports whether the picture that shows has pixels one sees through,
// which lie on squares, as what reads it follows.
func (v *Viewer) Clear() bool {
	sit := v.now.Get()
	if sit == nil || sit.at == nil {
		return false
	}
	l := sit.pages[sit.at.Get()]
	return sit.zoomable(l) && l.size.Get().Clear
}

// DarkSquares reports whether the squares are dark, ToggleSquares turns
// them light or dark.
func (v *Viewer) DarkSquares() bool { return v.dark.Get() }

func (v *Viewer) ToggleSquares() { v.dark.Set(!v.dark.Peek()) }

// ours is the page a kind of ours drew of the file that shows, nil for
// another file, as what reads it follows.
func (v *Viewer) ours() Page {
	sit := v.now.Get()
	if sit == nil || sit.at == nil || sit.leaving.Get() {
		return nil
	}
	l := sit.pages[sit.at.Get()]
	if l == nil {
		return nil
	}
	return l.drawn.Get()
}

// CanSource reports whether the file that shows shows its source too, and
// Source whether it does now; ToggleSource turns between them (Command-/).
func (v *Viewer) CanSource() bool { p, ok := v.ours().(Sourced); return ok && p.HasSource() }

func (v *Viewer) Source() bool {
	p, ok := v.ours().(Sourced)
	return ok && p.ShowsSource()
}

func (v *Viewer) ToggleSource() {
	if p, ok := ui.Untrack(v.ours).(Sourced); ok {
		p.ToggleSource()
	}
}

// Chosen reports whether something is chosen in the file that shows, to talk
// about, and Point puts it above the field to talk in.
func (v *Viewer) Chosen() bool { p, ok := v.ours().(Pointed); return ok && p.Chosen() }

func (v *Viewer) Point() {
	if p, ok := ui.Untrack(v.ours).(Pointed); ok && ui.Untrack(p.Chosen) {
		p.Point()
	}
}

// CanSearch reports whether the file that shows finds within itself, and
// Search has it start to (Command-F).
func (v *Viewer) CanSearch() bool { return v.searched() != nil || v.finder() != nil }

// searched is the page of ours that finds within itself now: one with a
// source only while that shows.
func (v *Viewer) searched() Searched {
	page := v.ours()
	if s, ok := page.(Sourced); ok && !s.ShowsSource() {
		return nil
	}
	p, _ := page.(Searched)
	return p
}

func (v *Viewer) Search() bool {
	if p := ui.Untrack(v.searched); p != nil {
		p.Search()
		return true
	}
	if l := ui.Untrack(v.finder); l != nil {
		l.finding.Set(true)
		return true
	}
	return false
}

// Finds reports whether the bar that finds in the file is out, and FindStep
// goes on to the next found, 1, or the one before, -1.
func (v *Viewer) Finds() bool {
	l := v.finder()
	return l != nil && l.finding.Get()
}

func (v *Viewer) FindStep(way int) bool {
	if !ui.Untrack(v.Finds) {
		return false
	}
	ui.Untrack(v.finder).step(way)
	return true
}

// finder is the page of the file that shows, if its view of the system's
// finds in it, as what reads it follows.
func (v *Viewer) finder() *leaf {
	sit := v.now.Get()
	if sit == nil || sit.at == nil || sit.leaving.Get() {
		return nil
	}
	l := sit.pages[sit.at.Get()]
	if l == nil {
		return nil
	}
	if _, ok := l.live.Get().(Finder); !ok {
		return nil
	}
	return l
}

// CanFill reports whether the file that shows is one that can take all of the
// window (Kind.Whole), and Fills whether it does. ToggleFill turns it.
func (v *Viewer) CanFill() bool {
	sit := v.now.Get()
	return sit != nil && sit.at != nil && !sit.leaving.Get() && sit.whole()
}

func (v *Viewer) Fills() bool { return v.CanFill() && v.now.Get().fill.Get() }

func (v *Viewer) ToggleFill() {
	if ui.Untrack(v.CanFill) {
		sit := v.now.Peek()
		sit.fill.Set(!sit.fill.Peek())
		sit.root.Focus()
	}
}

// CanWrap reports whether the file that shows has lines that wrap, Wraps
// whether they do now; ToggleWrap turns them.
func (v *Viewer) CanWrap() bool { _, ok := v.ours().(Wrapped); return ok }

func (v *Viewer) Wraps() bool {
	p, ok := v.ours().(Wrapped)
	return ok && p.Wraps()
}

func (v *Viewer) ToggleWrap() {
	if p, ok := ui.Untrack(v.ours).(Wrapped); ok {
		p.ToggleWrap()
	}
}

// sitting is one time the gallery is open, from the click on a file to the
// key that closes it.
type sitting struct {
	v      *Viewer
	c      *ui.Context
	paths  []string
	kinds  []Kind
	start  int
	place  func(int) (ui.Rect, bool) // where a file shows, in the window
	from   func(int) (ui.Rect, bool) // the same, on the stage
	opened time.Time

	at *ui.Signal[int] // the file that shows, or that a turn heads for
	// pos is where the pages are, in pages: at, or on the way to it.
	pos *ui.Animated
	// light is how far the stage came in, 1 open; grown how far the file
	// that opened it grew out of the place it was, 1 at its own.
	light, grown *ui.Animated
	lit          bool             // the stage set out to come in
	growing      *ui.Signal[bool] // a file grows out of its place, or goes back into it
	grower       int              // which
	leaving      *ui.Signal[bool]
	missing      *ui.Signal[bool] // the file that shows is not on the disk
	fill         *ui.Signal[bool] // it has all of the window
	// shown is how far the controls on the stage show, strip whether the
	// column of thumbnails does.
	shown *ui.Animated
	strip *ui.Signal[bool]
	rest  func() // stops the wait before the controls go
	// marking tells a drag marks a part of the file that shows, drawn is what
	// it drew so far, hand that the button is down, and seen a part somebody
	// came back to see. last is how the file was as it was last looked for.
	marking *ui.Signal[bool]
	drawn   *ui.Signal[rubber]
	hand    bool
	seen    *ui.Signal[visited]
	last    looked
	// pageAt is which page of how many shows, of a file of pages, and
	// pageShown how far the note of it shows; pageRest stops its wait.
	pageAt    *ui.Signal[[2]int]
	pageShown *ui.Animated
	pageRest  func()
	// grid tells the overview of all the files shows, info the info of the
	// one that shows; names are what the system calls their kinds.
	grid, info *ui.Signal[bool]
	names      map[int]*ui.Signal[string]
	over       *ui.Signal[int]
	pointer    ui.Point     // where it was last, on the stage
	way        int          // the way it turned last, or the fingers pull: 1 on, -1 back
	near       map[int]bool // the files whose views of the system's are to be
	left       int          // the file that slides off, until the pages rest, -1 for none
	picked     bool         // the pages went to a file at once, and the window has yet to draw it

	g     gesture
	pages map[int]*leaf
	later []*leaf // what waits to wake (soon)
	thumb map[int]*ui.Signal[squared]
	// thumbed is how each file was on the disk as its thumbnail was made.
	thumbed map[int]stamp
	pools   map[string]*views
	dark    *ui.Signal[bool]    // the squares under a picture are dark
	tiles   map[bool]*ui.Bitmap // a tile of them, light and dark
	stop    func()              // takes the event monitor off
	root    ui.Element          // the page, which has the keyboard
	floor   ui.Element          // the stage in it, right of the column
	low     ui.Element          // the field to talk in, and its buttons
	gone    bool
}

// leaf is a file near the one that shows: how large it is, its still, its
// view of the system's while it is the one that shows or the next, and why
// it cannot show, if it cannot.
type leaf struct {
	i      int
	kind   Kind
	size   *ui.Signal[Measure] // none until measured
	still  *ui.Signal[*ui.Bitmap]
	px     int // the pixels of the still's longer side
	failed *ui.Signal[error]
	live   *ui.Signal[Live]
	drawn  *ui.Signal[Page]  // what a kind of ours read
	drew   *ui.Signal[*drew] // what a document's view drew before (Plain)
	// depicts counts the pictures begun of what its view drew, and depicted is
	// the last one there is.
	depicts, depicted int
	// finding tells the bar that finds in a view of the system's is out,
	// writing that another program writes the file still.
	finding, writing *ui.Signal[bool]
	// step goes on to the next found, 1, or the one before, -1, while the bar is out.
	step func(way int)
	z    *zoom // a picture's, made as its page is laid out
	// cover is how much the still shows over the view of the system's that
	// came under it, made as its page is laid out.
	cover *ui.Animated
	// asked tells its still was asked for, sharp that one as large as the
	// picture was, as it zoomed in, and kept that the still drew and gave
	// back its pixels.
	asked, sharp, kept bool
	// gen is which reading of the file what comes of it is of: it counts up
	// as the file changes, and what comes of an older reading is let go.
	gen int
}

// gesture is two fingers on the touchpad: how far they moved the pages, and
// the way they go once that shows.
type gesture struct {
	on     bool
	from   float32   // pos as they touched
	moved  float32   // in points
	last   time.Time // when they last moved the files
	lock   int       // 0 not known, 1 sideways, 2 up and down, 3 moving a picture zoomed in, 4 zooming a picture that fits
	flings bool      // the momentum after they left, which the stage takes
	wheel  time.Time
	// pan is the picture zoomed in as they touched, and its edge that
	// showed, by which they turn instead: -1 the left, 1 the right, 2 both.
	// x, y is where they would have moved it, past its ends.
	pan  *leaf
	edge int
	x, y float32
}

func (sit *sitting) begin() {
	sit.c = ui.Current()
	sit.at, sit.grower = ui.NewSignal(sit.start), sit.start
	sit.leaving, sit.growing, sit.missing = ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false)
	sit.strip, sit.fill = ui.NewSignal(true), ui.NewSignal(false)
	sit.over = ui.NewSignal(0)
	sit.rest, sit.pageRest = func() {}, func() {}
	sit.pageAt = ui.NewSignal([2]int{})
	sit.marking, sit.drawn, sit.seen, sit.last = ui.NewSignal(false), ui.NewSignal(rubber{}), ui.NewSignal(visited{}), looked{at: -1}
	sit.grid, sit.info, sit.names = ui.NewSignal(false), ui.NewSignal(false), map[int]*ui.Signal[string]{}
	sit.way, sit.left = 1, -1
	sit.pages, sit.thumb, sit.thumbed, sit.pools = map[int]*leaf{}, map[int]*ui.Signal[squared]{}, map[int]stamp{}, map[string]*views{}
	sit.dark, sit.tiles = sit.v.dark, map[bool]*ui.Bitmap{}
	sit.kinds = make([]Kind, len(sit.paths))
	for i, p := range sit.paths {
		sit.kinds[i] = sit.v.o.Kinds(p)
	}
	sit.near1()
	sit.watch()
	sit.trace("open %d of %d, %s", sit.start, len(sit.paths), filepath.Base(sit.paths[sit.start]))
}

// animate makes the values that move the stage, as it is laid out: they
// last as long as it does.
func (sit *sitting) animate() {
	sit.pos = ui.NewAnimated(float32(sit.at.Peek()), theme.Slide)
	sit.light = ui.NewAnimated(0, theme.Fade)
	// The stage waits for the still of the file that opened it a while, to
	// come in with it. A live kind that does not measure fills the frame
	// and has nothing to wait for; one that measures waits for its shape.
	ui.OnCleanup(sit.c.After(theme.OpenWait, sit.lightUp))
	if k := sit.kinds[sit.start]; k.Measure == nil && (k.Live != nil || k.Still == nil && k.Read == nil) {
		sit.c.Post(sit.lightUp)
	}
	sit.grown = ui.NewAnimated(0, theme.Slide)
	sit.shown = ui.NewAnimated(1, ui.Animation{Duration: theme.ControlsIn, Ease: ui.EaseOut, NonMotion: true})
	sit.pageShown = ui.NewAnimated(0, ui.Animation{Duration: theme.ControlsIn, Ease: ui.EaseOut, NonMotion: true})
	ui.OnCleanup(func() { sit.pageRest() })
	sit.idle()
}

// stride is how far apart the pages are: the stage's width, and a gap, on
// whole pixels, or a page at rest would lie between two and blur its edges.
func (sit *sitting) stride() float32 {
	scale := sit.c.Scale().Get()
	return float32(math.Round(float64(sit.area().Width*(1+theme.StageGap/100)*scale))) / scale
}

// turn goes by files, and stops at the ends.
func (sit *sitting) turn(by int) {
	if sit.leaving.Peek() || by == 0 {
		return
	}
	to := min(max(sit.at.Peek()+by, 0), len(sit.paths)-1)
	sit.go_(to)
}

// go_ slides the pages to the file to, as fingers and arrows turn them.
func (sit *sitting) go_(to int) {
	sit.become(to)
	sit.pos.Animate(float32(to), theme.Slide)
	if sit.pos.Settled() {
		sit.rested() // with less motion asked for, it is there
	}
}

// pick shows the file to at once, as a click on its thumbnail does. The pages do
// not slide there: only those next to the file are laid out, so the one that
// showed would go, and the one beside the file pass by before it. A view of the
// system's keeps its file until the window drew this one (soon): emptied now, it
// would leave the stage bare for that long.
func (sit *sitting) pick(to int) {
	if sit.leaving.Peek() {
		return
	}
	sit.become(to)
	sit.pos.Jump(float32(to))
	sit.picked = true
}

// become makes the file to the one that shows. The one that did keeps its view
// until the pages rest.
func (sit *sitting) become(to int) {
	if was := sit.at.Peek(); to != was {
		if p := sit.player(was); p != nil {
			p.Pause() // what plays stops as it turns away
		}
		sit.way = 1
		if to < was {
			sit.way = -1
		}
		sit.at.Set(to)
		sit.left = was
		sit.marking.Set(false)
		sit.seen.Set(visited{})
		if !sit.kinds[to].Whole {
			sit.fill.Set(false)
		}
		sit.near1()
		sit.c.Announce(locales.GalleryTurned(filepath.Base(sit.paths[to]), to+1, len(sit.paths)))
		sit.trace("turn to %d", to)
	}
}

// rested is the pages coming to rest: the file that slid off gives its view
// back, for the next one.
func (sit *sitting) rested() {
	if sit.left < 0 || sit.g.on || sit.gone {
		return
	}
	sit.left = -1
	sit.near1()
}

// heads has the file the fingers pull in get its view, should it lie the
// other way than the one that had it ready.
func (sit *sitting) heads() {
	off := sit.pos.Peek() - float32(sit.at.Peek())
	if off*float32(sit.way) >= 0 {
		return
	}
	sit.way = -sit.way
	sit.near1()
}

// whole reports whether the file that shows has all of the stage, as what
// reads it follows.
func (sit *sitting) whole() bool { return sit.kinds[sit.at.Get()].Whole }

// rests reports whether the file i shows and the pages are at rest on it, as
// what reads it follows.
func (sit *sitting) rests(i int) bool {
	return sit.at.Get() == i && !sit.leaving.Get() && sit.pos.Settled() && abs(sit.pos.Get()-float32(i)) < 0.01
}

// near1 has the files near the one that shows ready, and lets go of those
// far from it: stills two either way, the system's view of the file that
// shows and of the next, the way it turns. While one slides off, or a click
// just went away from it, it keeps its view, and the next one waits. A document the other way that never
// showed gets a view for as long as it takes to leave a picture (drew), after the
// next one left its own, if there are no views for both.
func (sit *sitting) near1() {
	at := sit.at.Peek()
	for i, l := range sit.pages {
		if (i < at-3 || i > at+3) && i != sit.left {
			sit.drop(l)
			delete(sit.pages, i)
		}
	}
	for i := max(at-2, 0); i <= min(at+2, len(sit.paths)-1); i++ {
		l := sit.leafOf(i)
		if !l.asked {
			l.asked = true
			sit.ask(l)
		}
	}
	next := at + sit.way
	if sit.left >= 0 {
		next = sit.left
	}
	sit.near = map[int]bool{at: true, next: true}
	later := []int{next}
	if back := at - sit.way; sit.left < 0 && !sit.g.on && sit.needs(sit.pages[back]) {
		later = append(later, back)
		if l := sit.pages[back]; l.live.Peek() != nil && l.depicted == l.depicts {
			sit.sleep(l) // its picture is of another size or an older file: it shows anew, from its top
		}
		sit.near[back] = true
		if name := sit.kinds[back].Name; name == sit.kinds[at].Name && next >= 0 && next < len(sit.kinds) && name == sit.kinds[next].Name {
			out := next
			if sit.needs(sit.pages[next]) {
				out = back
			}
			delete(sit.near, out)
		}
	}
	for i, l := range sit.pages {
		if !sit.near[i] {
			sit.sleep(l)
		}
	}
	if l := sit.pages[at]; l != nil {
		sit.wake(l)
	}
	// The others a frame later each: two views of the system's made in one
	// frame would make it late.
	for _, i := range later {
		if l := sit.pages[i]; l != nil && sit.left < 0 {
			sit.later = append(sit.later, l)
		}
	}
}

// soon wakes a file waiting for its view of the system's, once a frame, has the
// view of a file a click went away from given back, now that another drew, and
// lets go of the pixels of the still that drew.
func (sit *sitting) soon() {
	if sit.picked {
		sit.picked = false
		sit.rested()
	}
	sit.keep()
	sit.arrive()
	for len(sit.later) > 0 {
		l := sit.later[0]
		sit.later = sit.later[1:]
		if sit.pages[l.i] == l && sit.near[l.i] && l.live.Peek() == nil {
			sit.wake(l)
			return
		}
	}
}

func (sit *sitting) leafOf(i int) *leaf {
	if l := sit.pages[i]; l != nil {
		return l
	}
	l := &leaf{i: i, kind: sit.kinds[i], size: ui.NewSignal(Measure{}), still: ui.NewSignal[*ui.Bitmap](nil), failed: ui.NewSignal[error](nil), live: ui.NewSignal[Live](nil), drawn: ui.NewSignal[Page](nil), drew: ui.NewSignal[*drew](nil), finding: ui.NewSignal(false), writing: ui.NewSignal(false)}
	sit.pages[i] = l
	return l
}

// pixels is how many pixels the longer side of a still needs, to be sharp
// on this screen as large as the stage shows it.
func (sit *sitting) pixels() int {
	size := ui.Untrack(sit.area)
	return int(math.Ceil(float64(max(size.Width, size.Height) * sit.c.Scale().Peek())))
}

// ask has a file measured and its still made away from the UI thread: a
// picture's as large as it shows in the frame, on this screen.
func (sit *sitting) ask(l *leaf) {
	k := l.kind
	path, px, c, gen := sit.paths[l.i], sit.pixels(), sit.c, l.gen
	if k.Read != nil {
		go func() {
			page, err := k.Read(path)
			c.Post(func() {
				if gen == l.gen {
					sit.read(l, page, err)
				}
			})
		}()
		return
	}
	if k.Still == nil && k.Measure == nil || k.Plain && k.Measure == nil {
		return // nothing to measure, and no still for the page
	}
	f, scale := ui.Untrack(sit.frame), c.Scale().Peek()
	go func() {
		if k.Measure != nil {
			m, err := k.Measure(path)
			c.Post(func() {
				if gen == l.gen {
					sit.measured(l, m, err)
				}
			})
			if err != nil {
				return
			}
			px = fitted(k, m, f, scale)
		}
		if k.Still == nil || k.Plain {
			return
		}
		img, err := k.Still(path, px)
		c.Post(func() { sit.got(l, gen, img, err) })
	}()
}

// fitted is how many pixels the longer side of a still needs, as large as
// the file shows in the frame f: its own at most, for what has pixels.
func fitted(k Kind, m Measure, f ui.Rect, scale float32) int {
	by := placed(k, m, f).W / m.W
	px := int(math.Ceil(float64(max(m.W, m.H) * by * scale)))
	if m.Pixels > 0 {
		px = min(px, m.Pixels)
	}
	return max(px, 1)
}

func (sit *sitting) read(l *leaf, page Page, err error) {
	if sit.gone || sit.pages[l.i] != l {
		return
	}
	switch {
	case err != nil && writing(err, sit.paths[l.i]):
		sit.unwritten(l) // what showed of it stays
	case err != nil:
		l.failed.Set(err)
	default:
		l.writing.Set(false)
		sit.keepDown(l) // it changed as it showed: one stays where one was in it
		sit.back(l, page)
		l.drawn.Set(page)
	}
	sit.trace("read %d", l.i)
	if l.i == sit.start {
		sit.lightUp()
	}
}

// lightUp has the stage come in, once.
func (sit *sitting) lightUp() {
	if sit.lit || sit.gone {
		return
	}
	sit.lit = true
	sit.light.Animate(1, theme.Fade)
}

func (sit *sitting) measured(l *leaf, m Measure, err error) {
	if sit.gone || sit.pages[l.i] != l {
		return
	}
	if err != nil && writing(err, sit.paths[l.i]) {
		sit.unwritten(l) // what showed of it stays
		if l.i == sit.start {
			sit.lightUp()
		}
		return
	}
	if err != nil {
		l.failed.Set(err)
		if l.i == sit.start {
			sit.lightUp() // to say so
		}
		return
	}
	l.writing.Set(false)
	l.size.Set(m)
	sit.trace("measured %d %gx%g", l.i, m.W, m.H)
	if l.i == sit.start && (l.kind.Still == nil || l.kind.Plain) {
		sit.lightUp() // its shape was all it waited for
	}
}

func (sit *sitting) got(l *leaf, gen int, img image.Image, err error) {
	if sit.gone || sit.pages[l.i] != l || gen != l.gen {
		return
	}
	switch {
	case err != nil && l.kind.Live == nil:
		l.failed.Set(err) // nothing else would show it
		if l.i == sit.start {
			sit.lightUp()
		}
	case err == nil && img != nil:
		px := max(img.Bounds().Dx(), img.Bounds().Dy())
		if px < l.px {
			return // the one made as it zoomed in came first
		}
		l.px, l.kept = px, false
		l.still.Set(ui.NewBitmap(img))
		sit.trace("still %d %dx%d", l.i, img.Bounds().Dx(), img.Bounds().Dy())
		if l.z != nil && l.z.in() {
			sit.sharpen(l, l.z.k.Target()) // it changed as it showed zoomed in
		}
		sit.opening(l)
		if l.i == sit.start {
			sit.lightUp()
		}
	}
}

// keep has the still of the file that shows give back its pixels, once it
// drew and the pages stopped on it: the GPU keeps what it drew. It decodes
// again from the file, should the pixels be needed.
func (sit *sitting) keep() {
	l := sit.pages[sit.at.Peek()]
	if l == nil || l.kept || l.kind.Measure == nil || abs(sit.pos.Peek()-float32(l.i)) > 0.5 {
		return
	}
	bm := l.still.Peek()
	if bm == nil {
		return
	}
	l.kept = true
	path, px, still := sit.paths[l.i], l.px, l.kind.Still
	bm.ReleasePixelsWith(func() (image.Image, error) { return still(path, px) })
}

// wake gives a file its view of the system's, while one of its kind is free.
func (sit *sitting) wake(l *leaf) {
	if l.kind.Live == nil || l.live.Peek() != nil || l.failed.Peek() != nil {
		return
	}
	p := sit.pools[l.kind.Name]
	if p == nil {
		ground := sit.ground()
		p = &views{make: func() Live { return l.kind.Live(ground) }}
		sit.pools[l.kind.Name] = p
	}
	view := p.take()
	if view == nil {
		return // the page keeps its still
	}
	if err := view.Show(sit.paths[l.i]); err != nil {
		p.give(view)
		if writing(err, sit.paths[l.i]) {
			sit.unwritten(l)
			return
		}
		l.failed.Set(err)
		return
	}
	sit.back(l, view)
	l.live.Set(view)
	sit.trace("wake %d (%s)", l.i, l.kind.Name)
	if l.kind.Plain {
		sit.depict(l, view)
	}
}

// sleep gives the view of a file that is no longer near back.
func (sit *sitting) sleep(l *leaf) {
	if view := l.live.Peek(); view != nil {
		sit.keepDown(l)
		l.live.Set(nil)
		sit.pools[l.kind.Name].give(view)
	}
}

func (sit *sitting) drop(l *leaf) {
	sit.keepDown(l)
	sit.sleep(l)
	l.still.Set(nil)
	l.drawn.Set(nil)
	l.drew.Set(nil)
}

// end lets go of everything the sitting holds: no view of the system's
// stays behind it.
func (sit *sitting) end() {
	if sit.gone {
		return
	}
	sit.gone = true
	sit.rest()
	if sit.stop != nil {
		sit.stop()
	}
	for _, l := range sit.pages {
		sit.drop(l)
	}
	for _, p := range sit.pools {
		p.close()
	}
	sit.pages, sit.pools = nil, nil
	sit.trace("closed")
}

// leave closes the gallery: the file goes back into its place, or the stage
// fades.
func (sit *sitting) leave() {
	if sit.leaving.Peek() {
		return
	}
	sit.leaving.Set(true)
	sit.lit = true
	sit.rest()
	at := sit.at.Peek()
	wait := theme.Fade.Duration
	if sit.fits(at) && !sit.c.Preferences().ReduceMotion && !sit.zoomedIn(at) {
		if !sit.growing.Peek() || sit.grower != at {
			sit.grown.Jump(1)
		}
		sit.grower = at
		sit.growing.Set(true)
		sit.grown.Animate(0, theme.Slide)
		wait = theme.Settle
	} else {
		sit.growing.Set(false)
	}
	sit.light.Animate(0, theme.Fade)
	v := sit.v
	sit.c.After(wait, func() {
		if v.now.Peek() == sit {
			v.now.Set(nil)
		}
	})
}

// key takes the keys of the gallery: those of the views of the system's
// come here first too (watch).
func (sit *sitting) key(k ui.KeyEvent) bool {
	switch {
	case k.Mods == ui.Alt && k.Key == ui.KeyS:
		sit.strip.Set(!sit.strip.Peek())
		return true
	case k.Mods == ui.Cmd && k.Key == ui.KeyW:
		sit.leave()
		return true
	case k.Mods == ui.Alt && k.Key == ui.KeySpace:
		return sit.playPause()
	case k.Mods == ui.Cmd && k.Key == ui.KeySlash:
		if !ui.Untrack(sit.v.CanSource) {
			return false
		}
		sit.v.ToggleSource()
		return true
	case k.Mods == ui.Cmd && k.Key == ui.KeyF:
		return sit.v.Search()
	case k.Mods == ui.Cmd && k.Key == ui.KeyG:
		return sit.v.FindStep(1)
	case k.Mods == ui.Cmd|ui.Shift && k.Key == ui.KeyG:
		return sit.v.FindStep(-1)
	case k.Mods == ui.Alt|ui.Cmd && k.Key == ui.Key6:
		sit.grid.Set(!sit.grid.Peek())
		return true
	case k.Mods == ui.Cmd && k.Key == ui.KeyI:
		sit.info.Set(!sit.info.Peek())
		return true
	case k.Mods == ui.Cmd && (k.Key == ui.KeyEqual || k.Key == ui.KeyMinus || k.Key == ui.Key0):
		by := map[ui.Key]int{ui.KeyEqual: 1, ui.KeyMinus: -1, ui.Key0: 0}[k.Key]
		return sit.zoomBy(by)
	case k.Mods != 0:
		return false
	case k.Key != ui.KeyEscape && ui.Untrack(sit.busy):
		return false
	}
	switch k.Key {
	case ui.KeyEscape, ui.KeySpace, ui.KeyEnter:
		switch {
		case sit.grid.Peek(): // the overview goes first, back to the file that shows
			sit.grid.Set(false)
		case k.Key == ui.KeyEscape && sit.marking.Peek():
			sit.marking.Set(false)
		case k.Key == ui.KeyEscape && sit.fill.Peek():
			sit.fill.Set(false)
		case k.Key == ui.KeyEnter:
			return false
		case !k.Repeat: // the Space that opened it may still be down
			sit.leave()
		}
	case ui.KeyLeft:
		sit.turn(-1)
	case ui.KeyRight:
		sit.turn(1)
	case ui.KeyZ:
		return sit.actualSize()
	default:
		return false
	}
	return true
}

// busy reports whether a key without a modifier is for what has the focus: it
// types in a field, as one to find something in the file, or presses a button
// under the file. A key taken on its way out of a field never becomes a letter.
func (sit *sitting) busy() bool { return sit.c.FocusTakesText() || sit.low.FocusWithin() }

// scroll follows two fingers going sideways, 1:1, and lets them go a page
// at most either way, as far as they threw it. A mouse's wheel turns a file
// a notch, or is left for zooming. Up and down is the file's own.
func (sit *sitting) scroll(ev ui.ScrollEvent) bool {
	g := &sit.g
	if sit.leaving.Peek() {
		return true
	}
	if ui.Untrack(sit.whole) && (ev.Phase == ui.ScrollBegan || !ev.Precise || !g.on && !g.flings) {
		*g = gesture{} // a web page's own, but for the rest of the push that turned to it
		return false
	}
	if !ev.Precise {
		return sit.wheel(ev)
	}
	switch {
	case ev.Phase == ui.ScrollBegan:
		*g = gesture{on: true, from: sit.pos.Peek()}
		sit.pos.Stop()
		g.from = sit.pos.Peek()
		sit.grab()
		return true
	case ev.Momentum || ev.Phase == ui.ScrollNoPhase:
		if g.flings && g.lock == 3 {
			sit.coast(ev)
		}
		return g.flings // what the stage took, it takes on to the end
	case !g.on:
		return false
	}
	if g.lock == 0 && (ev.DX != 0 || ev.DY != 0) {
		sideways := abs(ev.DY) <= theme.SwipeSlope*abs(ev.DX)
		// A picture zoomed in moves, but for a push sideways past the
		// edge it showed as they touched: that turns.
		out := g.edge == 2 || g.edge == -1 && ev.DX < 0 || g.edge == 1 && ev.DX > 0
		switch {
		case g.pan != nil && !(sideways && out):
			g.lock = 3
		case sideways:
			g.lock = 1
		case sit.wheelZooms(ev) && sit.zoomer() != nil:
			g.lock = 4 // a picture has nothing to scroll: up and down zooms it, as a wheel does
		default:
			g.lock = 2
		}
	}
	if g.lock == 3 {
		return sit.pan(ev)
	}
	if g.lock == 4 {
		return sit.fingersZoom(ev)
	}
	if g.lock == 2 {
		if ev.Phase == ui.ScrollEnded || ev.Phase == ui.ScrollCanceled {
			g.on = false
		}
		return false
	}
	stride := sit.stride()
	g.moved += ev.DX
	if ev.Phase == ui.ScrollEnded || ev.Phase == ui.ScrollCanceled {
		g.on, g.flings = false, g.lock == 1
		sit.settle(g.from)
		return true
	}
	if g.lock == 1 {
		sit.pos.Jump(sit.band(g.from + g.moved/stride))
		g.last = sit.c.Now()
		sit.heads()
		sit.poke(false)
	}
	return true
}

// band holds the pages past the first and the last back, more the farther
// they are pulled, as a scroll view does at its ends.
func (sit *sitting) band(p float32) float32 {
	last := float32(len(sit.paths) - 1)
	pull := func(over float32) float32 { return 1 - 1/(over*bandGive+1) }
	switch {
	case p < 0:
		return -pull(-p)
	case p > last:
		return last + pull(p-last)
	}
	return p
}

// bandGive is how readily the pages go past the ends, as UIScrollView's.
const bandGive = 0.55

// settle lets the pages go where the fingers threw them: the next file once
// they would have gone past half the way, the one they started from
// otherwise. Fingers that lay still before they left throw nothing: pos keeps
// the velocity of their last move.
func (sit *sitting) settle(from float32) {
	v := sit.pos.Velocity()
	if sit.c.Now().Sub(sit.g.last) > theme.ThrowRest {
		v = 0
	}
	thrown := sit.pos.Peek() + v*float32(theme.Throw/(1000*(1-theme.Throw)))
	to := int(math.Round(float64(thrown)))
	start := int(math.Round(float64(from)))
	to = min(max(to, start-1, 0), start+1, len(sit.paths)-1)
	sit.go_(to)
}

// wheel zooms a picture by the notches of a mouse's wheel, around the
// pointer, or, as the trial may say, turns a file a notch, once a while, and
// zooms with Command.
func (sit *sitting) wheel(ev ui.ScrollEvent) bool {
	if sit.wheelZooms(ev) {
		if l := sit.zoomer(); l != nil && ev.DY != 0 {
			k := l.z.k.Target() * float32(math.Pow(float64(theme.ZoomWheel), float64(-ev.DY/wheelLine)))
			sit.zoomTo(l, k, sit.pointer, true)
		}
		return true
	}
	now := time.Now()
	if now.Sub(sit.g.wheel) < theme.ControlsIn {
		return true
	}
	d := ev.DY
	if abs(ev.DX) > abs(d) {
		d = ev.DX
	}
	switch {
	case d > 0:
		sit.turn(1)
	case d < 0:
		sit.turn(-1)
	default:
		return true
	}
	sit.g.wheel = now
	return true
}

// wheelZooms reports whether a scroll up and down zooms, rather than turns:
// always, but as the trial may say, with Command only.
func (sit *sitting) wheelZooms(ev ui.ScrollEvent) bool {
	return !sit.v.o.Trial.WheelTurns || ev.Mods&ui.Cmd != 0
}

func abs(x float32) float32 { return float32(math.Abs(float64(x))) }
