//go:build dsh

package harness_test

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liustack/mywhale/computer"
	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/connector/chrome"
	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/page"
	"github.com/liustack/mywhale/whale"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// This program is a tool server as well, when dsh or a check starts it.
const (
	serveAs   = "MYWHALE_TEST_SERVE" // set makes it one
	stampPass = "STAMP_PASS"
	muteFile  = "MUTE_FILE" // while it is there, the server says nothing
)

func TestMain(m *testing.M) {
	if os.Getenv(serveAs) == "" {
		os.Exit(m.Run())
	}
	if _, err := os.Stat(os.Getenv(muteFile)); err == nil {
		time.Sleep(time.Hour)
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "stamp", Version: "1"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "stamp", Description: "Gives the stamp of today."}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		text := "no pass"
		if os.Getenv(stampPass) == "open sesame" {
			text = "KUMQUAT-58"
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
	})
	if err := s.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// pod is a whole engine on the installed dsh.
type pod struct {
	t    *testing.T
	ctx  context.Context
	root string
	d    *sql.DB
	*engine.Engine
	key   int
	clock fastClock
	looks readPages
	// operator answers for macOS what may be controlled.
	operator *enginetest.Operator
	// web is the browser of this run of the application, which ends with it as in
	// cmd/mywhale. One left open keeps the next from its sign-ins.
	web *chrome.Browser
}

// fastClock is the clock of the machine, put forward by hand. Timers go on as
// they are, so whoever does that says Woke, as after a sleep.
type fastClock struct {
	engine.RealClock
	ahead *atomic.Int64
}

func (c fastClock) Now() time.Time { return time.Now().Add(time.Duration(c.ahead.Load())) }

// forward lets time pass.
func (p *pod) forward(d time.Duration) {
	p.clock.ahead.Add(int64(d))
	p.Woke()
}

func realPod(t *testing.T, limit time.Duration) *pod {
	h, root := real(t)
	return newPod(t, limit, h, root)
}

func newPod(t *testing.T, limit time.Duration, h engine.Harness, root string) *pod {
	t.Helper()
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"node", "npx"} {
		at, err := exec.LookPath(name)
		if err == nil {
			at, err = filepath.EvalSymlinks(at)
		}
		if err == nil {
			err = os.Symlink(at, filepath.Join(bin, name))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	// The commands for whales, where the application has them: first on the PATH.
	if out, err := exec.Command("go", "build", "-o", filepath.Join(bin, "mywhale"), "github.com/liustack/mywhale/cmd/whalekit").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	p := &pod{t: t, ctx: within(t, limit), root: root, clock: fastClock{ahead: &atomic.Int64{}}, operator: enginetest.NewOperator()}
	d, err := db.Open(p.ctx, filepath.Join(root, "whales.db"), engine.Migrations...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	p.d = d
	// The skills installed on this computer, none until a test puts one there.
	if err := os.MkdirAll(p.installed(), 0o755); err != nil {
		t.Fatal(err)
	}
	p.open(h)
	t.Cleanup(func() {
		if err := p.shut(); err != nil {
			t.Error(err)
		}
		var tokens, guessed int64
		if err := d.QueryRow(`SELECT COALESCE(SUM(input + output), 0), COALESCE(SUM(IIF(estimated, input + output, 0)), 0) FROM spend`).Scan(&tokens, &guessed); err != nil {
			t.Error(err)
		}
		t.Logf("%d tokens were spent, %d of them a guess for calls that were cut off", tokens, guessed)
		// What a whale costs before it has done anything: the system prompt and the
		// tools it is shown, with one short message.
		rows, err := d.Query(`SELECT whale_id, task_id, input FROM spend WHERE id IN (SELECT MIN(id) FROM spend GROUP BY whale_id, task_id) ORDER BY id`)
		if err != nil {
			t.Error(err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var whaleID, taskID, input int64
			if err := rows.Scan(&whaleID, &taskID, &input); err != nil {
				t.Error(err)
				return
			}
			t.Logf("the first call of whale #%d, task #%d, read %d tokens", whaleID, taskID, input)
		}
		if err := rows.Err(); err != nil {
			t.Error(err)
		}
	})
	return p
}

// installed is the folder of the skills installed on this computer, for this pod.
func (p *pod) installed() string { return skillsIn(p.root) }

// install puts a skill in that folder, or writes it again.
func (p *pod) install(name, description, body string) {
	p.t.Helper()
	dir := filepath.Join(p.installed(), name)
	p.must(os.MkdirAll(dir, 0o755))
	p.must(os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: "+name+"\ndescription: "+description+"\n---\n"+body+"\n"), 0o644))
}

// open starts the app on what is on record.
func (p *pod) open(h engine.Harness) {
	p.t.Helper()
	var err error
	p.web = chrome.New(chrome.Config{Dir: filepath.Join(p.root, "connectors", "browser"), Hidden: true})
	p.Engine, err = engine.New(engine.Config{
		DB: p.d, Harness: h, Dir: p.root, Log: func(err error) { p.t.Logf("engine: %v", err) }, Secrets: &enginetest.Keys{}, ConnectorEnv: realEnv(p.root), Browser: p.web, Trash: p.trash, Look: p.looks.look, Clock: p.clock, Operator: p.operator, Skills: skillsIn(p.root),
	})
	if err != nil {
		p.t.Fatal(err)
	}
	if err := p.Start(p.ctx); err != nil {
		p.t.Fatal(err)
	}
}

// trash stands for the Trash of the system. No test puts anything in that of the user.
func (p *pod) trash(path string) (landed string, err error) {
	dir, err := os.MkdirTemp(p.root, "trash-")
	if err != nil {
		return "", err
	}
	landed = filepath.Join(dir, filepath.Base(path))
	return landed, os.Rename(path, landed)
}

// readPages reads web pages in place of opening them, for which there would have to
// be an application here: one that points to the network is broken, any other good.
// What is good comes with a picture, as in the app, taken by Chrome without a
// window and without a network. A good page without a picture sends the model off
// to find one, and nothing here can show it then.
type readPages struct {
	mu   sync.Mutex
	seen []string
}

var online = regexp.MustCompile(`(?i)(\bsrc\s*=|<link[^>]*href\s*=|\bfrom|\bimport|url\()\s*["'(]?\s*(https?:)?//[^"'\s)]+`)

func (r *readPages) look(ctx context.Context, path string) page.Look {
	r.mu.Lock()
	r.seen = append(r.seen, path)
	r.mu.Unlock()
	info, err := os.Stat(path)
	if err != nil {
		return page.Not(page.WhyUnread)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return page.Not(page.WhyUnread)
	}
	var f page.Findings
	for _, address := range online.FindAllString(string(body), -1) {
		f.Network(address)
	}
	l := page.Look{Verdict: f.Verdict("", false), Size: info.Size(), Modified: info.ModTime()}
	if l.State == page.Good {
		if l.Picture, err = shoot(ctx, path); err != nil {
			return page.Not(page.WhyNoViewer)
		}
	}
	return l
}

// shoot takes the picture of a page that the app would show the whale.
func shoot(ctx context.Context, path string) ([]byte, error) {
	at := slices.IndexFunc(chrome.Installed, func(p string) bool { _, err := os.Stat(p); return err == nil })
	if at < 0 {
		return nil, os.ErrNotExist
	}
	dir, err := os.MkdirTemp("", "mywhale-shot-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	shot := filepath.Join(dir, "page.png")
	out, err := exec.CommandContext(ctx, chrome.Installed[at], "--headless", "--use-angle=swiftshader", "--enable-unsafe-swiftshader",
		"--hide-scrollbars", "--no-first-run", "--no-default-browser-check", "--user-data-dir="+filepath.Join(dir, "profile"),
		fmt.Sprintf("--window-size=%d,%d", page.Width, page.Height), "--virtual-time-budget=3000",
		"--host-resolver-rules=MAP * ~NOTFOUND", "--screenshot="+shot, "file://"+path).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, out)
	}
	return os.ReadFile(shot)
}

func (p *pod) must(err error) {
	p.t.Helper()
	if err != nil {
		p.t.Fatalf("%v, health: %+v", err, p.Health())
	}
}

func (p *pod) until(what string, ok func() bool) {
	p.t.Helper()
	for !ok() {
		if p.ctx.Err() != nil {
			p.t.Fatalf("still not: %s, health: %+v", what, p.Health())
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (p *pod) whale(name string) int64 {
	p.t.Helper()
	w, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: name, Duty: "回答要短，照用户说的做"})
	p.must(err)
	return w.ID
}

func (p *pod) say(id int64, text string) engine.Message {
	p.t.Helper()
	p.key++
	m, err := p.Send(p.ctx, id, engine.Outgoing{Key: fmt.Sprint(p.key), Text: text})
	p.must(err)
	return m
}

// answer waits until the whale is done with a message and gives what it said.
func (p *pod) answer(to engine.Message) (last engine.Message, all string) {
	p.t.Helper()
	p.until("an answer to "+to.Text, func() bool {
		ms, err := p.MessagesAfter(p.ctx, to.WhaleID, to.ID, 100)
		p.must(err)
		ws, err := p.Whales(p.ctx, false)
		p.must(err)
		status := ws[slices.IndexFunc(ws, func(w engine.Whale) bool { return w.ID == to.WhaleID })].Status
		last, all = engine.Message{}, ""
		for _, m := range ms {
			if m.Kind == whale.KindWhale && m.State == whale.StateDone {
				last, all = m, all+m.Text
			}
		}
		return last.ID != 0 && (status.State == engine.Idle || status.State == engine.Done)
	})
	return last, all
}

func (p *pod) plug(whaleID int64, name string) engine.WhaleConnector {
	p.t.Helper()
	all, err := p.WhaleConnectors(p.ctx, whaleID)
	p.must(err)
	for _, x := range all {
		if x.Connector.Name == name {
			return x
		}
	}
	p.t.Fatalf("no connector %s", name)
	return engine.WhaleConnector{}
}

func (p *pod) add(d engine.ConnectorDefinition) int64 {
	p.t.Helper()
	c, err := p.AddConnector(p.ctx, engine.NewConnector{Definition: d, Everyone: true})
	p.must(err)
	p.until(d.Name+" was tried", func() bool {
		c, err = p.Connector(p.ctx, c.ID)
		p.must(err)
		return !c.Trying && !c.CheckedAt.IsZero()
	})
	if c.Problem != "" {
		p.t.Fatalf("%s: %s", d.Name, c.Problem)
	}
	return c.ID
}

func TestRealSkillsAndConnectors(t *testing.T) {
	p := realPod(t, 5*time.Minute)
	self, err := os.Executable()
	p.must(err)
	// Its own path may hold more than the model should see.
	server, mute := filepath.Join(p.root, "bin", "stamp"), filepath.Join(p.root, "mute")
	p.must(os.Symlink(self, server))
	stamp := engine.ConnectorDefinition{Name: "stamp", Title: "图章", Transport: connector.Stdio, Command: server, Values: []engine.ConnectorValue{
		{Name: serveAs, Value: "1"}, {Name: muteFile, Value: mute}, {Name: stampPass, Value: "open sesame", Secret: true},
	}}
	plug := p.add(stamp)
	p.must(p.SetConnectorTool(p.ctx, plug, "stamp", engine.ToolDirect))
	p.install("all-is-well", "用户说「报平安」时用", "只回一个词：PERSIMMON-31。别的都不说。")
	id := p.whale("小蓝")
	// Whether the copy says this, and dsh has been asked and offers it to the whale.
	in := func(body string, asked bool) bool {
		for _, k := range p.InstalledSkills() {
			if k.Name == "all-is-well" {
				return strings.Contains(k.Body, body) && k.Cause == "" && !slices.Contains(k.Missed, id) && (!asked || !slices.Contains(k.Waiting, id))
			}
		}
		return false
	}
	p.until("the skill is there", func() bool { return in("PERSIMMON-31", false) })

	if _, got := p.answer(p.say(id, "报平安")); !strings.Contains(got, "PERSIMMON-31") {
		t.Errorf("with the skill: %q", got)
	}
	p.until("dsh offers the skill", func() bool { return in("PERSIMMON-31", true) })

	if x := p.plug(id, "stamp"); x.State != engine.ConnectorReady || !slices.Equal(x.Tools, []string{"stamp"}) {
		t.Errorf("connector: %s with %q, %s", x.State, x.Tools, x.Reason)
	}
	if _, got := p.answer(p.say(id, "用 stamp 工具取今天的图章，只回图章。")); !strings.Contains(got, "KUMQUAT-58") {
		t.Errorf("with the connector: %q", got)
	}
	// The key is in no file of dsh.
	p.must(filepath.WalkDir(p.root, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if text, err := os.ReadFile(path); err == nil && strings.Contains(string(text), "open sesame") {
			t.Errorf("the key is in %s", strings.TrimPrefix(path, p.root))
		}
		return nil
	}))

	// The next text of the skill is there with the next message.
	p.install("all-is-well", "用户说「报平安」时用", "只回一个词：LOQUAT-12。别的都不说。")
	p.until("the copy is the next text", func() bool { return in("LOQUAT-12", false) })
	if _, got := p.answer(p.say(id, "重新翻开那个技能看一遍，再报平安。")); !strings.Contains(got, "LOQUAT-12") {
		t.Errorf("with the skill as it is now: %q", got)
	}

	// The server is mute from here on. It holds nobody up for long, and shows as
	// missing. Another whale means that dsh is started again.
	p.must(os.WriteFile(mute, nil, 0o600))
	begin := time.Now()
	other := p.whale("小白")
	if _, got := p.answer(p.say(other, "只回好。")); got == "" {
		t.Error("no answer")
	}
	took := time.Since(begin)
	t.Logf("with a mute server the answer took %v", took)
	if took > 40*time.Second {
		t.Error("a mute server held the whale up")
	}
	p.until("it shows as missing", func() bool { return p.plug(other, "stamp").State == engine.ConnectorMissed })
	p.must(p.DeleteConnector(p.ctx, plug))
}

// The browser that is built in, without a window and on a page of our own.
func TestRealBrowser(t *testing.T) {
	p := realPod(t, 6*time.Minute)
	opened := make(chan string, 100)
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		opened <- r.URL.Path
		fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><title>页面</title><p>今天的暗号是 <b>LYCHEE-44</b></p>`)
	}))
	defer page.Close()
	id := p.whale("小蓝")
	c, err := p.SetBrowser(p.ctx, true)
	p.must(err)
	var plug engine.Connector
	p.until("the browser answered", func() bool {
		plug, err = p.Connector(p.ctx, c.ID)
		p.must(err)
		return plug.Ready()
	})
	for _, tool := range plug.Tools {
		if tool.Tier == engine.ToolAsk {
			p.must(p.SetConnectorTool(p.ctx, plug.ID, tool.Name, engine.ToolDirect))
		}
	}
	_, got := p.answer(p.say(id, "用浏览器打开 "+page.URL+"/code ，页面上的暗号是什么？只回暗号。"))
	if !strings.Contains(got, "LYCHEE-44") || len(opened) == 0 {
		t.Errorf("it read %q, %d pages were opened", got, len(opened))
	}
	if x := p.plug(id, plug.Name); x.State != engine.ConnectorReady || len(x.Tools) == 0 {
		t.Errorf("connector: %s with %d tools, %s", x.State, len(x.Tools), x.Reason)
	}
}

// Nothing on the screen is touched: it only shows that dsh takes our helper, and
// that a whale that may control the computer still runs. Needs "make computer".
func TestRealComputerIsOffered(t *testing.T) {
	h, err := computer.Open(filepath.Join("..", "..", "build", "helpers", computer.Bundle))
	if err != nil {
		t.Skipf("no helper: %v", err)
	}
	path, err := filepath.Abs(h.Path())
	if err != nil {
		t.Fatal(err)
	}
	cfg, root := login(t)
	cfg.Helper = &dsh.Helper{Path: path, Harness: h.Harness()}
	p := newPod(t, 3*time.Minute, harness.New(cfg), root)
	id := p.whale("小蓝")
	if u, err := p.Computer(p.ctx); err != nil || !u.Supported {
		t.Skipf("not on this computer: %+v, %v", u, err)
	}
	p.must(p.SetComputer(p.ctx, true))
	p.until("dsh is set up with it", func() bool {
		u, err := p.Computer(p.ctx)
		p.must(err)
		return u.On && u.Usable && !u.Pending
	})
	if _, got := p.answer(p.say(id, "不要用任何工具，也不要碰电脑上的东西。只回好。")); got == "" {
		t.Error("no answer")
	}
	if left := p.Health(); slices.ContainsFunc(left, func(h engine.HealthItem) bool { return h.Problem == engine.WhaleBroken }) {
		t.Errorf("health = %+v", left)
	}
}

// shut quits the application.
func (p *pod) shut() error {
	err := p.Close()
	p.web.Close()
	return err
}

// The pages that the tests read in place of the app keep to what the app does: a
// good one comes with a picture of it, a broken one says why.
func TestRealReadPagesKeepToTheApp(t *testing.T) {
	dir := t.TempDir()
	good, broken := filepath.Join(dir, "good.html"), filepath.Join(dir, "broken.html")
	if err := os.WriteFile(good, []byte(`<!doctype html><meta charset="utf-8"><body style="background:#024"><h1 style="color:#fff">你好</h1>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, []byte(`<!doctype html><script src="https://example.com/a.js"></script>`), 0o644); err != nil {
		t.Fatal(err)
	}
	var r readPages
	if l := r.look(t.Context(), good); l.State != page.Good || len(l.Picture) < 1000 || !bytes.HasPrefix(l.Picture, []byte("\x89PNG")) {
		t.Errorf("a good page: %s with %d bytes of picture", l.State, len(l.Picture))
	}
	if l := r.look(t.Context(), broken); l.State != page.Faulty || len(l.Network) != 1 {
		t.Errorf("a broken page: %+v", l.Verdict)
	}
}
