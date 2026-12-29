//go:build page

package view

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/page"
)

// stage is a window like that of the application, which nobody sees, with a page
// over all of it. mygo itself places nothing in a window that is not seen, so the
// view is put in by hand, and told to draw though nobody sees it.
type stage struct {
	win  *mygo.Window
	view atomic.Pointer[mygo.WebView]
	live *Live
	said chan string
}

func (g *stage) hear() Hear {
	say := func(what string) { g.said <- what }
	return Hear{
		View: func(v *mygo.WebView) {
			g.view.Store(v)
			mygo.RunOnMain(func() {
				page := objc.ID(v.Page().NativeHandle())
				page.Send(objc.RegisterName("_setWindowOcclusionDetectionEnabled:"), false)
				page.Send(objc.RegisterName("setFrameSize:"), struct{ W, H float64 }{800, 600})
				objc.ID(g.win.NativeHandle()).Send(objc.RegisterName("contentView")).Send(objc.RegisterName("addSubview:"), page)
			})
			say("view")
		},
		Drawn:  func() { say("drawn") },
		Failed: func() { say("failed") },
		Stuck:  func(on bool) { say(fmt.Sprint("stuck ", on)) },
		Leads:  func(address string) { say("leads " + address) },
		Sounds: func(on bool) { say(fmt.Sprint("sounds ", on)) },
	}
}

func setStage(t *testing.T) *stage {
	t.Helper()
	g := &stage{said: make(chan string, 100)}
	g.win = mygo.NewWindow(mygo.WindowOptions{Unseen: true, Width: 900, Height: 700, Content: ui.View(func() {})})
	t.Cleanup(func() {
		if g.live != nil {
			g.live.Close()
		}
		g.win.Destroy()
	})
	return g
}

func (g *stage) run(path string) { g.live = viewer.Run(g.win, path, g.hear()) }

func (g *stage) waits(t *testing.T, want string, within time.Duration) {
	t.Helper()
	began := time.Now()
	for end := time.After(within); ; {
		select {
		case got := <-g.said:
			t.Logf("%s after %v", got, time.Since(began).Round(time.Millisecond))
			if got == want {
				return
			}
		case <-end:
			t.Fatalf("it was not told %q within %v", want, within)
		}
	}
}

// pid is the process of the page that is open.
func (g *stage) pid(t *testing.T) int {
	t.Helper()
	g.live.mu.Lock()
	v := g.live.s
	g.live.mu.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.pid < 2 {
		t.Fatal("the page has no process")
	}
	return v.pid
}

func runs(pid int) bool {
	out, _ := exec.Command("ps", "-o", "comm=", "-p", strconv.Itoa(pid)).Output()
	return strings.Contains(string(out), "WebContent")
}

// The page the user opens is drawn where the application puts it, and its process
// is gone as soon as it is closed, in an endless loop too.
func TestOpenAndClose(t *testing.T) {
	for name, body := range map[string]string{
		"a page": `<h1>hello</h1>`,
		"a loop": `<h1>hello</h1><script>setTimeout(()=>{for(;;);},1500)</script>`,
	} {
		t.Run(name, func(t *testing.T) {
			g := setStage(t)
			g.run(write(t, body))
			g.waits(t, "drawn", openTime)
			if name == "a loop" {
				g.waits(t, "stuck true", 6*time.Second)
			}
			pid := g.pid(t)
			if !runs(pid) {
				t.Fatalf("process %d does not run a page", pid)
			}
			g.live.Close()
			for end := time.Now().Add(700 * time.Millisecond); runs(pid); time.Sleep(20 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatalf("process %d is left", pid)
				}
			}
		})
	}
}

// What is not drawn is said to have failed, never to be drawn.
func TestNeverDrawn(t *testing.T) {
	t.Run("a loop", func(t *testing.T) {
		g := setStage(t)
		g.run(write(t, loop))
		g.waits(t, "view", time.Second)
		if got := <-g.said; got != "failed" {
			t.Errorf("it was told %q", got)
		}
	})
	t.Run("not in the window", func(t *testing.T) {
		g := setStage(t)
		h := g.hear()
		h.View = func(*mygo.WebView) {}
		g.live = viewer.Run(g.win, write(t, `<h1>hello</h1>`), h)
		if got := <-g.said; got != "failed" {
			t.Errorf("it was told %q", got)
		}
	})
	t.Run("it crashes", func(t *testing.T) {
		g := setStage(t)
		g.run(write(t, `<h1>hello</h1>`))
		g.waits(t, "drawn", openTime)
		p, _ := os.FindProcess(g.pid(t))
		p.Kill()
		g.waits(t, "failed", time.Second)
	})
}

// A picture of the page the user has open is of it as it is laid out where it
// shows, every pixel of it: the app lays it over the page as it comes in again.
func TestPictureOfAnOpenPage(t *testing.T) {
	g := setStage(t)
	g.run(write(t, `<body style="margin:0;background:#f00"><div style="width:50vw;height:100vh;background:#00f"></div>`))
	if _, err := g.live.Picture(); err == nil {
		t.Error("a picture of a page that is not there yet")
	}
	g.waits(t, "drawn", openTime)
	data, err := g.live.Picture()
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	t.Logf("the picture is %v", b.Size())
	if b.Dx()*600 != b.Dy()*800 || b.Dx() < 800 {
		t.Fatalf("the picture is %v of a page laid out 800×600", b.Size())
	}
	left, right := img.At(b.Dx()/4, b.Dy()/2), img.At(b.Dx()*3/4, b.Dy()/2)
	if r, _, bl, _ := left.RGBA(); bl>>8 < 200 || r>>8 > 60 {
		t.Errorf("its left half is %v, not the page's blue", left)
	}
	if r, _, bl, _ := right.RGBA(); r>>8 < 200 || bl>>8 > 60 {
		t.Errorf("its right half is %v, not the page's red", right)
	}
	g.live.Close()
	if _, err := g.live.Picture(); err == nil {
		t.Error("a picture of a page that was closed")
	}
}

// The user does not wait for a look, which begins again behind him. There is one
// page at any time.
func TestOnePageAtATime(t *testing.T) {
	pages := func() int {
		viewer.shown.mu.Lock()
		defer viewer.shown.mu.Unlock()
		return len(viewer.shown.all)
	}
	most := 0
	ctx, end := context.WithCancel(context.Background())
	var watch sync.WaitGroup
	watch.Go(func() {
		for ctx.Err() == nil {
			most = max(most, pages())
			time.Sleep(200 * time.Microsecond)
		}
	})

	var looks sync.WaitGroup
	for range 3 {
		path := write(t, `<h1>hello</h1><script>setTimeout(()=>{for(;;);},300)</script>`)
		looks.Go(func() {
			if l := viewer.Look(context.Background(), path); l.Why != page.WhyStuck {
				t.Errorf("a look behind the user: %+v", l.Verdict)
			}
		})
	}
	time.Sleep(1500 * time.Millisecond) // one hangs now, for three seconds more
	g := setStage(t)
	began := time.Now()
	g.live = viewer.Run(g.win, write(t, `<h1>hello</h1>`), g.hear())
	g.waits(t, "drawn", 2*time.Second)
	t.Logf("drawn after %v", time.Since(began))
	time.Sleep(time.Second)
	if n := pages(); n != 1 {
		t.Errorf("%d pages are open", n)
	}
	g.live.Close()
	looks.Wait()
	end()
	watch.Wait()
	if most != 1 {
		t.Errorf("%d pages at once", most)
	}
}

// The page that the user opens is kept in as well as one that is looked at.
func TestNothingGetsOutOfAnOpenPage(t *testing.T) {
	g := aim(t)
	st := setStage(t)
	for _, c := range tries {
		st.run(write(t, "<h1>hello</h1>"+g.fill.Replace(c.body)))
		st.waits(t, "drawn", openTime)
		time.Sleep(300 * time.Millisecond)
		if strings.HasPrefix(c.name, "Web") {
			time.Sleep(time.Second)
		}
		if got := g.hits(); got != "" {
			t.Errorf("%s got out: %s", c.name, got)
		}
		st.live.Close()
	}
}

// Where a press of the user would have led is told and gone to by nobody. What a
// script does by itself is not told.
func TestWhereALinkLeads(t *testing.T) {
	g := setStage(t)
	path := write(t, `<a id=a href="https://example.com/x">a</a><a id=b target=_blank href="https://example.com/y">b</a><a id=c href="next.html">c</a><a id=d href="run.command">d</a><script>setTimeout(()=>{location='https://example.com/z'},100)</script>`)
	next := filepath.Join(filepath.Dir(path), "next.html")
	for _, name := range []string{next, filepath.Join(filepath.Dir(path), "run.command")} {
		if err := os.WriteFile(name, []byte("hello"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	g.run(path)
	g.waits(t, "drawn", openTime)
	time.Sleep(200 * time.Millisecond)
	in := g.view.Load().Page()
	// What nothing may open is not told, so that the next one is.
	in.Eval("d.click()")
	for id, want := range map[string]string{"a": "leads https://example.com/x", "b": "leads https://example.com/y", "c": "leads " + next} {
		// WebKit takes what the application runs in a page for a deed of the user.
		if _, err := in.Eval(id + ".click()"); err != nil {
			t.Fatal(err)
		}
		if got := <-g.said; got != want {
			t.Errorf("it was told %q, want %q", got, want)
		}
	}
	if at := in.URL(); !strings.HasPrefix(at, scheme) {
		t.Errorf("the page is at %s", at)
	}
}

// Escape and Cmd+W are not for the page, all other keys are.
func TestKeysThatLeave(t *testing.T) {
	g := setStage(t)
	g.run(write(t, `<script>var got='';for(const w of [window,document])w.addEventListener('keydown',e=>{got+=e.key+' ';e.preventDefault()},true)</script>hello`))
	g.waits(t, "drawn", openTime)
	got, err := g.view.Load().Page().Eval(`
		const press = (o) => document.body.dispatchEvent(new KeyboardEvent("keydown", {bubbles: true, cancelable: true, ...o}));
		const left = press({key: "Escape"}) && press({key: "w", code: "KeyW", metaKey: true});
		press({key: "w"}); press({key: "ArrowUp"});
		return left + " " + got`)
	if err != nil || got != "true w w ArrowUp ArrowUp " {
		t.Errorf("%v, %v", got, err)
	}
}

// rings is a page that wants to sound on its own, from the start and ever again,
// and has a bell to press. Nobody hears it: it is a hundred thousandth as loud as
// it could be, which WebKit takes for a sound all the same.
const rings = `<h1>hello</h1><button id=bell>bell</button><script>
const ring = (c, long) => { const o = c.createOscillator(), g = c.createGain(); g.gain.value = 1e-5; o.connect(g).connect(c.destination); o.start(); o.stop(c.currentTime + long); };
const own = new AudioContext(); ring(own, 60);
const b = new Uint8Array(44 + 16000).fill(128), v = new DataView(b.buffer);
[["RIFF", 0], ["WAVEfmt ", 8], ["data", 36]].forEach(([s, at]) => [...s].forEach((c, i) => b[at + i] = c.charCodeAt(0)));
v.setUint32(4, 16036, true); v.setUint32(16, 16, true); v.setUint16(20, 1, true); v.setUint16(22, 1, true); v.setUint32(24, 8000, true); v.setUint32(28, 8000, true); v.setUint16(32, 1, true); v.setUint16(34, 8, true); v.setUint32(40, 16000, true);
const tune = new Audio(URL.createObjectURL(new Blob([b], {type: "audio/wav"})));
window.played = 0; window.refused = "";
setInterval(() => { own.resume(); tune.play().then(() => played++, (e) => refused = e.name); }, 100);
bell.onclick = () => ring(new AudioContext(), .5);
</script>`

// A page is as quiet as in a browser until the user does something in it, and
// what he does then he hears, the first time too.
func TestAPageSoundsForTheUserAlone(t *testing.T) {
	g := setStage(t)
	g.run(write(t, rings))
	g.waits(t, "drawn", openTime)
	time.Sleep(2500 * time.Millisecond) // it is asked meanwhile whether it is there, which is no deed of his
	in := g.view.Load().Page()
	if in.IsAudible() || len(g.said) != 0 {
		t.Errorf("it sounds on its own, and says %d things", len(g.said))
	}
	if in.IsAudioMuted() {
		t.Error("it is muted before the user had a say")
	}
	if got, err := in.Eval(`return (own.state === "running") + " " + played + " " + refused`); err != nil || got != "false 0 NotAllowedError" {
		t.Errorf("its own sound: %v, %v", got, err)
	}
	// WebKit takes what the application runs in a page for a deed of the user.
	if _, err := in.Eval("bell.click()"); err != nil {
		t.Fatal(err)
	}
	g.waits(t, "sounds true", 2*time.Second)
	if in.IsAudioMuted() {
		t.Error("nobody hears what the user did")
	}
}

// A page that is muted stays so, also when that is said before it is there.
func TestAPageIsMuted(t *testing.T) {
	g := setStage(t)
	g.run(write(t, rings))
	g.live.Mute(true)
	g.waits(t, "drawn", openTime)
	in := g.view.Load().Page()
	if !in.IsAudioMuted() {
		t.Error("it forgot that it is muted")
	}
	mygo.RunOnMain(func() { g.live.Mute(false) })
	if in.IsAudioMuted() {
		t.Error("it does not sound again")
	}
}
