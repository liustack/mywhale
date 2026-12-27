//go:build browser

package chrome_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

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
		case "/two":
			fmt.Fprint(w, `<title>Two</title><h1>Two</h1>`)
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
	line, err := b.Connect(ctx, blue, t.TempDir())
	must(t, err)
	s, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil).Connect(ctx, line.Transport, nil)
	must(t, err)
	t.Cleanup(func() { s.Close(); line.End() })
	if text, failed := call(t, s, "browser_navigate", map[string]any{"url": startShop(t)}); failed {
		t.Error(text)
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
