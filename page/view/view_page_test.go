//go:build page

package view

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/liustack/mywhale/page"
)

// write makes a page in a folder of its own and gives its path.
func write(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "页 面.html")
	if err := os.WriteFile(path, []byte(`<!doctype html><meta charset="utf-8">`+"\n"+body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func look(t *testing.T, path string) page.Look {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	began := time.Now()
	l := viewer.Look(ctx, path)
	t.Logf("%s in %v, picture %d KB, thumb %d KB: %+v", filepath.Base(path), time.Since(began).Round(time.Millisecond), len(l.Picture)/1024, len(l.Thumb)/1024, l.Verdict)
	return l
}

func size(t *testing.T, picture []byte) (int, int) {
	t.Helper()
	c, kind, err := image.DecodeConfig(bytes.NewReader(picture))
	if err != nil || kind != "jpeg" {
		t.Fatalf("a picture of %d bytes, %s: %v", len(picture), kind, err)
	}
	return c.Width, c.Height
}

func TestGood(t *testing.T) {
	path, err := filepath.Abs("testdata/good.html")
	if err != nil {
		t.Fatal(err)
	}
	l := look(t, path)
	if !reflect.DeepEqual(l.Verdict, page.Verdict{State: page.Good, Beside: true}) {
		t.Fatalf("%+v", l.Verdict)
	}
	if w, h := size(t, l.Picture); w != page.Width || h != page.Height || len(l.Picture) > page.MaxPicture {
		t.Errorf("the picture is %dx%d, %d bytes", w, h, len(l.Picture))
	}
	if w, h := size(t, l.Thumb); w != page.ThumbWidth || h != page.ThumbWidth*page.Height/page.Width {
		t.Errorf("the small one is %dx%d", w, h)
	}
	// The canvas is drawn, not only the page around it.
	im, _, _ := image.Decode(bytes.NewReader(l.Picture))
	r, g, b, _ := im.At(400, 330).RGBA()
	if r>>8 > 90 || g>>8 < 170 || b>>8 > 130 {
		t.Errorf("the middle of the triangle is %d %d %d", r>>8, g>>8, b>>8)
	}
	if info, _ := os.Stat(path); l.Size != info.Size() || !l.Modified.Equal(info.ModTime()) {
		t.Errorf("it is of a file of %d bytes at %v", l.Size, l.Modified)
	}
}

// PAGE_LOOK=/a/page.html looks at a page of yours and keeps its pictures next to
// it.
func TestLookAtOne(t *testing.T) {
	path := os.Getenv("PAGE_LOOK")
	if path == "" {
		t.Skip("PAGE_LOOK is not set")
	}
	l := look(t, path)
	if err := errors.Join(os.WriteFile(path+".jpg", l.Picture, 0o644), os.WriteFile(path+".small.jpg", l.Thumb, 0o644)); err != nil {
		t.Fatal(err)
	}
}

func TestFaults(t *testing.T) {
	for name, c := range map[string]struct {
		body string
		want page.Verdict
	}{
		"an error": {"hello<script>\nnope()\n</script>", page.Verdict{State: page.Faulty, Errors: []page.Error{{File: "页 面.html", Line: 3, Text: "ReferenceError: Can't find variable: nope"}}}},
		"a rejection": {"hello<script>Promise.reject(new Error('no luck'))</script>",
			page.Verdict{State: page.Faulty, Errors: []page.Error{{File: "页 面.html", Line: 2, Text: "(in promise) Error: no luck"}}}},
		"missing files": {`hello<img src="cat.png"><script src="lib/a.js"></script><style>body{background:url(../out.png)}</style>`,
			page.Verdict{State: page.Faulty, Missing: []string{"../out.png", "cat.png", "lib/a.js"}}},
		"fetch of a file": {`hello<script>fetch('data.json').catch(()=>{})</script>`, page.Verdict{State: page.Faulty, Missing: []string{"data.json"}}},
		"another page":    {`hello<script>location='other.html'</script>`, page.Verdict{State: page.Faulty, Errors: []page.Error{{Text: "The page tried to go to other.html by itself"}}}},
		"blank":           {``, page.Verdict{State: page.Good, Blank: true}},
		"late content":    {`<script>setTimeout(()=>document.body.append('here it is at last, some words'),1100)</script>`, page.Verdict{State: page.Good}},
		"a place in it":   {`<a id=k href="#z">k</a><h1 id=z>hello</h1><script>k.click();location.hash='q'</script>`, page.Verdict{State: page.Good}},
		"dialogs":         {`<h1>hello</h1><script>alert(1);if(confirm('a')||prompt('b')!==null||open('about:blank'))throw 1;speechSynthesis.speak(new SpeechSynthesisUtterance('hello'))</script>`, page.Verdict{State: page.Good}},
		"what it brings":  {`<iframe srcdoc="<h1>hello</h1>"></iframe><img src="data:image/gif;base64,R0lGODlhAQABAAAAACw="><script>new Worker(URL.createObjectURL(new Blob(["postMessage(1)"]))).onmessage=()=>document.title='ok';fetch('data:,x').then(r=>r.text())</script>`, page.Verdict{State: page.Good}},
	} {
		t.Run(name, func(t *testing.T) {
			got := look(t, write(t, c.body)).Verdict
			if len(got.Missing) > 1 {
				got.Missing = sorted(got.Missing)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}

// A link out of the folder gives nothing of what is behind it.
func TestOutOfTheFolder(t *testing.T) {
	path := write(t, `<h1>hello</h1><script src="in.js"></script><script src="out.js"></script>`)
	secret := filepath.Join(t.TempDir(), "secret.js")
	for file, text := range map[string]string{secret: `document.body.append(1);throw new Error('read')`, filepath.Join(filepath.Dir(path), "in.js"): "1"} {
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(secret, filepath.Join(filepath.Dir(path), "out.js")); err != nil {
		t.Fatal(err)
	}
	if v := look(t, path).Verdict; !reflect.DeepEqual(v, page.Verdict{State: page.Faulty, Missing: []string{"out.js"}, Beside: true}) {
		t.Errorf("%+v", v)
	}
}

const loop = `<h1>hello</h1><script>for(;;);</script>`

// A page that never comes back is not seen, and its process does not go on.
func TestEndlessLoop(t *testing.T) {
	pids := watchProcesses(t)
	for name, body := range map[string]string{"while loading": loop, "later": `<h1>hello</h1><script>setTimeout(()=>{for(;;);},300)</script>`} {
		began := time.Now()
		l := look(t, write(t, body))
		if l.State != page.Unseen || l.Why != page.WhyStuck || time.Since(began) > 12*time.Second {
			t.Errorf("%s: %+v in %v", name, l.Verdict, time.Since(began))
		}
	}
	gone(t, pids(), 2, 700*time.Millisecond) // left to itself, WebKit takes a second to end one
	// What was found before it hung is told.
	if l := look(t, write(t, `<h1>hello</h1><script>nope()</script><script>for(;;);</script>`)); l.State != page.Faulty || len(l.Errors) != 1 {
		t.Errorf("an error and then a loop: %+v", l.Verdict)
	}
}

// Giving up does not wait for the page, and the next one still has to wait until
// the last is gone.
func TestGivingUp(t *testing.T) {
	quit, close := context.WithCancel(context.Background())
	v := *viewer
	v.quit = quit
	ctx, cancel := context.WithCancel(context.Background())
	for _, c := range []struct {
		end  func()
		want page.Why
	}{{cancel, page.WhyLate}, {close, page.WhyClosing}} {
		path := write(t, loop)
		time.AfterFunc(time.Second, c.end)
		began := time.Now()
		if l := v.Look(ctx, path); l.State != page.Unseen || l.Why != c.want || time.Since(began) > 1500*time.Millisecond {
			t.Errorf("%+v in %v, want %s", l.Verdict, time.Since(began), c.want)
		}
		ctx = context.Background()
	}
	if l := look(t, write(t, `<h1>hello</h1>`)); l.State != page.Good {
		t.Errorf("the page after: %+v", l.Verdict)
	}
}

// A page the system does not draw is not said to be blank, or good.
func TestNotDrawn(t *testing.T) {
	v := *viewer
	v.open = func(o mygo.WindowOptions) *mygo.Window {
		o.Unseen, o.Hidden = false, true
		return mygo.NewWindow(o)
	}
	if l := v.Look(context.Background(), write(t, `<h1>hello</h1>`)); l.State != page.Unseen || l.Why != page.WhyStill || l.Picture != nil {
		t.Errorf("%+v", l.Verdict)
	}
}

func TestChangedUnderTheLook(t *testing.T) {
	path := write(t, `<h1>hello</h1>`)
	time.AfterFunc(300*time.Millisecond, func() { os.WriteFile(path, []byte("another"), 0o644) })
	if l := look(t, path); l.State != page.Unseen || l.Why != page.WhyChanged {
		t.Errorf("%+v", l.Verdict)
	}
}

// Twenty pages, handed over at once and all asked for at once, take turns and are
// done within what present has.
func TestTwentyPages(t *testing.T) {
	v := *viewer
	var open, most, seen atomic.Int32
	v.open = func(o mygo.WindowOptions) *mygo.Window {
		w := mygo.NewWindow(o)
		most.Store(max(most.Load(), open.Add(1)))
		w.OnClosed(func() { open.Add(-1) })
		return w
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	began := time.Now()
	var all sync.WaitGroup
	for i := range 20 {
		path := write(t, fmt.Sprintf(`<h1>page %d</h1><script>const f=()=>{document.title=performance.now();requestAnimationFrame(f)};f()</script>`, i))
		all.Go(func() {
			switch l := v.Look(ctx, path); {
			case l.State == page.Good:
				seen.Add(1)
			case l.Why != page.WhyLate:
				t.Errorf("%+v", l.Verdict)
			}
		})
	}
	all.Wait()
	took := time.Since(began)
	t.Logf("%d of 20 seen in %v, %d at once", seen.Load(), took.Round(time.Millisecond), most.Load())
	if took > 31*time.Second || seen.Load() < 5 || most.Load() != 1 {
		t.Errorf("%d of 20 seen in %v, %d at once", seen.Load(), took, most.Load())
	}
}

func TestNoProcessIsLeft(t *testing.T) {
	pids := watchProcesses(t)
	path := write(t, `<h1>hello</h1>`)
	for range 50 {
		if l := viewer.Look(context.Background(), path); l.State != page.Good {
			t.Fatalf("%+v", l.Verdict)
		}
	}
	gone(t, pids(), 1, 10*time.Second)
}

// watchProcesses notes which processes run the pages from now on.
func watchProcesses(t *testing.T) func() map[int]bool {
	var mu sync.Mutex
	pids := map[int]bool{}
	viewer.open = func(o mygo.WindowOptions) *mygo.Window {
		w := mygo.NewWindow(o)
		w.Page().OnDidNavigate(func(string) {
			mu.Lock()
			defer mu.Unlock()
			pids[w.Page().ProcessID()] = true
		})
		return w
	}
	t.Cleanup(func() { viewer.open = mygo.NewWindow })
	return func() map[int]bool {
		mu.Lock()
		defer mu.Unlock()
		return pids
	}
}

// gone waits until none of the processes is there any more.
func gone(t *testing.T, pids map[int]bool, atLeast int, within time.Duration) {
	t.Helper()
	if len(pids) < atLeast || pids[0] {
		t.Fatalf("the pages ran in %v", pids)
	}
	var left []int
	for began := time.Now(); time.Since(began) < within; time.Sleep(200 * time.Millisecond) {
		left = nil
		for pid := range pids {
			out, _ := exec.Command("ps", "-o", "comm=", "-p", strconv.Itoa(pid)).Output()
			if strings.Contains(string(out), "WebContent") {
				left = append(left, pid)
			}
		}
		if left == nil {
			t.Logf("none of %d processes is left after %v", len(pids), time.Since(began).Round(time.Millisecond))
			return
		}
	}
	t.Errorf("%d of %d processes are left: %v", len(left), len(pids), left)
}
