package app_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/pages"
	"github.com/liustack/mywhale/theme"
)

// runs is a page that is made to say things.
type runs struct {
	path    string
	hear    pages.Hear
	muted   bool
	closed  int
	picture []byte // what it shows now, nil for a page that cannot be pictured
}

func (r *runs) Mute(on bool) { r.muted = on }
func (r *runs) Close()       { r.closed++ }

func (r *runs) Picture() ([]byte, error) {
	if r.picture == nil {
		return nil, errors.New("no picture")
	}
	return r.picture, nil
}

// seer stands for what the app saw of pages.
type seer struct {
	pages.Looks
	page  func(path string) files.Page
	again []string
	rest  int // how often the pages that had to wait got their turn
}

func (s *seer) Look(whale int64, path string) files.Page {
	if s.page != nil {
		return s.page(path)
	}
	return s.Looks.Look(whale, path)
}

func (s *seer) Again(_ int64, path string) { s.again = append(s.again, path) }
func (s *seer) Missed()                    { s.rest++ }

const lantern = "浅草的灯笼.html"

type viewing struct {
	*desk
	seer *seer
	ran  []*runs
	went []string // to the browser
}

// atLantern is the conversation in which a whale handed over a page.
func atLantern(t *testing.T, o setup, page func(path string) files.Page) *viewing {
	t.Helper()
	o.saved.Whale = fake.Tokyo
	if o.world == nil {
		o.world, _ = owned(t)
	}
	v := &viewing{seer: &seer{Looks: o.world.Services().Pages, page: page}}
	v.desk = openWith(t, o, func(w *app.Window) {
		w.Pages.Looks = v.seer
		w.Pages.Opens()
		w.Pages.Run = func(path string, hear pages.Hear) pages.Running {
			r := &runs{path: path, hear: hear}
			v.ran = append(v.ran, r)
			return r
		}
		go1 := func(to string) error { v.went = append(v.went, to); return nil }
		w.Pages.Web, w.Peek.Browse = go1, go1
	})
	return v
}

func (v *viewing) last() *runs { return v.ran[len(v.ran)-1] }

// here says whether the page is over the conversation: then there is a button that
// closes it.
func (v *viewing) here() bool {
	_, ok := v.AccessNamed("返回")
	return ok
}

func (v *viewing) press1(t *testing.T) {
	t.Helper()
	if err := v.Click("快速查看 " + lantern); err != nil {
		t.Fatal(err)
	}
	v.Frame()
}

// shot is what the page shows once it is drawn, as large as there is room.
func shot(t *testing.T, w, h int) image.Image {
	t.Helper()
	data, err := os.ReadFile("fake/testdata/lantern.jpg")
	if err != nil {
		t.Fatal(err)
	}
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	b := im.Bounds()
	cw := min(b.Dx(), b.Dy()*w/h)
	out := image.NewRGBA(image.Rect(0, 0, cw, min(b.Dy(), cw*h/w)))
	draw.Draw(out, out.Rect, im, image.Pt((b.Dx()-cw)/2, 0), draw.Src)
	return out
}

func (v *viewing) draws(t *testing.T) *ui.TestWebView {
	t.Helper()
	v.waitFor(t, "网页跑起来", func() bool { return len(v.ran) > 0 && v.last().closed == 0 })
	web := &ui.TestWebView{Page: shot(t, 640, 770)}
	v.last().hear.View(web)
	v.Frame()
	v.last().hear.Drawn()
	v.Advance(settle)
	return web
}

func TestPageOpensAndGoesBack(t *testing.T) {
	v := atLantern(t, setup{}, nil)
	v.shoot(t, "page-card")
	card := "快速查看 " + lantern
	was, _ := v.AccessNamed(card)
	v.press1(t)
	if len(v.ran) != 0 || !v.here() {
		t.Fatalf("%d pages run on the way out of the card, a page is open: %v", len(v.ran), v.here())
	}
	for _, a := range v.AccessAll() { // the one in the right column stays
		if a.Name == card && a.Bounds.X < 700 {
			t.Error("the conversation is still there for VoiceOver")
		}
	}
	v.Advance(100 * time.Millisecond)
	v.shoot(t, "page-growing")
	v.Advance(settle)
	v.shoot(t, "page-coming")
	if len(v.ran) != 1 || filepath.Base(v.last().path) != lantern {
		t.Fatalf("%d pages run once it came in", len(v.ran))
	}
	web := v.draws(t)
	v.shoot(t, "page-drawn")
	if v.WebViewAt(ui.Point{X: 620, Y: 500}) != ui.NativeWebView(web) {
		t.Error("the page does not get what is pressed on it")
	}
	v.Key(0, ui.KeyEscape)
	v.Advance(60 * time.Millisecond)
	if v.last().closed != 0 {
		t.Error("the page went before its picture lay over it")
	}
	v.shoot(t, "page-shrinking")
	v.Advance(140 * time.Millisecond)
	if v.last().closed != 1 {
		t.Errorf("the page was closed %d times 200 ms after Escape", v.last().closed)
	}
	v.Advance(settle)
	if now, _ := v.AccessNamed(card); v.here() || now.Bounds != was.Bounds {
		t.Errorf("a page is open: %v. The card is at %v and was at %v", v.here(), now.Bounds, was.Bounds)
	}
	if v.last().closed != 1 || len(v.ran) != 1 || len(v.seer.again) != 0 {
		t.Errorf("closed %d times, %d pages ran, looked again at %q", v.last().closed, len(v.ran), v.seer.again)
	}
	v.press(0, ui.KeySpace) // the card has the keyboard again
	if len(v.ran) != 2 || !v.here() {
		t.Error("Space does not open the page again")
	}
	v.tidy(t)
}

// The page's head is all of the toolbar's row, as a pane pushed in System
// Settings has it: back and the name, and a button for each thing to do with
// it. The capsule and the inspector's toggle make way, and come back as it
// goes. The page itself starts right under that row.
func TestPageOwnsTheToolbar(t *testing.T) {
	v := atLantern(t, setup{}, nil)
	capsule := func() bool {
		for _, a := range v.AccessAll() {
			if a.Role == ui.RoleHeading && a.Bounds.Y < theme.BarHeight && a.UnclippedBounds.H == theme.Capsule {
				return true
			}
		}
		return false
	}
	toggle := func() bool { _, ok := v.AccessNamed("隐藏右栏"); return ok }
	if !capsule() || !toggle() {
		t.Fatalf("before the page, capsule %v, toggle %v", capsule(), toggle())
	}
	v.press1(t)
	web := v.draws(t)
	back, _ := v.AccessNamed("返回")
	if back.Bounds.Y >= theme.BarHeight || back.Bounds.Y+back.Bounds.H > theme.BarHeight {
		t.Errorf("back is at %v, not on the toolbar's row", back.Bounds)
	}
	for _, name := range []string{"重新载入", "用浏览器打开", "看源码", "铺满窗口"} {
		if a, ok := v.AccessNamed(name); !ok || a.Role != ui.RoleButton || a.Bounds.Y >= theme.BarHeight {
			t.Errorf("%s is %+v, want a button on the toolbar's row", name, a)
		}
	}
	if capsule() || toggle() {
		t.Errorf("on the page, capsule %v, toggle %v", capsule(), toggle())
	}
	if v.WebViewAt(ui.Point{X: 620, Y: theme.BarHeight + 2}) != ui.NativeWebView(web) {
		t.Error("the page does not start right under the toolbar")
	}
	v.Key(0, ui.KeyEscape)
	v.Advance(settle)
	if !capsule() || !toggle() {
		t.Errorf("after the page, capsule %v, toggle %v", capsule(), toggle())
	}
}

// Escape on the way in turns the page round where it is.
func TestPageTurnsRoundOnItsWay(t *testing.T) {
	v := atLantern(t, setup{}, nil)
	v.press1(t)
	v.Advance(80 * time.Millisecond)
	half := v.Image()
	v.Key(0, ui.KeyEscape)
	v.Frame()
	if d := differ(half, v.Image()); d > 0.25 {
		t.Errorf("%.0f%% of the window jumped", d*100)
	}
	v.Advance(settle)
	if v.here() || len(v.ran) != 0 {
		t.Errorf("a page is open: %v, %d ran", v.here(), len(v.ran))
	}
	// Pressing the card while the page is on its way back to it opens it again.
	v.press1(t)
	v.draws(t)
	v.Key(0, ui.KeyEscape)
	v.Advance(200 * time.Millisecond)
	v.press1(t)
	v.Advance(settle)
	if !v.here() || len(v.ran) != 2 || v.last().closed != 0 {
		t.Errorf("a page is open: %v, %d ran", v.here(), len(v.ran))
	}
}

// differ is the part of the pixels that are clearly another color.
func differ(a, b *image.RGBA) float64 {
	n := 0
	for i := 0; i < len(a.Pix); i += 4 {
		for c := range 3 {
			if d := int(a.Pix[i+c]) - int(b.Pix[i+c]); d > 40 || d < -40 {
				n++
				break
			}
		}
	}
	return float64(n) / float64(len(a.Pix)/4)
}

// One that nobody saw before is looked at again once the user saw it, and only
// then: not when it was never drawn, and not when it is known.
func TestPageSeenAtLast(t *testing.T) {
	unseen := func(path string) files.Page {
		info, _ := os.Stat(path)
		return files.Page{Size: info.Size(), Modified: info.ModTime()}
	}
	for name, c := range map[string]struct {
		page  func(string) files.Page
		drawn bool
		want  int
	}{"nobody saw it": {unseen, true, 1}, "nor did the user": {unseen, false, 0}, "nobody looked": {func(string) files.Page { return files.Page{} }, true, 1}, "it is known": {nil, true, 0}} {
		t.Run(name, func(t *testing.T) {
			v := atLantern(t, setup{}, c.page)
			v.press1(t)
			if c.drawn {
				v.draws(t)
			} else {
				v.Advance(settle)
				v.last().hear.View(&ui.TestWebView{})
				v.last().hear.Failed()
				v.Advance(settle)
			}
			if len(v.seer.again) != 0 || v.seer.rest != 0 {
				t.Error("a page is looked at while this one is open")
			}
			v.Key(0, ui.KeyEscape)
			v.Advance(settle)
			if len(v.seer.again) != c.want || v.seer.rest != 1 {
				t.Errorf("looked again %d times, want %d. The rest got %d turns", len(v.seer.again), c.want, v.seer.rest)
			}
		})
	}
}

func TestPageInTrouble(t *testing.T) {
	v := atLantern(t, setup{}, nil)
	v.press1(t)
	v.draws(t)
	first := v.last()
	first.hear.Stuck(true)
	v.Advance(settle)
	v.shoot(t, "page-stuck")
	if !v.HasText("没有反应") {
		t.Error("nothing says that it hangs")
	}
	first.hear.Stuck(false)
	v.Advance(settle)
	if v.HasText("没有反应") {
		t.Error("it still says that it hangs")
	}
	first.hear.Failed()
	v.Advance(settle)
	v.shoot(t, "page-failed")
	if !v.HasText("没能打开") || first.closed != 1 {
		t.Errorf("nothing says that it broke, closed %d times", first.closed)
	}
	if err := v.Click("重新载入"); err != nil {
		t.Fatal(err)
	}
	v.Advance(settle)
	if len(v.ran) != 2 || v.HasText("没能打开") {
		t.Errorf("%d ran", len(v.ran))
	}
	first.hear.Failed() // it is of no concern any more
	v.Advance(settle)
	if v.HasText("没能打开") {
		t.Error("the page before speaks for this one")
	}
}

func TestPageWantsToLeave(t *testing.T) {
	v := atLantern(t, setup{}, nil)
	v.press1(t)
	v.draws(t)
	v.last().hear.Leads("https://example.com/a/b?c")
	v.Advance(settle)
	v.shoot(t, "page-leads")
	if !v.HasText("这个页面想打开 example.com") || len(v.went) != 0 {
		t.Errorf("nothing says so, went to %q", v.went)
	}
	if err := v.Click("用浏览器打开"); err != nil {
		t.Fatal(err)
	}
	v.Advance(settle)
	if !slices.Equal(v.went, []string{"https://example.com/a/b?c"}) || v.HasText("这个页面想打开") {
		t.Errorf("went to %q", v.went)
	}
	v.last().hear.Leads("/a/next.html")
	v.Advance(settle)
	if !v.HasText("这个页面想打开 next.html") {
		t.Error("another page is not named")
	}
	v.Advance(8 * time.Second)
	if v.HasText("next.html") {
		t.Error("it stays")
	}
}

// A page is heard from the start. The speaker comes with its first sound and stays,
// a bell being over before one gets to it, and what it is turned to holds as the
// page is read anew and as one comes back to it on its way out.
func TestPageWithASound(t *testing.T) {
	v := atLantern(t, setup{}, nil)
	v.press1(t)
	v.draws(t)
	if _, ok := v.AccessNamed("静音"); ok {
		t.Error("there is a speaker without a sound")
	}
	if v.last().muted {
		t.Error("the user does not hear what he does")
	}
	v.last().hear.Sounds(true)
	v.last().hear.Sounds(false)
	v.Advance(settle)
	v.shoot(t, "page-sound")
	if err := v.Click("静音"); err != nil || !v.last().muted {
		t.Fatalf("it is muted: %v, %v", v.last().muted, err)
	}
	if err := v.Click("重新载入"); err != nil {
		t.Fatal(err)
	}
	v.draws(t)
	if len(v.ran) != 2 || !v.last().muted {
		t.Errorf("of %d pages, the last, read anew, is muted: %v", len(v.ran), v.last().muted)
	}
	if err := v.Click("取消静音"); err != nil || v.last().muted {
		t.Errorf("it is muted: %v, %v", v.last().muted, err)
	}
	v.Frame()
	if err := v.Click("返回"); err != nil || !v.last().muted {
		t.Errorf("it sounds on its way out: %v", err)
	}
	v.Frame()
	v.win.Pages.Open(files.Opening{File: files.File{Path: v.last().path}})
	v.Frame()
	if len(v.ran) != 2 || v.last().muted {
		t.Errorf("back again, of %d pages the last is muted: %v", len(v.ran), v.last().muted)
	}
}

// What lies hidden under the page is not decided on by a key, and whatever else
// brings up the conversation closes the page.
func TestPageOverTheConversation(t *testing.T) {
	v := atLantern(t, setup{}, nil)
	leaves := func(what string, do func()) {
		t.Helper()
		if !v.here() {
			v.press1(t)
			v.Advance(settle)
		}
		do()
		v.Advance(settle)
		if v.here() || v.last().closed != 1 {
			t.Errorf("%s leaves the page open", what)
		}
	}
	leaves("Cmd+F", func() { v.Key(ui.Cmd, ui.KeyF) })
	v.Key(0, ui.KeyEscape)
	leaves("another whale", func() { v.Key(ui.Cmd, ui.Key1) })
	v.win.Go(fake.Tokyo)
	v.Advance(settle)
	leaves("Cmd+W", func() {
		if !v.win.Shut(true) {
			t.Error("the window goes with the page")
		}
	})
	if v.win.Shut(true) {
		t.Error("the window stays when there is no page")
	}
	v.press1(t)
	v.Advance(settle)
	if v.win.Shut(false) || v.last().closed != 1 {
		t.Error("the page outlives its window")
	}
	v.Advance(settle)
	leaves("the button", func() {
		if err := v.Click("返回"); err != nil {
			t.Error(err)
		}
	})
	leaves("quitting", v.win.Settle)
}

// It is not among what the system previews, and can go to the browser.
func TestPageIsNotPreviewed(t *testing.T) {
	v := atLantern(t, setup{}, nil)
	seen := v.watchPeeks()
	if err := v.Click("快速查看 五天行程.md"); err != nil {
		t.Fatal(err)
	}
	if len(*seen) != 1 || slices.ContainsFunc((*seen)[0].paths, func(p string) bool { return strings.HasSuffix(p, ".html") }) || len(v.ran) != 0 {
		t.Errorf("the system previews %+v", *seen)
	}
}

func TestPageUnderReduceMotion(t *testing.T) {
	v := atLantern(t, setup{still: true}, nil)
	v.press1(t)
	v.Advance(80 * time.Millisecond)
	v.shoot(t, "page-fading")
	v.Advance(settle)
	v.draws(t)
	v.Key(0, ui.KeyEscape)
	v.Advance(settle)
	if v.here() || v.last().closed != 1 {
		t.Error("it does not close")
	}
}

func TestPageInTheDark(t *testing.T) {
	v := atLantern(t, setup{dark: true}, nil)
	v.shoot(t, "page-card-dark")
	v.press1(t)
	v.draws(t)
	v.last().hear.Leads("https://example.com")
	v.Advance(settle)
	v.shoot(t, "page-drawn-dark")
}

// Without a picture it is an icon and a name, and there is nothing to grow from.
func TestPageWithoutAPicture(t *testing.T) {
	v := atLantern(t, setup{}, func(string) files.Page { return files.Page{} })
	v.shoot(t, "page-card-bare")
	v.press1(t)
	v.Advance(settle)
	v.last().hear.Failed()
	v.Advance(settle)
	v.shoot(t, "page-failed-bare")
}

// The picture on a card is of the page as it is now or it is not there: after a
// change it goes, and comes back when somebody looked again, which may be without
// another change. The system is never asked to draw a page, that would run it.
func TestCardOfAChangedPage(t *testing.T) {
	plain := func(c color.RGBA) []byte {
		im := image.NewRGBA(image.Rect(0, 0, 640, 400))
		draw.Draw(im, im.Rect, image.NewUniform(c), image.Point{}, draw.Src)
		var b bytes.Buffer
		if err := jpeg.Encode(&b, im, nil); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	blue, green := color.RGBA{20, 40, 200, 255}, color.RGBA{20, 160, 60, 255}
	seen := files.Page{Seen: true, Picture: plain(blue)}
	v := atLantern(t, setup{}, func(path string) files.Page {
		if seen.Modified.IsZero() {
			info, _ := os.Stat(path)
			seen.Size, seen.Modified = info.Size(), info.ModTime()
		}
		return seen
	})
	v.win.Peek.Draw = func(_ context.Context, path string, _, _, _ float32) (*image.RGBA, error) {
		t.Errorf("the system was asked for a picture of %s", path)
		return nil, os.ErrInvalid
	}
	shows := func(c color.RGBA) bool {
		v.Advance(settle)
		im, n := v.Image(), 0
		for i := 0; i < len(im.Pix); i += 4 {
			if d := im.Pix[i : i+3]; sameInk(d[0], c.R) && sameInk(d[1], c.G) && sameInk(d[2], c.B) {
				n++
			}
		}
		return n > 640*400/2
	}
	if !shows(blue) {
		t.Fatal("the card has no picture")
	}
	again := func() { // as when the app comes to the front
		v.SetWindowActive(false)
		v.SetWindowActive(true)
	}
	path := demoPage(t, v)
	if err := os.WriteFile(path, []byte("<h1>another</h1>"), 0o600); err != nil {
		t.Fatal(err)
	}
	again()
	if shows(blue) || !v.HasText("后来又改过") {
		t.Error("the card shows the page as it was")
	}
	info, _ := os.Stat(path)
	seen = files.Page{Seen: true, Picture: plain(green), Size: info.Size(), Modified: info.ModTime()}
	again()
	if !shows(green) {
		t.Error("the card does not show the page as it is")
	}
	seen.Picture = plain(blue)
	again()
	if !shows(blue) {
		t.Error("another look at the same file does not show")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	again()
	if shows(blue) || !v.HasText("不在了") {
		t.Error("the card does not say that the page is gone")
	}
}

func sameInk(a, b uint8) bool { return max(a, b)-min(a, b) < 12 }

func demoPage(t *testing.T, v *viewing) string {
	t.Helper()
	for _, f := range v.world.Services().Artifacts.Files(fake.Tokyo) {
		if f.Name == lantern {
			return f.Path
		}
	}
	t.Fatal("the demo has no page")
	return ""
}

func TestPageMenu(t *testing.T) {
	v := atLantern(t, setup{}, nil)
	for name, want := range map[string]bool{lantern: true, "五天行程.md": false} {
		if err := v.RightClick("快速查看 " + name); err != nil {
			t.Fatal(err)
		}
		if got := v.ChooseMenuItem("用浏览器打开") == nil; got != want {
			t.Errorf("%s offers the browser: %v", name, got)
		}
		v.Advance(settle)
	}
	if len(v.went) != 1 || filepath.Base(v.went[0]) != lantern {
		t.Errorf("went to %q", v.went)
	}
}
