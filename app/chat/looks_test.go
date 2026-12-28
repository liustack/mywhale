package chat_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/files"
)

// album is a folder of files to talk about.
type album struct {
	t   *testing.T
	dir string
}

func (a album) write(name string, data []byte) string {
	a.t.Helper()
	path := filepath.Join(a.dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		a.t.Fatal(err)
	}
	return path
}

// photo is a picture of a sky, a sun and a hill, w by h, in which a stretch or
// a cut is easy to see.
func photo(w, h int, sky color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	r := min(w, h) / 6
	for y := range h {
		for x := range w {
			dx, dy := x-w/2, y-h/3
			c := sky
			switch {
			case dx*dx+dy*dy < r*r:
				c = color.NRGBA{255, 244, 214, 255}
			case y > h*2/3+(x-w/2)*(x-w/2)*h/(w*w*2):
				c = color.NRGBA{46, 74, 88, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		panic(err)
	}
	return b.Bytes()
}

var (
	morning = color.NRGBA{142, 188, 214, 255}
	evening = color.NRGBA{226, 150, 110, 255}
	dusk    = color.NRGBA{122, 116, 160, 255}
)

func (a album) sent(name string, data []byte) chat.Attachment {
	path := a.write(name, data)
	return chat.Attachment{Name: name, Path: path, Size: int64(len(data)), Shape: files.Measure(path)}
}

// given is a file a whale handed over just now.
func given(path string, shape files.Shape) artifacts.File {
	info, err := os.Stat(path)
	if err != nil {
		return artifacts.File{Name: filepath.Base(path), Path: path, At: noon, Gone: true}
	}
	return artifacts.File{Name: filepath.Base(path), Path: path, Size: info.Size(), At: noon, Modified: info.ModTime(), Shape: shape}
}

func measured(path string) artifacts.File { return given(path, files.Measure(path)) }

// demo is a file of the demo, which are real ones.
func demo(t *testing.T, world *fake.World, name string) string {
	t.Helper()
	for _, k := range world.Services().Whales.Whales() {
		for _, f := range world.Services().Artifacts.Files(k.ID) {
			if f.Name == name {
				return f.Path
			}
		}
		for _, e := range world.Services().Conversations.Entries(k.ID, 0, 1000) {
			for _, a := range e.Attachments {
				if a.Name == name {
					return a.Path
				}
			}
		}
	}
	t.Fatalf("the demo has no %s", name)
	return ""
}

// looksAt is a conversation of these entries in a window w by h, with the
// pictures draw makes.
func looksAt(t *testing.T, world *fake.World, entries []chat.Entry, o ui.TesterOptions, w, h float32, draw drawer) *talk {
	t.Helper()
	for i := range entries {
		entries[i].ID, entries[i].At = int64(i+1), noon
	}
	o.Now = noon
	k := openIn(t, world, frozen{world.Services().Conversations, entries}, fake.Newborn, "", w, h, o, func(k *talk) { k.peek.Draw = draw })
	k.SetScale(2)
	k.SetLocale("zh-CN")
	k.Advance(time.Second)
	return k
}

type drawer = func(ctx context.Context, path string, w, h, scale float32) (*image.RGBA, error)

func TestLookOfFiles(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the system draws what is in files on macOS")
	}
	for tag, dark := range map[string]bool{"light": false, "dark": true} {
		t.Run(tag, func(t *testing.T) {
			a := album{t, t.TempDir()}
			world := fake.New(func() time.Time { return noon }, 0)
			at := func(name string) string { return demo(t, world, name) }
			report, clip := at("测试报告.pdf"), at("断网重发.mp4")
			changed := measured(report)
			changed.Modified = noon
			high := map[string]float32{"looks-alone": 1200, "looks-together": 1560}
			for scene, entries := range map[string][]chat.Entry{
				"looks-alone": {
					{Kind: chat.User, Delivery: chat.Sent, Attachments: []chat.Attachment{a.sent("手机截图.png", photo(590, 1280, morning))}, Text: "首页在手机上是这样。"},
					{Kind: chat.Whale, Text: "看到了。报告在这。"},
					{Kind: chat.File, Files: []artifacts.File{measured(report)}},
					{Kind: chat.File, Files: []artifacts.File{given(clip, files.Shape{W: 640, H: 400})}},
				},
				"looks-together": {
					{Kind: chat.User, Delivery: chat.Sent, Text: "挑一张当封面。", Attachments: []chat.Attachment{
						a.sent("早.png", photo(800, 600, morning)), a.sent("晚.png", photo(800, 600, evening)), a.sent("暮.png", photo(800, 600, dusk)),
						a.sent("竖.png", photo(600, 800, evening)), a.sent("横幅.png", photo(2400, 300, dusk)), a.sent("长图.png", photo(300, 3000, morning)), a.sent("图标.png", photo(24, 24, evening))}},
					{Kind: chat.User, Delivery: chat.Sent, Text: "数字照报告核。", Attachments: []chat.Attachment{a.sent("上一版.png", photo(640, 400, morning)), {Name: "测试报告.pdf", Path: report, Size: 912, Shape: files.Measure(report)}, {Name: "README.md", Path: at("README.md"), Size: 363}}},
					{Kind: chat.File, Text: "都在这。", Files: []artifacts.File{measured(at("对比图-浅色.png")), measured(at("对比图-深色.png")), given(clip, files.Shape{W: 640, H: 400}), changed,
						measured(at("发布说明-1.4.md")), given(filepath.Join(a.dir, "旧封面.png"), files.Shape{})}},
				},
			} {
				t.Run(scene, func(t *testing.T) {
					k := looksAt(t, world, entries, ui.TesterOptions{Dark: dark, ReduceMotion: true}, 720, high[scene], apptest.Draw)
					apptest.Match(t, k.Tester, "testdata/"+scene+"-"+tag+".png", golden.Tolerance{Channel: 6, PerMille: 2})
				})
			}
		})
	}
}

var (
	errNothing = errors.New("nothing to see")
	red        = color.RGBA{200, 30, 30, 255}
	green      = color.RGBA{30, 160, 60, 255}
)

// painter makes pictures of the one color a file names in its first letter,
// and notes which files it was asked for.
type painter struct {
	asked []string
	shape image.Point // of what is in every file
}

func (p *painter) draw(_ context.Context, path string, w, h, scale float32) (*image.RGBA, error) {
	p.asked = append(p.asked, filepath.Base(path))
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	ink, ok := map[byte]color.RGBA{'r': red, 'g': green}[data[0]]
	if !ok {
		return nil, errNothing
	}
	k := min(w*scale/float32(p.shape.X), h*scale/float32(p.shape.Y), 1)
	img := image.NewRGBA(image.Rect(0, 0, int(float32(p.shape.X)*k), int(float32(p.shape.Y)*k)))
	for i := range img.Pix {
		img.Pix[i] = [4]uint8{ink.R, ink.G, ink.B, ink.A}[i%4]
	}
	return img, nil
}

// later keeps what is to be done aside until it is let go.
type later struct{ waiting []func() }

func (l *later) aside(fn func()) { l.waiting = append(l.waiting, fn) }

// flush does all that waits, and what comes of it.
func (l *later) flush(k *talk) {
	for len(l.waiting) > 0 {
		now := l.waiting
		l.waiting = nil
		for _, fn := range now {
			fn()
		}
		k.Frame()
	}
}

func (k *talk) button(t *testing.T, name string) ui.Rect {
	t.Helper()
	a, ok := k.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("no button %q among %q", name, k.Texts())
	}
	return a.Bounds
}

// ink is the color in the middle of the picture on a card or alone.
func (k *talk) ink(t *testing.T, name string) color.RGBA {
	t.Helper()
	r := k.button(t, "快速查看 "+name)
	return k.Image().RGBAAt(int((r.X+r.W/2)*2)+90, int((r.Y+min(r.H/2, 60))*2)) // beside the mark on a film
}

// Words before, a file, words after: enough to fill the window and to scroll.
func aroundOne(f artifacts.File) (out []chat.Entry) {
	word := func() chat.Entry { return chat.Entry{Kind: chat.Whale, Text: "一句\n\n两句\n\n三句"} }
	for range 8 {
		out = append(out, word())
	}
	out = append(out, chat.Entry{Kind: chat.File, Files: []artifacts.File{f}})
	for range 4 {
		out = append(out, word())
	}
	return out
}

// The room is there before the picture. When it comes nothing moves, whether
// the conversation stands at its end or was scrolled back. That holds for a
// shape nobody knew and for one that is not what it was, too.
func TestAPictureComingMovesNothing(t *testing.T) {
	for name, c := range map[string]struct {
		file  string
		shape files.Shape
		is    image.Point
	}{
		"as measured":  {"a.png", files.Shape{W: 640, H: 400}, image.Pt(640, 400)},
		"not measured": {"a.key", files.Shape{}, image.Pt(400, 640)},
		"changed":      {"a.pdf", files.Shape{W: 600, H: 800}, image.Pt(800, 100)},
		"very long":    {"a.png", files.Shape{W: 100, H: 5000}, image.Pt(100, 5000)},
	} {
		for _, back := range []float32{0, 150, 420, 700} {
			a, p, l := album{t, t.TempDir()}, &painter{shape: c.is}, &later{}
			world := fake.New(func() time.Time { return noon }, 0)
			k := looksAtLater(t, world, aroundOne(given(a.write(c.file, []byte("red")), c.shape)), p, l)
			if back > 0 {
				k.Scroll(ui.Point{X: 360, Y: 300}, 0, -back)
				k.Advance(time.Second)
			}
			before := k.places()
			l.flush(k)
			for range 30 {
				k.Advance(20 * time.Millisecond)
				if now := k.places(); !slices.Equal(now, before) {
					t.Fatalf("%s, %v back: %v became %v", name, back, before, now)
				}
			}
			if len(p.asked) == 0 {
				t.Errorf("%s, %v back: no picture was made", name, back)
			}
		}
	}
}

// places is where every line in the window is.
func (k *talk) places() (out []ui.Rect) {
	for _, a := range k.AccessAll() {
		if a.Role == ui.RoleListItem {
			out = append(out, a.Bounds)
		}
	}
	return out
}

func looksAtLater(t *testing.T, world *fake.World, entries []chat.Entry, p *painter, l *later) *talk {
	t.Helper()
	for i := range entries {
		entries[i].ID, entries[i].At = int64(i+1), noon
	}
	k := openIn(t, world, frozen{world.Services().Conversations, entries}, fake.Newborn, "", 720, 640, ui.TesterOptions{Now: noon}, func(k *talk) {
		k.peek.Draw, k.peek.Aside = p.draw, l.aside
	})
	k.SetScale(2)
	k.Advance(time.Second)
	return k
}

// A file written again shows what is in it now, not what was in it when its
// picture was made.
func TestAChangedFileShowsWhatIsInItNow(t *testing.T) {
	a, p := album{t, t.TempDir()}, &painter{shape: image.Pt(640, 400)}
	path := a.write("封面.png", []byte("red"))
	f := given(path, files.Shape{W: 640, H: 400})
	k := looksAt(t, fake.New(func() time.Time { return noon }, 0), []chat.Entry{{Kind: chat.File, Files: []artifacts.File{f}}}, ui.TesterOptions{}, 720, 640, p.draw)
	check := func(when string, want color.RGBA) {
		t.Helper()
		k.back()
		k.Advance(time.Second)
		if got := k.ink(t, "封面.png"); got != want {
			t.Errorf("%s: it shows %v, the file holds %v", when, got, want)
		}
	}
	check("as handed over", red)
	at := f.Modified
	for _, c := range []struct {
		when, text string
		at         time.Time
		want       color.RGBA
	}{
		{"same size, another time", "gre", at.Add(time.Second), green},
		{"same time, another size", "reds", at.Add(time.Second), red},
		{"an older one put in its place", "gre", at.Add(-time.Hour), green},
	} {
		a.write("封面.png", []byte(c.text))
		if err := os.Chtimes(path, c.at, c.at); err != nil {
			t.Fatal(err)
		}
		check(c.when, c.want)
	}
	n := len(p.asked)
	k.back()
	k.Advance(time.Second)
	if len(p.asked) != n {
		t.Error("a file that did not change was drawn again")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	k.back()
	k.Advance(time.Second)
	if r := k.button(t, "封面.png，不在了"); r.H > 60 || !k.HasText("不在了") {
		t.Errorf("a file that is gone takes %v", r)
	}
}

// What runs when opened is not even drawn, whatever its name says.
func TestWhatRunsIsNotDrawn(t *testing.T) {
	a, p := album{t, t.TempDir()}, &painter{shape: image.Pt(640, 400)}
	script := a.write("跑.command", []byte("red"))
	link := filepath.Join(a.dir, "图.png")
	if err := os.Symlink(script, link); err != nil {
		t.Fatal(err)
	}
	fs := []artifacts.File{given(script, files.Shape{}), given(link, files.Shape{W: 640, H: 400})}
	for _, n := range []string{"装.pkg", "装.dmg", "跑.sh", "跑.app", "跑.js"} {
		fs = append(fs, given(a.write(n, []byte("red")), files.Shape{W: 640, H: 400}))
	}
	k := looksAt(t, fake.New(func() time.Time { return noon }, 0), []chat.Entry{{Kind: chat.File, Files: fs}}, ui.TesterOptions{}, 720, 900, p.draw)
	if len(p.asked) > 0 {
		t.Errorf("pictures were made of %q", p.asked)
	}
	for _, f := range fs {
		if r := k.button(t, "在访达中显示 "+f.Name); r.H > 60 {
			t.Errorf("%s takes %v, room for a picture", f.Name, r)
		}
	}
}

// What the system cannot show is an icon and a name, with no empty room left
// and no icon of its kind in place of a picture.
func TestAFileWithNothingToSeeIsItsName(t *testing.T) {
	a, world := album{t, t.TempDir()}, fake.New(func() time.Time { return noon }, 0)
	var fs []artifacts.File
	var as []chat.Attachment
	for _, n := range []string{"坏.png", "坏.pdf", "坏.pptx", "坏.mov", "表.csv", "包.zip"} {
		fs = append(fs, given(a.write(n, []byte("nothing")), files.Shape{}))
		as = append(as, a.sent("发-"+n, []byte("nothing")))
	}
	k := looksAt(t, world, []chat.Entry{{Kind: chat.User, Delivery: chat.Sent, Attachments: as}, {Kind: chat.File, Files: fs}}, ui.TesterOptions{}, 720, 1200, files.Draw)
	for _, f := range fs {
		for _, n := range []string{f.Name, "发-" + f.Name} {
			if r := k.button(t, "快速查看 "+n); r.H > 60 {
				t.Errorf("%s takes %v", n, r)
			}
		}
	}
}

// Only what is near the screen is drawn, and what was drawn is not drawn again
// when it comes back. What scrolled by before its turn is never drawn.
func TestOnlyWhatIsNearTheScreenIsDrawn(t *testing.T) {
	a, p, l := album{t, t.TempDir()}, &painter{shape: image.Pt(640, 400)}, &later{}
	var entries []chat.Entry
	for i := range 80 {
		entries = append(entries, chat.Entry{Kind: chat.File, Files: []artifacts.File{given(a.write(strconv.Itoa(i)+".png", []byte("red")), files.Shape{W: 640, H: 400})}})
	}
	k := looksAtLater(t, fake.New(func() time.Time { return noon }, 0), entries, p, l)
	mid := ui.Point{X: 360, Y: 300}
	if n := l.waitingNow(k); n > 8 {
		t.Errorf("%d files are looked at for one screen", n)
	}
	for range 40 { // past everything, faster than any picture is made
		k.Scroll(mid, 0, -500)
		k.Frame()
	}
	k.Advance(time.Second)
	l.flush(k)
	if n := len(p.asked); n == 0 || n > 16 {
		t.Errorf("%d pictures were made for the screens at both ends", n)
	}
	n := len(p.asked)
	k.Scroll(mid, 0, 300)
	k.Scroll(mid, 0, -300)
	k.Advance(time.Second)
	l.flush(k)
	seen := map[string]int{}
	for _, f := range p.asked {
		if seen[f]++; seen[f] > 1 {
			t.Errorf("%s was drawn again", f)
		}
	}
	if len(p.asked) > n+3 {
		t.Errorf("a little scrolling made %d more", len(p.asked)-n)
	}
}

func (l *later) waitingNow(*talk) int { return len(l.waiting) }

// A picture fades in. Under Reduce Motion it is just there, and so it is when
// it was made before.
func TestAPictureFadesInOnce(t *testing.T) {
	for _, calm := range []bool{false, true} {
		a, p, l := album{t, t.TempDir()}, &painter{shape: image.Pt(640, 400)}, &later{}
		f := given(a.write("图.png", []byte("red")), files.Shape{W: 640, H: 400})
		world := fake.New(func() time.Time { return noon }, 0)
		k := openIn(t, world, frozen{world.Services().Conversations, []chat.Entry{{ID: 1, Kind: chat.File, At: noon, Files: []artifacts.File{f}}}}, fake.Newborn, "", 720, 640,
			ui.TesterOptions{Now: noon, ReduceMotion: calm}, func(k *talk) { k.peek.Draw, k.peek.Aside = p.draw, l.aside })
		k.SetScale(2)
		k.Advance(time.Second)
		if got := k.ink(t, "图.png"); got == red {
			t.Fatal("it is there before it was made")
		}
		l.flush(k)
		k.Advance(20 * time.Millisecond)
		if there := k.ink(t, "图.png") == red; there != calm {
			t.Errorf("reduce motion %v: just after it came it is all there: %v", calm, there)
		}
		k.Advance(time.Second)
		if got := k.ink(t, "图.png"); got != red {
			t.Errorf("in the end it shows %v", got)
		}
	}
}

// Pressing anywhere on a card looks at the file, growing from the picture.
func TestACardWithAPictureIsLookedAt(t *testing.T) {
	a, p := album{t, t.TempDir()}, &painter{shape: image.Pt(600, 800)}
	f := given(a.write("稿.pdf", []byte("red")), files.Shape{W: 600, H: 800})
	k := looksAt(t, fake.New(func() time.Time { return noon }, 0), []chat.Entry{{Kind: chat.File, Files: []artifacts.File{f}}}, ui.TesterOptions{}, 720, 640, p.draw)
	var from ui.Rect
	n := 0
	k.peek.Show = func(_ []string, at int, where func(int) (ui.Rect, bool)) error { n++; from, _ = where(at); return nil }
	card := k.button(t, "快速查看 稿.pdf")
	for _, y := range []float32{card.Y + 4, card.Y + card.H/2, card.Y + card.H - 10} {
		k.ClickAt(ui.Point{X: card.X + card.W/2, Y: y})
		k.Advance(time.Second)
	}
	if n != 3 {
		t.Errorf("three presses looked %d times", n)
	}
	if got, want := from.W/from.H, float32(0.75); got < want-0.01 || got > want+0.01 || from.H >= card.H {
		t.Errorf("it grows from %v on the card %v", from, card)
	}
}

// A picture in a narrow place is smaller, not squeezed.
func TestAPictureKeepsItsShapeWhereItIsNarrow(t *testing.T) {
	a, p := album{t, t.TempDir()}, &painter{shape: image.Pt(640, 400)}
	is := files.Shape{W: 640, H: 400}
	path := a.write("图.png", []byte("red"))
	k := looksAt(t, fake.New(func() time.Time { return noon }, 0), []chat.Entry{
		{Kind: chat.User, Delivery: chat.Sent, Attachments: []chat.Attachment{{Name: "图.png", Path: path, Shape: is}}}}, ui.TesterOptions{}, 300, 640, p.draw)
	if r := k.button(t, "快速查看 图.png"); r.W > 260*0.78+1 || r.W/r.H < 1.55 || r.W/r.H > 1.65 {
		t.Errorf("a 640×400 picture is %v", r)
	}
}
