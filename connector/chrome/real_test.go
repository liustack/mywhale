//go:build browser

package chrome_test

import (
	"bytes"
	"context"
	"fmt"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/connector/chrome"
)

const shopPage = `<!doctype html><title>Shop</title><h1>Hi</h1>
<a href="/two">Two</a> <a href="#">Hash</a>
<form action="/two"><input name="user" placeholder="User" value="me">
<input type="password" name="p" value="hunter22">
<input type="checkbox" id="c"><label for="c">Agree</label>
<button type="button" onclick="document.title='bought'"><span>Buy <b>now</b></span></button>
<input type="submit" value="Send"></form>
<div onclick="1">Plain</div><div role="button" tabindex="0">Fake</div>
<select aria-label="Size"><option>a<option>b</select>
<iframe src="/frame"></iframe>
<script>
// A page that lies to whoever asks it.
Element.prototype.getAttribute = () => 'text';
Object.defineProperty(HTMLInputElement.prototype, 'type', {get: () => 'text'});
</script>`

func startShop(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/frame":
			fmt.Fprint(w, `<input name="cardnumber" autocomplete="cc-number" value="4242424242424242"><button>Pay</button>`)
		case "/signin":
			http.SetCookie(w, &http.Cookie{Name: "who", Value: "blue", MaxAge: 3600, Path: "/"})
			fmt.Fprint(w, `<title>Hello</title><h1>you are blue</h1>`)
		case "/who":
			who := "nobody"
			if c, err := r.Cookie("who"); err == nil {
				who = c.Value
			}
			fmt.Fprintf(w, `<title>Who</title><h1>you are %s</h1>`, who)
		case "/links":
			fmt.Fprint(w, `<title>Links</title><a href="/two" target="_blank" rel="opener">Plain</a> <a href="/two" target="_blank" rel="noopener noreferrer">Closed off</a>`)
		case "/file":
			w.Header().Set("Content-Disposition", `attachment; filename="mywhale-test-of-a-download.txt"`)
			fmt.Fprint(w, "hello")
		case "/two":
			fmt.Fprint(w, `<title>Two</title><h1>Two</h1>`)
		case "/long":
			fmt.Fprint(w, `<title>Long</title><body style="margin:0"><div style="height:9000px"></div><button style="background:red;border:0;width:100vw;height:900px">Pay</button>`)
		case "/red":
			fmt.Fprint(w, `<title>Red</title><body style="margin:0;background:#f00"><div style="height:9000px"></div><script>
				window.moves = 0;
				for (const e of ['resize', 'scroll', 'focus', 'blur']) addEventListener(e, () => window.moves++);
				document.addEventListener('visibilitychange', () => window.moves++);
			</script>`)
		case "/fields/password":
			fmt.Fprint(w, `<input type="password" value="hunter22">`)
		case "/fields/hidden":
			fmt.Fprint(w, `<input type="password" hidden><div style="display:none"><input type="password"></div><div style="visibility:hidden"><input type="password"></div>`)
		case "/fields/shadow":
			fmt.Fprint(w, `<div id="a"></div><div id="b"></div><script>
				a.attachShadow({mode: 'open'}).innerHTML = '<input type="password">';
				b.attachShadow({mode: 'closed'}).innerHTML = '<input type="password">';
			</script>`)
		case "/fields/lies":
			fmt.Fprint(w, `<input type="password"><script>
				Element.prototype.getAttribute = () => 'text';
				Document.prototype.querySelectorAll = () => [];
				Object.defineProperty(HTMLInputElement.prototype, 'type', {get: () => 'text'});
			</script>`)
		case "/around":
			fmt.Fprintf(w, `<iframe src="%s/fields/password"></iframe>`, r.URL.RawQuery)
		case "/twice":
			out, in, _ := strings.Cut(r.URL.RawQuery, "|")
			fmt.Fprintf(w, `<iframe src="%s/around?%s"></iframe>`, out, in)
		case "/ask":
			fmt.Fprint(w, `<title>Ask</title><button onclick="confirm('Really delete?')">Delete</button>`)
		default:
			fmt.Fprint(w, shopPage)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// What the whale is asked about hangs on what is read here.
func TestRealPagesAreRead(t *testing.T) {
	url := startShop(t)
	b := chrome.New(chrome.Config{Dir: t.TempDir(), Hidden: true})
	t.Cleanup(b.Close)
	line, err := b.Connect(ctx, blue, t.TempDir())
	must(t, err)
	s, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil).Connect(ctx, line.Transport, nil)
	must(t, err)
	t.Cleanup(func() { s.Close(); line.End() })
	call(t, s, "browser_navigate", map[string]any{"url": url})
	text, _ := call(t, s, "browser_snapshot", nil)
	t.Log(text)
	ref := func(row string) string {
		t.Helper()
		m := regexp.MustCompile(row + `.*?\[ref=(\w+)\]`).FindStringSubmatch(text)
		if m == nil {
			t.Fatalf("no %s in the snapshot", row)
		}
		return m[1]
	}
	at := time.Now()
	r, err := b.Read(ctx, s, blue, []string{ref(`link "Two"`), ref(`link "Hash"`), ref(`textbox "User"`), ref(`textbox`), ref(`button "Buy now"`), ref(`button "Send"`),
		ref(`button "Fake"`), ref(`button "Pay"`), ref(`combobox "Size"`), ref(`generic`), "e999"})
	must(t, err)
	t.Logf("read in %v", time.Since(at))
	for _, refs := range [][]string{nil, {ref(`link "Two"`)}, {ref(`button "Buy now"`)}} {
		at = time.Now()
		_, err = b.Read(ctx, s, blue, refs)
		must(t, err)
		t.Logf("%d controls and %d fields read in %v", len(refs), len(r.Fields), time.Since(at))
	}
	want := []struct{ tag, attr, value, words string }{
		{"a", "href", "/two", "Two"}, {"a", "href", "#", "Hash"}, {"input", "name", "user", ""}, {"input", "name", "user", ""}, {"button", "type", "button", "Buy now"},
		{"input", "type", "submit", "Send"}, {"other", "role", "button", "Fake"}, {"button", "", "", "Pay"}, {"select", "", "", "Size"}, {}, {},
	}
	for i, w := range want {
		c := r.Controls[i]
		if c.Tag != w.tag || c.Attrs[w.attr] != w.value || c.Words != w.words {
			t.Errorf("control %d = %+v, want %+v", i, c, w)
		}
	}
	if r.Controls[7].Frame != url+"/frame" || r.Controls[0].Frame != url+"/" || r.URL != url+"/" {
		t.Errorf("frames %q and %q of %q", r.Controls[7].Frame, r.Controls[0].Frame, r.URL)
	}
	seen := ""
	for _, x := range r.Fields {
		seen += fmt.Sprintf("%s=%s/%v ", x.Attrs["type"]+x.Attrs["autocomplete"], x.Value, x.Shown)
	}
	if !strings.Contains(seen, "password=hunter22/true") || !strings.Contains(seen, "cc-number=4242424242424242/true") {
		t.Errorf("fields = %s", seen)
	}
	// The numbers still hold after it was read.
	if text, failed := call(t, s, "browser_click", map[string]any{"target": ref(`button "Buy now"`)}); failed {
		t.Errorf("the numbers went void: %s", text)
	}
	if text, failed := call(t, s, "browser_type", map[string]any{"target": ref(`textbox "User"`), "text": "x"}); failed {
		t.Error(text)
	}
	if r, err = b.Read(ctx, s, blue, nil); err != nil || r.Focus == nil || r.Focus.Attrs["name"] != "user" {
		t.Errorf("focus = %+v, %v", r.Focus, err)
	}
	call(t, s, "browser_navigate", map[string]any{"url": url + "/ask"})
	text, _ = call(t, s, "browser_snapshot", nil)
	text, _ = call(t, s, "browser_click", map[string]any{"target": ref(`button "Delete"`)})
	t.Log(text)
	if strings.Contains(text, "[Snapshot]") {
		t.Error("it leaves what the page says in a file")
	}
	if r, err = b.Read(ctx, s, blue, nil); err != nil || !strings.Contains(r.Dialog, "Really delete?") {
		t.Errorf("dialog = %q, %v", r.Dialog, err)
	}
	text, failed := call(t, s, "browser_handle_dialog", map[string]any{"accept": false})
	t.Log(text, failed)
	if os.Getenv("BROWSER_KEEP") != "" {
		time.Sleep(time.Minute)
	}
}

// The user sees the button they are asked about, and the numbers still hold.
func TestRealPictureShowsTheButton(t *testing.T) {
	url := startShop(t)
	b := chrome.New(chrome.Config{Dir: t.TempDir(), Hidden: true})
	t.Cleanup(b.Close)
	dir := t.TempDir()
	line, err := b.Connect(ctx, blue, dir)
	must(t, err)
	s, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil).Connect(ctx, line.Transport, nil)
	must(t, err)
	t.Cleanup(func() { s.Close(); line.End() })
	call(t, s, "browser_navigate", map[string]any{"url": url + "/long"})
	text, _ := call(t, s, "browser_snapshot", nil)
	m := regexp.MustCompile(`button "Pay".*?\[ref=(\w+)\]`).FindStringSubmatch(text)
	if m == nil {
		t.Fatalf("no button in %s", text)
	}
	red := func(refs []string) bool {
		t.Helper()
		at := time.Now()
		shot, err := b.Picture(ctx, s, blue, refs)
		must(t, err)
		img, err := jpeg.Decode(bytes.NewReader(shot))
		must(t, err)
		t.Logf("%v, %d KB in %v", img.Bounds().Size(), len(shot)>>10, time.Since(at))
		r, g, _, _ := img.At(img.Bounds().Dx()/4, img.Bounds().Dy()/2).RGBA()
		return r > 0xc000 && g < 0x4000
	}
	if red(nil) {
		t.Error("the button is there from the start")
	}
	if !red([]string{m[1]}) {
		t.Error("the button is not on the picture")
	}
	if text, failed := call(t, s, "browser_click", map[string]any{"target": m[1]}); failed {
		t.Error(text)
	}
	must(t, filepath.WalkDir(dir, func(path string, _ os.DirEntry, err error) error {
		if strings.HasSuffix(path, ".jpeg") || strings.HasSuffix(path, ".jpg") || strings.HasSuffix(path, ".png") {
			t.Errorf("it left %s", path)
		}
		return err
	}))
}

// The user sees in the app what a whale does, while no window is to be seen: the tab
// is behind another one, and then the window is minimized. The page hears nothing of
// it.
func TestRealGlimpseOfAPageNobodySees(t *testing.T) {
	url := startShop(t)
	b := chrome.New(chrome.Config{Dir: t.TempDir(), Hidden: true})
	t.Cleanup(b.Close)
	one, leave := join(t, b, 1)
	call(t, one, "browser_navigate", map[string]any{"url": url + "/red"})
	two, _ := join(t, b, 2)
	call(t, two, "browser_navigate", map[string]any{"url": url + "/two"})
	any := func(connector.Reading) bool { return true }
	red := func(when, visible string) {
		t.Helper()
		is := func() string {
			t.Helper()
			got, err := b.Ask(ctx, 1, `document.visibilityState + ' ' + window.moves`)
			must(t, err)
			return got
		}
		before, at := is(), time.Now()
		limited, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		shot, err := b.Glimpse(limited, 1, url+"/red", any)
		if err != nil || shot == nil {
			t.Errorf("%s: %d bytes, %v", when, len(shot), err)
			return
		}
		took, after := time.Since(at), is()
		img, err := jpeg.Decode(bytes.NewReader(shot))
		must(t, err)
		t.Logf("%s: %v, %d KB in %v, the page says %s", when, img.Bounds().Size(), len(shot)>>10, took, after)
		if r, g, _, _ := img.At(img.Bounds().Dx()/2, img.Bounds().Dy()/2).RGBA(); r < 0xf000 || g > 0x1000 {
			t.Errorf("%s: it is of another page", when)
		}
		if before != after || !strings.Contains(after, visible) {
			t.Errorf("%s: the page went from %s to %s, want %s all along", when, before, after, visible)
		}
	}
	red("in front of nobody", "visible")
	must(t, b.Show(ctx, 2)) // the other tab comes to the front of the window
	red("behind another tab", "visible")
	must(t, b.Minimize(ctx, 1))
	if is, err := b.Window(ctx, 1); err != nil || is != "minimized" {
		t.Fatalf("the window is %q, %v", is, err)
	}
	red("minimized", "visible")
	b.Take(1)
	if shot, err := b.Glimpse(ctx, 1, url+"/red", any); err == nil || shot != nil {
		t.Errorf("while the user has it: %d bytes, %v", len(shot), err)
	}
	b.Back(1)
	// Playwright tells every page that it is in front. Without it the page knows.
	leave()
	time.Sleep(time.Second)
	red("without Playwright", "hidden")
}

// Whether a picture may be taken hangs on the fields that are found, also in frames of
// other sites and behind what a page puts around them.
func TestRealGlimpseFindsTheFields(t *testing.T) {
	url := startShop(t)
	b := chrome.New(chrome.Config{Dir: t.TempDir(), Hidden: true})
	t.Cleanup(b.Close)
	s, _ := join(t, b, 1)
	other := strings.Replace(url, "127.0.0.1", "localhost", 1) // another site to Chrome
	for path, want := range map[string][]string{
		"/two":                        nil,
		"/fields/password":            {"password true"},
		"/fields/hidden":              {"password false", "password false", "password false"},
		"/fields/shadow":              {"password true", "password true"},
		"/fields/lies":                {"password true"},
		"/around?" + url:              {"password true"},
		"/around?" + other:            {"password true"},
		"/twice?" + other + "|" + url: {"password true"},
	} {
		call(t, s, "browser_navigate", map[string]any{"url": url + path})
		var now connector.Reading
		looked, at := 0, time.Now()
		shot, err := b.Glimpse(ctx, 1, url+path, func(r connector.Reading) bool { now = r; looked++; return true })
		if err != nil || shot == nil || looked != 2 {
			t.Errorf("%s: %d bytes, looked %d times, %v", path, len(shot), looked, err)
		}
		t.Logf("%s took %v", path, time.Since(at))
		var got []string
		for _, f := range now.Fields {
			got = append(got, fmt.Sprintf("%s %v", f.Attrs["type"], f.Shown))
			if f.Value != "" {
				t.Errorf("%s: it takes over what was typed", path)
			}
		}
		if !slices.Equal(got, want) || now.URL != url+path {
			t.Errorf("%s: found %q at %s, want %q", path, got, now.URL, want)
		}
	}
}

// Those who have only the desktop application of DeepSeek Harness get the Node.js
// in it.
func TestRealPlaywrightRunsInTheDesktopApplication(t *testing.T) {
	if _, err := os.Stat(chrome.Desktop); err != nil {
		t.Skip("it is not installed")
	}
	b := chrome.New(chrome.Config{Dir: t.TempDir(), Hidden: true, Getenv: func(name string) string {
		if name == "PATH" {
			return "/usr/bin:/bin"
		}
		return os.Getenv(name)
	}})
	t.Cleanup(b.Close)
	line, err := b.Connect(ctx, blue, t.TempDir())
	must(t, err)
	s, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil).Connect(ctx, line.Transport, nil)
	must(t, err)
	t.Cleanup(func() { s.Close(); line.End() })
	if text, failed := call(t, s, "browser_navigate", map[string]any{"url": startShop(t)}); failed {
		t.Error(text)
	}
}

// join connects the Playwright of a whale.
func join(t *testing.T, b *chrome.Browser, whale int64) (s *mcp.ClientSession, leave func()) {
	t.Helper()
	line, err := b.Connect(ctx, whale, t.TempDir())
	must(t, err)
	s, err = mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil).Connect(ctx, line.Transport, nil)
	must(t, err)
	leave = sync.OnceFunc(func() { s.Close(); line.End() })
	t.Cleanup(leave)
	return s, leave
}

// One window for all whales: each has its own tabs, all share who is signed in, and
// the tabs stay when Playwright goes.
func TestRealWhalesShareOneBrowser(t *testing.T) {
	url := startShop(t)
	b := chrome.New(chrome.Config{Dir: t.TempDir(), Downloads: t.TempDir(), Hidden: true})
	t.Cleanup(b.Close)
	closed := make(chan int64, 10)
	b.Closed(func(whale int64) { closed <- whale })
	one, leave := join(t, b, 1)
	two, _ := join(t, b, 2)
	at := time.Now()
	text, failed := call(t, one, "browser_navigate", map[string]any{"url": url + "/signin"})
	t.Logf("the first page took %v: %v", time.Since(at), failed)
	call(t, two, "browser_navigate", map[string]any{"url": url + "/who"})
	if text, _ = call(t, two, "browser_snapshot", nil); !strings.Contains(text, "you are blue") {
		t.Errorf("the other whale is not signed in: %s", text)
	}
	if text, _ = call(t, two, "browser_tabs", map[string]any{"action": "list"}); strings.Contains(text, "/signin") || !strings.Contains(text, "/who") {
		t.Errorf("tabs of the other whale: %s", text)
	}
	// A page in the background is there like the one in front.
	for i, s := range []*mcp.ClientSession{one, two} {
		at := time.Now()
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "browser_take_screenshot", Arguments: map[string]any{"type": "jpeg"}})
		must(t, err)
		if len(res.Content) < 2 {
			t.Errorf("whale %d got no picture: %+v", i+1, res.Content[0])
		}
		t.Logf("a picture took %v", time.Since(at))
	}
	// A link that opens a tab of its own.
	call(t, one, "browser_navigate", map[string]any{"url": url + "/links"})
	for _, link := range []string{"Plain", "Closed off"} {
		text, _ = call(t, one, "browser_snapshot", nil)
		if m := regexp.MustCompile(`link "` + link + `".*?\[ref=(\w+)\]`).FindStringSubmatch(text); m == nil {
			t.Fatalf("no link in %s", text)
		} else if text, failed = call(t, one, "browser_click", map[string]any{"target": m[1]}); failed {
			t.Error(text)
		}
	}
	time.Sleep(time.Second)
	if text, _ = call(t, one, "browser_tabs", map[string]any{"action": "list"}); strings.Count(text, "/two") != 2 {
		t.Errorf("tabs a page opened: %s", text)
	}
	if text, _ = call(t, two, "browser_tabs", map[string]any{"action": "list"}); strings.Contains(text, "/two") {
		t.Errorf("the other whale sees them: %s", text)
	}
	// While the user has it, and after.
	b.Take(1)
	if text, failed = call(t, one, "browser_snapshot", nil); !failed {
		t.Errorf("it still sees the page: %s", text)
	}
	b.Back(1)
	if text, failed = call(t, one, "browser_tabs", map[string]any{"action": "list"}); failed || strings.Count(text, "/two") != 2 {
		t.Errorf("tabs after it came back: %s", text)
	}
	// Playwright is restarted, as with dsh.
	leave()
	one, _ = join(t, b, 1)
	if text, failed = call(t, one, "browser_tabs", map[string]any{"action": "list"}); failed || strings.Count(text, "/two") != 2 {
		t.Errorf("tabs after a restart: %s", text)
	}
	must(t, b.Show(ctx, 2))
	must(t, b.Drop(ctx, 2))
	select {
	case whale := <-closed:
		if whale != 2 {
			t.Errorf("whale %d has no tabs left", whale)
		}
	case <-time.After(5 * time.Second):
		t.Error("nobody heard that the tab is closed")
	}
	time.Sleep(200 * time.Millisecond) // Playwright hears of it too
	if text, failed = call(t, two, "browser_navigate", map[string]any{"url": url + "/file"}); failed {
		t.Log(text)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if got := b.Saved(2); len(got) == 1 {
			if filepath.Base(got[0]) != "mywhale-test-of-a-download.txt" {
				t.Errorf("saved %s", got)
			}
			break
		} else if time.Now().After(deadline) {
			t.Errorf("saved %q", got)
			break
		}
	}
}

// Who is signed in stays when the app is closed.
func TestRealSignInsStay(t *testing.T) {
	url, dir := startShop(t), t.TempDir()
	for _, path := range []string{"/signin", "/who"} {
		b := chrome.New(chrome.Config{Dir: dir, Hidden: true})
		s, leave := join(t, b, 1)
		call(t, s, "browser_navigate", map[string]any{"url": url + path})
		if text, _ := call(t, s, "browser_snapshot", nil); !strings.Contains(text, "you are blue") {
			t.Errorf("%s: %s", path, text)
		}
		at := time.Now()
		b.Close()
		t.Logf("closed in %v", time.Since(at))
		leave()
	}
}

const blue = 1

var ctx = context.Background()

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func call(t *testing.T, s *mcp.ClientSession, tool string, args any) (answer string, failed bool) {
	t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	must(t, err)
	for _, part := range res.Content {
		if part, ok := part.(*mcp.TextContent); ok {
			answer += part.Text
		}
	}
	return answer, res.IsError
}
