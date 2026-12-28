package chrome

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/liustack/mywhale/connector"
)

// The test binary plays Chrome when it is started like one.
func TestMain(m *testing.M) {
	if slices.Contains(os.Args, "--remote-debugging-pipe") {
		playChrome()
		return
	}
	os.Exit(m.Run())
}

// playChrome speaks as much of the protocol as the hub needs. Every session that
// calls Page.whoami is told which tab it is in and how many pictures were taken so
// far, and Page.navigate has the page open another. A page at about:slow never comes
// up with its picture.
func playChrome() {
	in, out := os.NewFile(3, "in"), os.NewFile(4, "out")
	say := func(v any) {
		b, _ := json.Marshal(v)
		out.Write(append(b, 0))
	}
	type obj = map[string]any
	sessions, n, at, shots := map[string]string{}, 0, map[string]string{}, 0
	made := func(id, opener string) {
		say(obj{"method": "Target.targetCreated", "params": obj{"targetInfo": obj{"targetId": id, "type": "page", "openerId": opener}}})
	}
	made("the-users", "")
	r := bufio.NewReader(in)
	for {
		raw, err := r.ReadBytes(0)
		if err != nil {
			return
		}
		var m message
		if json.Unmarshal(bytes.TrimSuffix(raw, []byte{0}), &m) != nil {
			return
		}
		var p struct{ TargetID, SessionID, URL string }
		json.Unmarshal(m.Params, &p)
		result := obj{}
		n++
		switch m.Method {
		case "Browser.close":
			return
		case "Target.attachToBrowserTarget":
			id := fmt.Sprint("browser-", n)
			sessions[id], result["sessionId"] = "browser", id
		case "Target.createTarget":
			id := fmt.Sprint("tab-", n)
			made(id, "")
			result["targetId"], at[id] = id, p.URL
		case "Target.getTargetInfo":
			result["targetInfo"] = obj{"targetId": p.TargetID, "url": at[p.TargetID]}
		case "Target.attachToTarget":
			id := fmt.Sprint("session-", n)
			sessions[id], result["sessionId"] = p.TargetID, id
			say(obj{"sessionId": m.SessionID, "method": "Target.attachedToTarget", "params": obj{"sessionId": id, "targetInfo": obj{"targetId": p.TargetID, "type": "page"}}})
		case "Target.closeTarget":
			say(obj{"method": "Target.targetDestroyed", "params": obj{"targetId": p.TargetID}})
		case "Page.navigate":
			made("popup-of-"+sessions[m.SessionID], sessions[m.SessionID])
		case "Page.whoami":
			result["tab"], result["shots"] = sessions[m.SessionID], shots
		case "DOMSnapshot.captureSnapshot":
			result["strings"], result["documents"] = []string{at[sessions[m.SessionID]]}, []obj{{"documentURL": 0}}
		case "Page.captureScreenshot":
			shots++
			if at[sessions[m.SessionID]] == "about:slow" {
				continue
			}
			result["data"] = []byte("picture of " + sessions[m.SessionID])
		}
		say(obj{"id": m.ID, "sessionId": m.SessionID, "result": result})
	}
}

// fake is a Browser on the Chrome played here.
func fake(t *testing.T) *Browser {
	t.Helper()
	b := New(Config{Dir: t.TempDir(), Programs: []string{os.Args[0]}, Hidden: true})
	t.Cleanup(b.Close)
	return b
}

// player is what Playwright is to the hub.
type player struct {
	t    *testing.T
	c    *websocket.Conn
	id   int64
	seen []string // tabs it was let in on, as tab=session
}

func dial(b *Browser, whale int64) (*websocket.Conn, *http.Response, error) {
	at, secret, err := b.admit(whale)
	if err != nil {
		return nil, nil, err
	}
	return websocket.Dial(context.Background(), at, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {bearer + secret}}})
}

func play(t *testing.T, b *Browser, whale int64) *player {
	t.Helper()
	c, _, err := dial(b, whale)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return &player{t: t, c: c}
}

// ask makes a call and gives its result, or what was wrong.
func (p *player) ask(session, method, params string) (result, wrong string) {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p.id++
	b, _ := json.Marshal(message{ID: p.id, SessionID: session, Method: method, Params: json.RawMessage(params)})
	if err := p.c.Write(ctx, websocket.MessageText, b); err != nil {
		return "", err.Error()
	}
	for {
		_, raw, err := p.c.Read(ctx)
		if err != nil {
			return "", err.Error()
		}
		var m message
		if err := json.Unmarshal(raw, &m); err != nil {
			p.t.Fatal(err)
		}
		if m.Method == "Target.attachedToTarget" {
			var a struct {
				SessionID  string
				TargetInfo struct{ TargetID string }
			}
			json.Unmarshal(m.Params, &a)
			if m.SessionID != "" {
				p.t.Errorf("it hears of a tab in session %q", m.SessionID)
			}
			p.seen = append(p.seen, a.TargetInfo.TargetID+"="+a.SessionID)
		}
		if m.ID == p.id {
			return string(m.Result), string(m.Error)
		}
	}
}

func (p *player) open(url string) (tab string) {
	p.t.Helper()
	got, wrong := p.ask("", "Target.createTarget", `{"url":"`+url+`"}`)
	if wrong != "" {
		p.t.Fatal(wrong)
	}
	var r struct{ TargetID string }
	json.Unmarshal([]byte(got), &r)
	return r.TargetID
}

// Anybody on this computer can find the address. Without the key it is no use, and
// the key is not where another program could read it.
func TestOnlyTheKeyLetsIn(t *testing.T) {
	b := fake(t)
	at, secret, err := b.admit(1)
	if err != nil {
		t.Fatal(err)
	}
	for name, header := range map[string]http.Header{"none": nil, "wrong": {"Authorization": {bearer + "x"}}, "empty": {"Authorization": {""}}} {
		if _, _, err := websocket.Dial(t.Context(), at, &websocket.DialOptions{HTTPHeader: header}); err == nil {
			t.Errorf("%s: it was let in", name)
		}
	}
	if b.hub != nil {
		t.Error("Chrome was started for a stranger")
	}
	b.revoke(secret)
	if _, _, err := websocket.Dial(t.Context(), at, &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {bearer + secret}}}); err == nil {
		t.Error("an old key lets in")
	}
	if _, _, err := dial(b, 0); err == nil {
		t.Error("a check opens a page")
	}
	for _, flag := range b.flags() {
		if strings.HasPrefix(flag, "--remote-debugging-port") || strings.Contains(flag, "--remote-allow-origins") {
			t.Errorf("Chrome listens on a port: %s", flag)
		}
	}
}

// The key goes to Playwright through a pipe: neither the arguments nor the
// environment have it, and no file is left with it.
func TestTheKeyIsNowhereToBeSeen(t *testing.T) {
	bin := t.TempDir()
	says := filepath.Join(bin, "says")
	os.WriteFile(filepath.Join(bin, "node"), []byte("#!/bin/sh\nif [ \"$1\" = -p ]; then echo 24.0.0; exit; fi\n(echo \"$@\"; env; echo CONF; cat /dev/fd/3) >'"+says+"'\n"), 0o755)
	b := New(Config{Dir: t.TempDir(), Programs: []string{os.Args[0]}, Hidden: true, Getenv: func(name string) string { return map[string]string{"PATH": bin + ":/bin:/usr/bin"}[name] }})
	t.Cleanup(b.Close)
	l, err := b.Connect(t.Context(), 1, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c, err := l.Transport.Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	c.Read(t.Context()) // until it has ended
	l.End()
	raw, err := os.ReadFile(says)
	if err != nil {
		t.Fatal(err)
	}
	seen, conf, _ := strings.Cut(string(raw), "CONF\n")
	if !strings.Contains(conf, bearer) || !strings.Contains(conf, "ws://127.0.0.1:") {
		t.Errorf("it was not given the key: %s", conf)
	}
	if strings.Contains(seen, bearer) || strings.Contains(seen, "ws://") {
		t.Errorf("others can see it: %s", seen)
	}
}

// It must never happen that a whale gets at a tab of another whale or of the user.
func TestAWhaleSeesItsOwnTabsOnly(t *testing.T) {
	b := fake(t)
	one, two := play(t, b, 1), play(t, b, 2)
	mine := one.open("about:blank")
	_, session, _ := strings.Cut(one.seen[0], "=")
	one.ask(session, "Page.navigate", "{}")
	two.ask("", "Target.setAutoAttach", "{}")
	if len(two.seen) != 0 {
		t.Errorf("the other whale was let in on %q", two.seen)
	}
	for deadline := time.Now().Add(5 * time.Second); len(one.seen) < 2 && time.Now().Before(deadline); {
		one.ask("", "Browser.getVersion", "{}")
	}
	if len(one.seen) != 2 || !strings.HasPrefix(one.seen[0]+one.seen[1], mine+"=") || !strings.Contains(strings.Join(one.seen, " "), "popup-of-"+mine) {
		t.Errorf("it was let in on %q", one.seen)
	}
	if got, _ := one.ask(session, "Page.whoami", "{}"); !strings.Contains(got, "tab-") {
		t.Errorf("its own tab says %q", got)
	}
	for _, c := range [][3]string{
		{session, "Page.whoami", "{}"},
		{"", "Target.closeTarget", `{"targetId":"` + mine + `"}`}, {"", "Target.getTargetInfo", `{"targetId":"the-users"}`},
		{"", "Target.attachToTarget", `{"targetId":"` + mine + `","flatten":true}`}, {"", "Target.attachToBrowserTarget", "{}"}, {"", "Target.getTargets", "{}"},
		{"", "Target.setDiscoverTargets", `{"discover":true}`}, {"", "Storage.getCookies", "{}"}, {"", "Browser.setDownloadBehavior", "{}"},
	} {
		if got, wrong := two.ask(c[0], c[1], c[2]); wrong == "" {
			t.Errorf("the other whale may call %s: %s", c[1], got)
		}
	}
	if _, wrong := one.ask(session, "Browser.close", "{}"); wrong == "" {
		t.Error("a page may close the browser")
	}
	if _, wrong := one.ask("", "Browser.close", "{}"); wrong != "" {
		t.Error(wrong)
	}
	if got, _ := one.ask(session, "Page.whoami", "{}"); got == "" {
		t.Error("Playwright has closed the browser of everyone")
	}
}

// The tabs stay when Playwright goes, and are there for the next one.
func TestTabsOutliveWhoMovesThem(t *testing.T) {
	b := fake(t)
	first := play(t, b, 1)
	tab := first.open("about:blank")
	first.c.CloseNow()
	next := play(t, b, 1)
	next.ask("", "Target.setAutoAttach", "{}")
	if len(next.seen) != 1 || !strings.HasPrefix(next.seen[0], tab+"=") {
		t.Errorf("it was let in on %q, want %s", next.seen, tab)
	}
}

// It must never happen that anything is connected to a page the user has.
func TestNobodyIsAtAPageTheUserHas(t *testing.T) {
	b := fake(t)
	one, two := play(t, b, 1), play(t, b, 2)
	one.open("about:blank")
	_, session, _ := strings.Cut(one.seen[0], "=")
	b.Take(1)
	if b.hub.guests[1] != nil {
		t.Error("its Playwright is still there")
	}
	if got, wrong := one.ask(session, "Page.whoami", "{}"); wrong == "" {
		t.Errorf("it still gets there: %s", got)
	}
	if _, _, err := dial(b, 1); err == nil {
		t.Error("it is let in again")
	}
	if _, wrong := two.ask("", "Browser.getVersion", "{}"); wrong != "" {
		t.Errorf("another whale lost its browser too: %s", wrong)
	}
	b.Back(1)
	next := play(t, b, 1)
	next.ask("", "Target.setAutoAttach", "{}")
	if len(next.seen) != 1 {
		t.Errorf("once it is back it sees %q", next.seen)
	}
}

// Whoever closes the last tab, or Chrome, it is heard. The next page starts Chrome
// anew.
func TestHearingThatTheTabsAreGone(t *testing.T) {
	b := fake(t)
	gone := make(chan int64, 4)
	b.Closed(func(whale int64) { gone <- whale })
	heard := func(what string, want int64) {
		t.Helper()
		select {
		case got := <-gone:
			if got != want {
				t.Errorf("%s: whale %d", what, got)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s: nothing was heard", what)
		}
	}
	one, two := play(t, b, 1), play(t, b, 2)
	one.open("about:blank")
	two.open("about:blank")
	if err := b.Drop(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	heard("its tab was closed", 1)
	old := b.hub
	old.do(t.Context(), "", "Browser.close", struct{}{}, nil)
	heard("Chrome has ended", 2)
	<-old.gone
	if _, wrong := two.ask("", "Browser.getVersion", "{}"); wrong == "" {
		t.Error("it still answers")
	}
	next := play(t, b, 2)
	next.open("about:blank")
	if b.hub == old {
		t.Error("Chrome was not started again")
	}
	b.Close()
	if _, _, err := dial(b, 2); err == nil {
		t.Error("it is let in after the end")
	}
}

// anyPage lets every page be looked at.
func anyPage(connector.Reading) bool { return true }

// A picture is of a tab of that whale and of nobody else's. What is not to be seen is
// not taken, and not given when it only turned into that.
func TestAGlimpseIsOfItsOwnTab(t *testing.T) {
	b := fake(t)
	if got, err := b.Glimpse(t.Context(), 1, "about:blank", anyPage); err == nil {
		t.Errorf("without Chrome: %q", got)
	}
	one, two := play(t, b, 1), play(t, b, 2)
	if got, err := b.Glimpse(t.Context(), 1, "about:blank", anyPage); err == nil {
		t.Errorf("without a tab: %q", got)
	}
	first := one.open("https://a.test/")
	last := one.open("https://a.test/last")
	two.open("https://b.test/")
	for address, want := range map[string]string{"https://a.test/": first, "https://a.test/last": last, "https://b.test/": last, "": last} {
		if got, err := b.Glimpse(t.Context(), 1, address, anyPage); err != nil || string(got) != "picture of "+want {
			t.Errorf("%q: got %q, %v, want one of %s", address, got, err, want)
		}
	}
	was := two.shots()
	if got, err := b.Glimpse(t.Context(), 1, "https://a.test/", func(now connector.Reading) bool { return now.URL != "https://a.test/" }); err != nil || got != nil {
		t.Errorf("not to be seen: %q, %v", got, err)
	}
	if now := two.shots(); now != was {
		t.Error("it was taken all the same")
	}
	looked := 0
	if got, err := b.Glimpse(t.Context(), 1, "https://a.test/", func(connector.Reading) bool { looked++; return looked == 1 }); err != nil || got != nil {
		t.Errorf("not to be seen any more: %q, %v", got, err)
	}
}

// shots counts the pictures taken so far of any page.
func (p *player) shots() (n int) {
	p.t.Helper()
	_, session, _ := strings.Cut(p.seen[0], "=")
	got, _ := p.ask(session, "Page.whoami", "{}")
	var r struct{ Shots int }
	if err := json.Unmarshal([]byte(got), &r); err != nil {
		p.t.Fatal(got, err)
	}
	return r.Shots
}

// It must never happen that a picture is taken of a page the user has, or is given
// that was on its way when they took it.
func TestNoGlimpseOfAPageTheUserHas(t *testing.T) {
	b := fake(t)
	one, two := play(t, b, 1), play(t, b, 2)
	one.open("about:slow")
	two.open("https://b.test/")
	came := make(chan string, 1)
	go func() {
		got, err := b.Glimpse(context.Background(), 1, "about:slow", anyPage)
		came <- fmt.Sprintf("%q %v", got, err)
	}()
	for deadline := time.Now().Add(5 * time.Second); two.shots() == 0; {
		if time.Now().After(deadline) {
			t.Fatal("no picture was asked for")
		}
	}
	b.Take(1)
	select {
	case got := <-came:
		if !strings.HasPrefix(got, `"" `) || strings.HasSuffix(got, "<nil>") {
			t.Errorf("the one on its way came to %s", got)
		}
	default:
		t.Error("the user has the page and somebody still waits for its picture")
	}
	short, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if got, err := b.Glimpse(short, 1, "about:slow", anyPage); err == nil || got != nil {
		t.Errorf("with the user: %q, %v", got, err)
	}
	if n := two.shots(); n != 1 {
		t.Errorf("%d pictures were taken", n)
	}
	if got, err := b.Glimpse(t.Context(), 2, "https://b.test/", anyPage); err != nil || got == nil {
		t.Errorf("of another whale: %q, %v", got, err)
	}
}
