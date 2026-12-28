// Package dshtest is a stand-in for dsh. It speaks the real HTTP and WebSocket
// protocol and runs in the test process, without network, account, or Node.js.
//
// A scenario takes a few lines:
//
//	srv := dshtest.New(t)
//	srv.OnPrompt(func(turn *dshtest.Turn) {
//		turn.Say("好的，", "我来看看。")
//		if turn.Approval("write", `{"file_path":"/etc/hosts"}`, "needs full access") {
//			turn.Say("写好了。")
//		}
//	})
//	client, err := dsh.Start(ctx, srv.Config(whale))
//
// Sessions outlive the process: after Crash, start a new client with the same
// Config and open them again.
//
// Everything the server sends has the shape of a real dsh 0.3.0-rc.5 message.
// The recordings it was modeled on are in testdata, and Replay plays them back
// as they are. When dsh changes, record first and change the server after.
package dshtest

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/tools/toolname"
)

type obj = map[string]any

// Server plays dsh. It is a dsh.Launcher.
type Server struct {
	t testing.TB

	mu        sync.Mutex
	ids       int
	clock     int64
	version   string
	onPrompt  func(*Turn)
	proc      *proc
	starts    int
	sessions  map[string]*session
	prompts   []Prompt
	signedOut bool
	silent    bool
	unmoved   bool
	broken    map[string]string
	missing   []string
	extra     []string
	cut       map[[2]string]bool // whale and connector
	skills    map[string][]string
	stderr    []string
	drop      map[string]bool // methods whose answer gets lost once
	tape      *tape
	pictures  map[string][]byte // attachments, by id
	models    []Offered
}

// Offered is a model that the account of the server may use.
type Offered struct {
	dsh.Model
	Pictures bool // it takes some
}

// models are those a real account had on 2026-12-28.
func models() []Offered {
	efforts := []dsh.Effort{{ID: "off", Name: "Off"}, {ID: "low", Name: "Low"}, {ID: "high", Name: "High"}, {ID: "max", Name: "Max"}}
	return []Offered{
		{Model: dsh.Model{ID: "deepseek-flash", Name: "DeepSeek-V4.1-Flash", Efforts: efforts, DefaultEffort: "high"}, Pictures: true},
		{Model: dsh.Model{ID: "deepseek-v4-pro", Name: "DeepSeek-V4-Pro", Efforts: efforts, DefaultEffort: "high"}},
	}
}

// Offer changes what the account may use.
func (s *Server) Offer(all ...Offered) { s.with(func() { s.models = all }) }

func (s *Server) offered(model string) (Offered, bool) {
	i := slices.IndexFunc(s.models, func(m Offered) bool { return m.ID == model })
	if i < 0 {
		return Offered{}, false
	}
	return s.models[i], true
}

func (s *Server) catalog() obj {
	list := []obj{}
	for _, m := range s.models {
		row := obj{"id": m.ID, "name": m.Name}
		if len(m.Efforts) > 0 {
			efforts := []obj{}
			for _, e := range m.Efforts {
				efforts = append(efforts, obj{"id": e.ID, "name": e.Name})
			}
			row["reasoning"] = obj{"efforts": efforts, "defaultEffort": m.DefaultEffort}
		}
		list = append(list, row)
	}
	groups := []obj{}
	if len(list) > 0 {
		groups = append(groups, obj{"id": dsh.Provider, "name": "DeepSeek Account", "models": list})
	}
	return obj{"groups": groups, "failures": []obj{}}
}

// Prompt is one prompt the server received.
type Prompt struct {
	Session string
	ID      string
	Text    string
	Steer   bool
	Images  int
	Files   int
}

// Version is the dsh that is played.
const Version = "0.3.0-rc.5"

// New returns a server that answers every prompt with "好".
func New(t testing.TB) *Server {
	s := &Server{
		t: t, version: Version,
		sessions: map[string]*session{}, broken: map[string]string{}, cut: map[[2]string]bool{}, skills: map[string][]string{}, drop: map[string]bool{},
		models:   models(),
		onPrompt: func(t *Turn) { t.Say("好") },
	}
	t.Cleanup(func() {
		s.mu.Lock()
		p := s.proc
		s.mu.Unlock()
		if p != nil {
			p.exit(0)
		}
	})
	return s
}

// Config returns a complete config that starts this server. Whales without
// Persona or Permission get plain ones.
func (s *Server) Config(whales ...dsh.Whale) dsh.Config {
	s.t.Helper()
	dir, err := filepath.EvalSymlinks(s.t.TempDir())
	if err != nil {
		s.t.Fatal(err)
	}
	for i := range whales {
		w := &whales[i]
		if w.Persona == "" {
			w.Persona = "你是" + w.ID + "。"
		}
		if w.Permission == "" {
			w.Permission = dsh.WorkspaceWrite
		}
		if w.Home == "" {
			w.Home = filepath.Join(dir, "whales", w.ID)
		}
	}
	return dsh.Config{
		DataDir: filepath.Join(dir, "dsh"), RulesDir: filepath.Join(dir, "rules"),
		CredentialsFile: filepath.Join(dir, ".credentials.yaml"), Model: "deepseek-flash",
		Whales: whales, Launcher: s,
		Helper: &dsh.Helper{Path: filepath.Join(dir, "Helper.app", "Contents", "MacOS", "helper"), Harness: Version},
	}
}

// OnPrompt sets how the model answers from now on. The function runs once per
// turn. It is cut short when the turn is stopped or dsh crashes.
func (s *Server) OnPrompt(fn func(*Turn)) { s.with(func() { s.onPrompt = fn }) }

// SetVersion changes what dsh --version prints.
func (s *Server) SetVersion(v string) { s.with(func() { s.version = v }) }

// SignOut starts dsh without a login.
func (s *Server) SignOut() { s.with(func() { s.signedOut = true }) }

// StaySilent starts dsh without ever printing its address.
func (s *Server) StaySilent() { s.with(func() { s.silent = true }) }

// Warn makes dsh write lines to standard error when it starts.
func (s *Server) Warn(lines ...string) { s.with(func() { s.stderr = append(s.stderr, lines...) }) }

// BreakWhale makes a whale's preset fail, as an unreachable tool server does.
func (s *Server) BreakWhale(id, reason string) { s.with(func() { s.broken[id] = reason }) }

// CutConnector takes the tools of a connector away from a whale, as a server
// that does not start or is lost. RestoreConnector brings them back. The model
// notices with its next step.
func (s *Server) CutConnector(whale, name string) {
	s.with(func() { s.cut[[2]string{whale, name}] = true })
}

// RestoreConnector undoes CutConnector.
func (s *Server) RestoreConnector(whale, name string) {
	s.with(func() { delete(s.cut, [2]string{whale, name}) })
}

// SetSkills sets the skills dsh finds for a whale. It does not read SkillDirs.
func (s *Server) SetSkills(whale string, names ...string) {
	s.with(func() { s.skills[whale] = names })
}

// HideTool and AddTool change the tools the model is shown.
func (s *Server) HideTool(name string) { s.with(func() { s.missing = append(s.missing, name) }) }

// AddTool shows the model a tool that was not asked for.
func (s *Server) AddTool(name string) { s.with(func() { s.extra = append(s.extra, name) }) }

// Prompts returns the prompts received so far.
func (s *Server) Prompts() []Prompt {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.prompts)
}

// Starts counts how often dsh was started.
func (s *Server) Starts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.starts
}

// Permission returns the level a session has now.
func (s *Server) Permission(sessionID string) dsh.Permission {
	s.mu.Lock()
	defer s.mu.Unlock()
	return dsh.Permission(s.sessions[sessionID].permission)
}

// Model returns the model and the effort a session goes on with. The effort is
// empty while nobody chose one.
func (s *Server) Model(sessionID string) (model, effort string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.sessions[sessionID]
	return x.model, x.effort
}

// Running reports whether a session is in a turn or has a command running.
func (s *Server) Running(sessionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.sessions[sessionID]
	return x.turn != nil || slices.ContainsFunc(x.jobs, func(j *job) bool { return j.status == "running" })
}

// Waiting returns the ID of the approval or question a session waits on, or "".
func (s *Server) Waiting(sessionID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := s.sessions[sessionID].ask; a != nil {
		return a.id
	}
	return ""
}

// Disconnect cuts every connection. dsh itself goes on.
func (s *Server) Disconnect() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.proc != nil {
		s.proc.dropConns()
	}
}

// LoseAnswer cuts the connection once, after dsh has carried out a request to
// method and before the answer gets back.
func (s *Server) LoseAnswer(method string) { s.with(func() { s.drop[method] = true }) }

// Crash kills dsh with SIGKILL.
func (s *Server) Crash() {
	s.mu.Lock()
	p := s.proc
	s.mu.Unlock()
	if p == nil {
		s.t.Error("dshtest: Crash without a running dsh")
		return
	}
	p.exit(killed)
}

func (s *Server) with(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn()
}

func (s *Server) newID(prefix string) string {
	s.ids++
	return fmt.Sprintf("%s-%d", prefix, s.ids)
}

// now is the time, but never the same twice.
func (s *Server) now() int64 {
	s.clock = max(s.clock+1, time.Now().UnixMilli())
	return s.clock
}

func (s *Server) lastTime() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clock
}

// Version implements dsh.Launcher.
func (s *Server) Version(context.Context, dsh.Config) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.version, nil
}

// noticeAfter is how long it takes to see a new patch file. The real dsh takes
// 2 to 4 seconds.
const noticeAfter = 50 * time.Millisecond

// Configure implements dsh.Launcher. The dsh that runs takes up the whales that
// are new, leaves the others alone, and does not say a word about a patch it
// cannot read.
func (s *Server) Configure(patchFile string, patch []byte) error {
	if err := os.WriteFile(patchFile, patch, 0o600); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.proc
	if p == nil || s.unmoved {
		return nil
	}
	time.AfterFunc(noticeAfter, func() {
		now := &proc{}
		if now.readPatch(patch) != nil {
			return
		}
		s.with(func() { p.presets = now.presets })
	})
	return nil
}

// StayUnmoved has dsh overlook every change of its patch file while it runs.
func (s *Server) StayUnmoved() { s.with(func() { s.unmoved = true }) }

// Launch implements dsh.Launcher. Like dsh it takes what it does from the
// patch file.
func (s *Server) Launch(_ context.Context, _ dsh.Config, patchFile string) (dsh.Process, error) {
	data, err := os.ReadFile(patchFile)
	if err != nil {
		return nil, err
	}
	p := &proc{s: s, token: rand.Text(), cookies: map[string]bool{}, conns: map[*conn]bool{}, done: make(chan struct{})}
	if err := p.readPatch(data); err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	// Entries of the run before are older than this one, as with the real dsh.
	time.Sleep(time.Until(time.UnixMilli(s.lastTime() + 1)))
	p.http = &http.Server{Handler: p}
	go p.http.Serve(ln)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.proc != nil {
		return nil, fmt.Errorf("dshtest: dsh is already running")
	}
	s.proc = p
	s.starts++
	for _, sess := range s.sessions {
		sess.live, sess.header, sess.loaded, sess.lent = false, nil, nil, nil
	}
	var out, errOut bytes.Buffer
	for _, line := range s.stderr {
		fmt.Fprintln(&errOut, line)
	}
	if !s.silent {
		fmt.Fprintf(&out, "dsh web: http://%s/?token=%s\n", ln.Addr(), p.token)
	}
	p.stdout, p.stderr = &output{first: &out, done: p.done}, &output{first: &errOut, done: p.done}
	return p, nil
}

// output is a pipe that stays open until the process ends.
type output struct {
	first io.Reader
	done  chan struct{}
}

func (o *output) Read(b []byte) (int, error) {
	if n, _ := o.first.Read(b); n > 0 {
		return n, nil
	}
	<-o.done
	return 0, io.EOF
}

// proc is one run of dsh.
type proc struct {
	s              *Server
	http           *http.Server
	token          string
	stdout, stderr io.Reader
	presets        []preset
	model          string // that a new session begins with
	upload         bool
	asks           bool // our own part is in, that asks before a call controls the computer

	// guarded by Server.mu
	cookies map[string]bool
	conns   map[*conn]bool

	once sync.Once
	done chan struct{}
	code int
}

type preset struct {
	id         string
	tools      []string
	loadable   []string // shown once the model has loaded them
	connectors []string
}

func (p *proc) Stdout() io.Reader              { return p.stdout }
func (p *proc) Stderr() io.Reader              { return p.stderr }
func (p *proc) Track()                         {}
func (p *proc) Done() <-chan struct{}          { return p.done }
func (p *proc) ExitCode() int                  { return p.code }
func (p *proc) Stop(ctx context.Context) error { p.exit(0); return nil }

func (p *proc) exit(code int) {
	p.once.Do(func() {
		s := p.s
		s.mu.Lock()
		p.code = code
		if s.proc == p {
			s.proc = nil
		}
		for _, sess := range s.sessions {
			if code == killed {
				sess.loseTail()
			}
			sess.interrupt()
		}
		p.dropConns()
		s.mu.Unlock()
		p.http.Close()
		close(p.done)
	})
}

func (p *proc) dropConns() {
	for c := range p.conns {
		c.ws.CloseNow()
		delete(p.conns, c)
		delete(p.cookies, c.cookie)
	}
}

// readPatch derives each preset's tools the way dsh does: from the parts it
// installs, cut down to the allow list.
func (p *proc) readPatch(data []byte) error {
	type row struct {
		ID       string
		Disabled bool
		Config   json.RawMessage
		Insert   []struct {
			ID     string
			Name   string
			Config struct {
				ID      string
				Plugins []struct {
					ID, Name string
					Config   json.RawMessage
				}
			}
		}
	}
	var rows []row
	if err := json.Unmarshal(data, &rows); err != nil {
		return err
	}
	p.upload = true
	var allow struct{ Allow []string }
	computer := true
	for _, r := range rows {
		switch r.ID {
		case "cua-runtime":
			computer = !r.Disabled
		case "session-log-deepseek":
			var c struct{ Enabled bool }
			if err := json.Unmarshal(r.Config, &c); err != nil {
				return err
			}
			p.upload = c.Enabled
		case "tool-registry-native":
			if err := json.Unmarshal(r.Config, &allow); err != nil {
				return err
			}
		}
	}
	for _, r := range rows {
		if r.ID == "agent-default-model" {
			var with struct{ Model string }
			if err := json.Unmarshal(r.Config, &with); err != nil {
				return err
			}
			p.model = with.Model
		}
		for _, in := range r.Insert {
			if in.ID == "mywhale-computer" {
				if _, err := os.Stat(in.Name); err != nil {
					return err
				}
				p.asks = true
			}
			if in.Name != "@deepseek-ai/dsh-agent-preset" {
				continue // a part for the whole process
			}
			pr := preset{id: in.Config.ID}
			allowed := allow.Allow
			var has, kit []string
			if computer {
				has = append(has, "cua_run_code")
			}
			for _, part := range in.Config.Plugins {
				var on map[string]any
				if len(part.Config) > 0 && part.ID != "compaction" {
					if err := json.Unmarshal(part.Config, &on); err != nil {
						return err
					}
				}
				if part.Name == "@deepseek-ai/dsh-mcp-client" {
					server := on["serverName"].(string)
					if !toolname.Reserved(server) {
						pr.connectors = append(pr.connectors, server)
					}
					onDemand := on["toolLoading"] == "on-demand"
					for _, name := range allow.Allow {
						switch {
						case !strings.HasPrefix(name, toolname.In(server, "")):
						case onDemand && name != toolname.In(server, toolname.Load):
							kit = append(kit, name)
						default:
							has = append(has, name)
						}
					}
				}
				switch part.ID {
				case "tool-registry-native":
					var own struct{ Allow []string }
					if err := json.Unmarshal(part.Config, &own); err != nil {
						return err
					}
					allowed = own.Allow
				case "tool-skill":
					has = append(has, "skill")
				case "tool-bash":
					has = append(has, "bash")
				case "tool-fs":
					for key, name := range map[string]string{"read": "read", "readImage": "read_image", "write": "write", "edit": "edit", "applyPatch": "apply_patch"} {
						if on[key] == true {
							has = append(has, name)
						}
					}
				case "tool-fs-search":
					has = append(has, "glob", "grep")
				case "tool-jobs":
					has = append(has, "job_list", "job_output", "job_kill")
				case "tool-ask-user":
					has = append(has, "ask_user_question")
				case "tool-web":
					if on["search"] == true {
						has = append(has, "web_search")
					}
					if on["fetch"] == true {
						has = append(has, "web_fetch")
					}
				}
			}
			for _, name := range has {
				if slices.Contains(allow.Allow, name) && slices.Contains(allowed, name) {
					pr.tools = append(pr.tools, name)
				}
			}
			for _, name := range kit {
				if slices.Contains(allowed, name) {
					pr.loadable = append(pr.loadable, name)
				}
			}
			slices.Sort(pr.tools)
			p.presets = append(p.presets, pr)
		}
	}
	return nil
}

func (p *proc) preset(id string) *preset {
	for i := range p.presets {
		if p.presets[i].id == id {
			return &p.presets[i]
		}
	}
	return nil
}

// conn is one WebSocket. Writes go through a queue, so that nobody waits for a
// slow client while holding Server.mu.
type conn struct {
	p        *proc
	ws       *websocket.Conn
	cookie   string
	clientID string
	streams  map[string]stream

	mu   sync.Mutex
	wake *sync.Cond
	out  [][]byte
	dead bool
}

type stream struct{ endpoint, session string }

func (c *conn) send(m any) {
	data, err := json.Marshal(m)
	if err != nil {
		panic(err)
	}
	c.mu.Lock()
	c.out = append(c.out, data)
	c.mu.Unlock()
	c.wake.Signal()
}

func (c *conn) item(streamID string, value any) {
	c.send(obj{"type": "item", "streamId": streamID, "value": value})
}

func (c *conn) writeAll() {
	for {
		c.mu.Lock()
		for len(c.out) == 0 && !c.dead {
			c.wake.Wait()
		}
		batch := c.out
		c.out = nil
		dead := c.dead
		c.mu.Unlock()
		for _, data := range batch {
			if c.ws.Write(context.Background(), websocket.MessageText, data) != nil {
				return
			}
		}
		if dead {
			return
		}
	}
}

func (p *proc) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s := p.s
	if r.URL.Path == "/connect" {
		if r.URL.Query().Get("token") != p.token || r.URL.Query().Get("interactions") != "answer" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		value := rand.Text()
		s.with(func() { p.cookies[value] = true })
		http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: value, Path: "/", HttpOnly: true})
		w.Header().Set("Location", "./api/remote.mux")
		w.WriteHeader(http.StatusFound)
		return
	}
	cookie, err := r.Cookie("dsh-auth-test")
	valid := false
	if err == nil {
		s.with(func() { valid = p.cookies[cookie.Value] })
	}
	if !valid {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.URL.Path == "/api/remote.mux" {
		p.serveSocket(w, r, cookie.Value)
		return
	}
	var m struct {
		RPCID   string `json:"rpcId"`
		Method  string `json:"method"`
		Payload struct {
			Args json.RawMessage `json:"args"`
		} `json:"payload"`
	}
	body, err := io.ReadAll(r.Body)
	if err != nil || json.Unmarshal(body, &m) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	value, fail := p.call(m.Method, m.Payload.Args)
	if fail != nil && fail.Code == "404" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	lost := false
	s.with(func() {
		if lost = s.drop[m.Method]; lost {
			delete(s.drop, m.Method)
			p.dropConns()
		}
	})
	if lost {
		panic(http.ErrAbortHandler)
	}
	result := obj{"ok": true}
	if fail != nil {
		result = obj{"ok": false, "error": fail}
	} else if value != nil {
		result["value"] = value
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(obj{"type": "server-response", "rpcId": m.RPCID, "result": result})
}

type failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details obj    `json:"details"`
}

func (p *proc) serveSocket(w http.ResponseWriter, r *http.Request, cookie string) {
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(-1)
	s := p.s
	c := &conn{p: p, ws: ws, cookie: cookie, streams: map[string]stream{}}
	c.wake = sync.NewCond(&c.mu)
	s.with(func() {
		c.clientID = s.newID("client")
		p.conns[c] = true
	})
	go c.writeAll()
	defer func() {
		ws.CloseNow()
		s.with(func() {
			delete(p.conns, c)
			delete(p.cookies, cookie)
		})
		c.mu.Lock()
		c.dead = true
		c.mu.Unlock()
		c.wake.Signal()
	}()
	for {
		_, data, err := ws.Read(context.Background())
		if err != nil {
			return
		}
		var m struct {
			Type     string
			StreamID string `json:"streamId"`
			Endpoint string
			Payload  struct{ Args json.RawMessage }
		}
		if json.Unmarshal(data, &m) != nil {
			return
		}
		s.mu.Lock()
		if m.Type == "cancel" {
			delete(c.streams, m.StreamID)
		} else {
			p.open(c, m.StreamID, m.Endpoint, m.Payload.Args)
		}
		s.mu.Unlock()
	}
}

// open starts a stream. The caller holds Server.mu.
func (p *proc) open(c *conn, id, endpoint string, args json.RawMessage) {
	s := p.s
	if s.tape != nil {
		c.streams[id] = stream{endpoint: endpoint}
		s.tape.opened(c, id, endpoint)
		return
	}
	var a struct {
		Request struct {
			SessionID string `json:"sessionId"`
			Activate  bool
			Address   struct {
				SessionID string `json:"sessionId"`
			}
		}
	}
	json.Unmarshal(args, &a)
	fail := func(f *failure) { c.send(obj{"type": "error", "streamId": id, "error": f}) }
	switch endpoint {
	case "$events":
		c.streams[id] = stream{endpoint: endpoint}
		c.item(id, obj{"type": "ready", "clientId": c.clientID, "host": obj{"home": "/home"}})
		for _, sess := range s.sessions {
			if sess.ask != nil {
				c.item(id, sess.ask.frame)
			}
		}
	case "session/follow":
		sess := s.sessions[a.Request.Address.SessionID]
		if sess == nil {
			fail(notFound(a.Request.Address.SessionID))
			return
		}
		c.streams[id] = stream{endpoint: endpoint, session: sess.id}
		c.item(id, sess.snapshot())
		if a.Request.Activate {
			sess.activate()
		}
	case "job/list":
		c.streams[id] = stream{endpoint: endpoint, session: a.Request.SessionID}
		var jobs []*job
		if sess := s.sessions[a.Request.SessionID]; sess != nil {
			jobs = sess.jobs
		}
		c.item(id, jobRows(jobs))
	default:
		fail(&failure{Code: "gateway/invocation-unavailable", Message: endpoint + ": no active Remote method exports this endpoint", Details: obj{"endpoint": endpoint}})
	}
}

func notFound(id string) *failure {
	return &failure{Code: "session/not-found", Message: fmt.Sprintf("session %q not found", id), Details: obj{"sessionId": id}}
}

// tell sends a value to every stream of an endpoint, for one session or, with
// an empty id, for all. The caller holds Server.mu.
func (s *Server) tell(endpoint, session string, value any) {
	if s.proc == nil {
		return
	}
	for c := range s.proc.conns {
		for _, id := range slices.Sorted(maps.Keys(c.streams)) {
			if st := c.streams[id]; st.endpoint == endpoint && st.session == session {
				c.item(id, value)
			}
		}
	}
}

func (p *proc) call(method string, args json.RawMessage) (any, *failure) {
	s := p.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tape != nil {
		return s.tape.called(method, args)
	}
	var a struct {
		AgentID  string `json:"agentId"`
		Line     string
		EventID  string `json:"eventId"`
		ClientID string `json:"clientId"`
		Outcome  json.RawMessage
		Request  struct {
			SessionID   string `json:"sessionId"`
			Cwd         string
			AgentPreset string `json:"agentPreset"`
			Preset      string
			RequestID   string `json:"requestId"`
			Mode        string
			Content     []json.RawMessage
			JobID       string `json:"jobId"`
			ItemID      string `json:"itemId"`
			Model       string
			Effort      string `json:"reasoningEffort"`
			Attachment  struct {
				ID string `json:"attachmentId"`
			}
			BeforeSeq   *int `json:"beforeSeq"`
			MaxMessages int  `json:"maxMessages"`
			Address     struct {
				SessionID string `json:"sessionId"`
			}
		}
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, &failure{Code: "gateway/bad-request", Message: err.Error(), Details: obj{}}
	}
	req := a.Request
	id := req.SessionID + req.Address.SessionID + a.AgentID
	sess := s.sessions[id]
	switch method {
	case "models/catalog":
		return s.catalog(), nil
	case "agentPresets/list":
		list := []obj{}
		for i, pr := range p.presets {
			row := obj{"id": pr.id, "order": i, "isDefault": i == 0}
			if why := s.broken[pr.id]; why != "" {
				row["broken"] = why
			}
			list = append(list, row)
		}
		return obj{"presets": list}, nil
	case "account/getState":
		status := "credential-stored"
		if s.signedOut {
			status = "signed-out"
		}
		return obj{"status": status, "attempt": nil, "links": obj{}}, nil
	case "session/create":
		pr := p.preset(req.AgentPreset)
		if pr == nil {
			return nil, &failure{Code: "agent-preset/not-found", Message: "Unknown agent preset: " + req.AgentPreset, Details: obj{}}
		}
		if why := s.broken[pr.id]; why != "" {
			return nil, &failure{Code: "agent-preset/invalid", Message: why, Details: obj{"agentPreset": pr.id, "reason": why}}
		}
		sess := &session{s: s, id: s.newID("session"), cwd: req.Cwd, preset: pr.id, live: true, model: p.model, seen: map[string]bool{}}
		s.sessions[sess.id] = sess
		sess.setPermission("read-only")
		return obj{"sessionId": sess.id, "agentPreset": pr.id}, nil
	case "$events/result":
		for _, sess := range s.sessions {
			if sess.ask != nil && sess.ask.id == a.EventID && p.knows(a.ClientID) {
				sess.ask.answer <- a.Outcome
				sess.ask = nil
			}
		}
		// dsh says ok to answers it ignores, too.
		return nil, nil
	}
	if sess == nil {
		if !slices.Contains([]string{
			"session/prompt", "session/cancel", "session/state", "session/events", "session/updateQueue",
			"skills/list", "permissionPresets/set", "session/selectModel", "commands/execute", "job/kill", "fileUploads/upload",
		}, method) {
			return nil, &failure{Code: "404"}
		}
		return nil, notFound(id)
	}
	switch method {
	case "session/attachment":
		data, ok := s.pictures[req.Attachment.ID]
		if !ok {
			return nil, &failure{Code: "session/attachment-invalid", Message: "attachment not found", Details: obj{}}
		}
		return obj{"attachment": obj{"attachmentId": req.Attachment.ID}, "data": data}, nil
	case "session/prompt":
		sess.activate()
		return obj{"accepted": true}, sess.prompt(req.RequestID, req.Content, req.Mode == "steer")
	case "session/cancel":
		if !sess.live {
			return nil, notFound(id)
		}
		sess.cancel()
		return obj{"accepted": true}, nil
	case "session/state":
		queue := []obj{}
		for _, q := range sess.queue {
			queue = append(queue, q.wire("queued"))
		}
		for _, q := range sess.steered {
			queue = append(queue, q.wire("steering"))
		}
		return obj{"cursor": len(sess.log) - 1, "active": sess.live, "running": sess.turn != nil, "queue": queue, "pendingInput": []string{}}, nil
	case "session/events":
		end := len(sess.log)
		if req.BeforeSeq != nil {
			end = min(end, *req.BeforeSeq)
		}
		return obj{"cursor": len(sess.log) - 1, "records": records(sess.log[sess.pageStart(end, req.MaxMessages):end]), "hasMore": sess.pageStart(end, req.MaxMessages) > 0}, nil
	case "skills/list":
		rows := []obj{}
		for _, name := range s.skills[sess.preset] {
			rows = append(rows, obj{"name": name, "description": name, "modelInvocable": true})
		}
		return obj{"skills": rows}, nil
	case "session/updateQueue":
		if !sess.withdraw(req.ItemID) {
			return nil, &failure{Code: "session/queue-item-not-found", Message: "queued item is no longer pending", Details: obj{}}
		}
		return obj{"accepted": true}, nil
	case "permissionPresets/set":
		if !sess.live {
			return nil, &failure{Code: "gateway/bad-request", Message: fmt.Sprintf("permission: no live session %q", id), Details: obj{}}
		}
		sess.setPermission(req.Preset)
		return obj{"currentValue": sess.permission}, nil
	case "session/selectModel":
		sess.activate()
		m, ok := s.offered(req.Model)
		if !ok || req.Effort != "" && !slices.ContainsFunc(m.Efforts, func(e dsh.Effort) bool { return e.ID == req.Effort }) {
			return nil, &failure{Code: "session/model-unavailable", Message: "Select an available model before sending a message.", Details: obj{"provider": dsh.Provider, "model": req.Model}}
		}
		sess.model, sess.effort = req.Model, req.Effort
		selected := obj{"provider": dsh.Provider, "model": req.Model}
		if req.Effort != "" {
			selected["reasoningEffort"] = req.Effort
		}
		return obj{"selected": selected}, nil
	case "commands/execute":
		sess.activate()
		return sess.command(a.Line)
	case "job/kill":
		for _, j := range sess.jobs {
			if j.id == req.JobID {
				if j.status != "running" {
					return obj{"outcome": "already-finished"}, nil
				}
				if j.stubborn {
					return obj{"outcome": "requested"}, nil
				}
				sess.settle(j, "killed", "signal: SIGTERM; cancelled by the user")
				return obj{"outcome": "requested"}, nil
			}
		}
		return nil, &failure{Code: "job/not-found", Message: "JobError: unknown job " + req.JobID, Details: obj{}}
	case "fileUploads/upload":
		sess.files++
		return obj{"receiptId": s.newID("receipt"), "file": obj{}}, nil
	}
	return nil, &failure{Code: "404"}
}

func (p *proc) knows(clientID string) bool {
	for c := range p.conns {
		if c.clientID == clientID {
			return true
		}
	}
	return false
}

// waitFor keeps a test from hanging when a scenario never gets its answer.
const waitFor = 30 * time.Second
