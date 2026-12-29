// Package tools serves what the app can do to the whales, as MCP tools on
// local HTTP. dsh is the client, one token per whale, and one more for a whale
// that only looks.
//
// The package only speaks the protocol and describes the tools: it knows the
// token, checks the arguments, hands the call to a Backend and turns the
// answer into short text. It keeps no data of its own.
//
// There are two servers behind one address and one token, see Set: what any turn
// may need is always there, and the rest is loaded by the model when it needs it.
//
// The server is the official Go SDK in stateless mode, which is what the
// SDK requires for protocol 2026-07-28 and which still serves older clients.
// So there is no HTTP session that could break when the app or dsh restarts,
// and also none whose end would tell us that a client is gone. See Connected.
package tools

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/tools/toolname"
)

// Set says which of our two servers a tool is on. To move a tool, change its Set
// where it is added.
type Set string

const (
	// Standing tools are in front of the model with every request. They are for
	// what any turn may need. A change of one, also in wording, gives every whale
	// a new session.
	Standing Set = toolname.Standing
	// OnDemand tools are for what is needed now and then. The model sees the name
	// and the first line of the description, and loads the rest itself. A change
	// of one reaches the whales with the next start of dsh, in the session they
	// have.
	OnDemand Set = toolname.Kit
)

// Sets are both of them.
var Sets = []Set{Standing, OnDemand}

// Whom is whom tools are for: the chat of a whale, or one of its long tasks.
// Each has both sets on addresses of its own, with rules of its own, and none of
// the tools that only the other one can use.
type Whom int

const (
	ForChat Whom = iota
	ForTask
)

// Everyone is both of them.
var Everyone = []Whom{ForChat, ForTask}

// route is one of our services: the tools of a set, for the chat or for a task.
type route struct {
	whom Whom
	set  Set
}

// paths are where the services are, below the address Start gives.
var paths = map[route]string{
	{ForChat, Standing}: "/mcp", {ForChat, OnDemand}: "/kit",
	{ForTask, Standing}: "/task", {ForTask, OnDemand}: "/task-kit",
}

// onlyIn are the tools that only the chat or only a task is given. A long task works from its brief
// and hands its result back: it sets nothing going and changes neither the whale
// nor what it remembers. The chat has nothing to report on or to close.
var onlyIn = map[string]Whom{
	"task_progress": ForTask, "task_finish": ForTask,
	"memory_write": ForChat, "memory_update": ForChat,
	"task_start": ForChat, "task_continue": ForChat, "task_stop": ForChat, "task_list": ForChat, "routine_list": ForChat,
	"stay_quiet": ForChat, "task_answer": ForChat, "follow_up": ForChat,
	"whale_take_on": ForChat, "whale_propose": ForChat,
	"routine_create": ForChat, "routine_propose": ForChat, "routine_update": ForChat, "routine_delete": ForChat, "routine_run_now": ForChat,
	"goal_reached": ForChat, "goal_stuck": ForChat, "goal_missed": ForChat,
}

// kindsOf are those a tool is given to.
func kindsOf(name string) []Whom {
	if k, ok := onlyIn[name]; ok {
		return []Whom{k}
	}
	return Everyone
}

// MaxFirstLine is how much of the first line of an OnDemand tool the model sees
// before it loads it, in characters.
const MaxFirstLine = 160

// URL is the address of the tools of a set for the chat or for a task, next to
// the one Start gives.
func URL(standing string, k Whom, set Set) string { return Root(standing) + paths[route{k, set}] }

// KitURL is the address of the OnDemand tools of the chat.
func KitURL(standing string) string { return URL(standing, ForChat, OnDemand) }

// Root is the address all services are below, of the address of any of them.
func Root(url string) string {
	for _, p := range paths {
		if root, ok := strings.CutSuffix(url, p); ok {
			return root
		}
	}
	return url
}

// Config is what a Server is made of.
type Config struct {
	Backend Backend
	// Log gets every internal error. The model only learns that there was one.
	Log func(error)
	// Location is the user's time zone, for dates read and shown. Nil means
	// the machine's.
	Location *time.Location
	// OnConnection hears when a whale's client has listed the tools of a set, and
	// when that stops being true, or the client it only looks with, which only
	// LookConnected tells apart. Calls come one at a time and in order. It may
	// call either but must not call Grant, Revoke, Disconnect or Close.
	OnConnection func(whaleID int64, set Set, connected bool)
	// Relay answers what whales ask below /connectors/, which is not about the
	// tools of the app. Nil means that there is nothing.
	// look says that the whale only looks: nothing may be changed for it.
	Relay func(w http.ResponseWriter, r *http.Request, whaleID int64, look bool)
}

// Server is both MCP services, with the same tokens and the same Backend. It is
// an http.Handler.
type Server struct {
	cfg      Config
	services map[route]*service

	// changing orders changes of state together with their notices, mu only
	// guards the maps so that OnConnection can ask Connected.
	changing  sync.Mutex
	mu        sync.Mutex
	holders   map[string]holder // by token
	connected map[link]bool
	http      *http.Server
}

// service is what one of our servers offers.
type service struct {
	mcp     *mcp.Server
	handler http.Handler
	defs    []*mcp.Tool
}

// holder is whom a token was given to: a whale, or the same one while it only
// looks.
type holder struct {
	whale int64
	look  bool
}

// link is somebody who may have listed the tools of a set.
type link struct {
	holder
	set Set
}

// New builds a server with every tool registered.
func New(cfg Config) *Server {
	if cfg.Location == nil {
		cfg.Location = time.Local
	}
	s := &Server{cfg: cfg, holders: map[string]holder{}, connected: map[link]bool{}, services: map[route]*service{
		// What is to be known of the OnDemand tools before they are loaded is with
		// the others, where it is part of the Fingerprint.
		{ForChat, Standing}: newService(Standing, instructions[ForChat]), {ForChat, OnDemand}: newService(OnDemand, ""),
		{ForTask, Standing}: newService(Standing, instructions[ForTask]), {ForTask, OnDemand}: newService(OnDemand, ""),
	}}
	s.addMemoryTools()
	s.addHistoryTools()
	s.addTaskTools()
	s.addRoutineTools()
	s.addWhaleTools()
	s.addGoalTools()
	s.addDeliveryTools()
	s.addTrashTools()
	s.addPageTools()
	s.addConnectTools()
	s.addLookTool()
	for r, v := range s.services {
		v.mcp.AddReceivingMiddleware(s.watchList(r.set))
	}
	return s
}

func newService(set Set, instructions string) *service {
	v := &service{mcp: mcp.NewServer(&mcp.Implementation{Name: string(set), Version: "1"}, &mcp.ServerOptions{
		Instructions: instructions,
		// The tools of a set never change while the app runs.
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})}
	v.handler = mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return v.mcp },
		&mcp.StreamableHTTPOptions{
			Stateless: true,
			// A tool that is loaded on demand may wait for the user, as trash_put
			// does. Its answer is a stream, which is kept alive for as long as that
			// takes, and a call dsh gives up ends here as well.
			JSONResponse: set == Standing, PropagateRequestCancellation: set == OnDemand,
		})
	return v
}

// Names lists the tools of a set, whomever they are for, in order.
func Names(set Set) []string {
	out := slices.Concat(For(ForChat, set), For(ForTask, set))
	slices.Sort(out)
	return slices.Compact(out)
}

// For lists the tools of a set that the chat or a task is given, in order.
func For(k Whom, set Set) []string {
	var out []string
	for _, d := range New(Config{Backend: struct{ Backend }{}}).services[route{k, set}].defs {
		out = append(out, d.Name)
	}
	slices.Sort(out)
	return out
}

// Fingerprint stands for all the model is told about the Standing tools, in
// the chat or in a task. It changes when one of them does, also in wording, and is the same on
// every machine. The OnDemand ones are left out, the list of them included: dsh
// tells an open session of a new list by itself.
func (s *Server) Fingerprint(k Whom) string {
	h := sha256.New()
	// Maps are written in the order of their keys.
	if err := json.NewEncoder(h).Encode([]any{instructions[k], s.services[route{k, Standing}].defs}); err != nil {
		panic(err) // the schemas are our own
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ServeHTTP answers 401 with nothing else to anyone without a live token.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	from, ok := s.holder(r.Header)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if s.cfg.Relay != nil && strings.HasPrefix(r.URL.Path, "/connectors/") {
		s.cfg.Relay(w, r, from.whale, from.look)
		return
	}
	at := route{ForChat, Standing}
	for r2, p := range paths {
		if r.URL.Path == p {
			at = r2
		}
	}
	s.services[at].handler.ServeHTTP(w, r)
}

// Start listens on a free loopback port and returns the URL to give to dsh
// for the Standing tools. See KitURL for the others.
func (s *Server) Start() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("tools: listen: %w", err)
	}
	hs := &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second}
	s.mu.Lock()
	s.http = hs
	s.mu.Unlock()
	go func() {
		if err := hs.Serve(l); !errors.Is(err, http.ErrServerClosed) {
			s.cfg.Log(fmt.Errorf("tools: serve: %w", err))
		}
	}()
	return "http://" + l.Addr().String() + paths[route{ForChat, Standing}], nil
}

// Close stops listening and marks every whale as disconnected.
func (s *Server) Close() error {
	s.mu.Lock()
	hs := s.http
	s.mu.Unlock()
	var err error
	if hs != nil {
		err = hs.Close()
	}
	s.changing.Lock()
	defer s.changing.Unlock()
	s.mu.Lock()
	gone := slices.Collect(maps.Keys(s.connected))
	clear(s.holders)
	s.mu.Unlock()
	slices.SortFunc(gone, func(a, b link) int { return cmp.Or(cmp.Compare(a.whale, b.whale), cmp.Compare(a.set, b.set)) })
	for _, l := range gone {
		s.setConnected(l, false)
	}
	return err
}

// Grant gives a whale a new token, which replaces any it had.
func (s *Server) Grant(whaleID int64) (token string) { return s.grant(holder{whale: whaleID}) }

// GrantLook gives a whale a token next to its own, with which it only looks. What
// changes something is not done for it, it is held, see Backend.Hold. The token
// decides that and not the model.
func (s *Server) GrantLook(whaleID int64) (token string) {
	return s.grant(holder{whale: whaleID, look: true})
}

func (s *Server) grant(to holder) (token string) {
	b := make([]byte, 32)
	rand.Read(b) // never fails
	token = hex.EncodeToString(b)
	s.changing.Lock()
	defer s.changing.Unlock()
	s.mu.Lock()
	s.drop(to)
	s.holders[token] = to
	s.mu.Unlock()
	s.hangUp(to)
	return token
}

// Revoke takes the tokens of a whale back, the one to look included.
func (s *Server) Revoke(whaleID int64) {
	s.changing.Lock()
	defer s.changing.Unlock()
	for _, h := range both(whaleID) {
		s.mu.Lock()
		s.drop(h)
		s.mu.Unlock()
		s.hangUp(h)
	}
}

// Disconnect forgets that the clients of a whale had listed the tools. The
// protocol keeps no connection open, so the engine, which owns the dsh process,
// says when that process is gone or about to restart. The tokens stay good.
func (s *Server) Disconnect(whaleID int64) {
	s.changing.Lock()
	defer s.changing.Unlock()
	for _, h := range both(whaleID) {
		s.hangUp(h)
	}
}

// both are a whale and the same one while it only looks.
func both(whaleID int64) []holder { return []holder{{whale: whaleID}, {whale: whaleID, look: true}} }

// Connected reports whether the whale's client has listed the tools of a set
// with its current token since the last Disconnect.
func (s *Server) Connected(whaleID int64, set Set) bool {
	return s.isConnected(link{holder{whale: whaleID}, set})
}

// LookConnected is Connected for the token of GrantLook.
func (s *Server) LookConnected(whaleID int64, set Set) bool {
	return s.isConnected(link{holder{whale: whaleID, look: true}, set})
}

func (s *Server) isConnected(l link) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connected[l]
}

// drop removes somebody's token, with mu held.
func (s *Server) drop(of holder) {
	maps.DeleteFunc(s.holders, func(_ string, h holder) bool { return h == of })
}

// hangUp is called with changing held.
func (s *Server) hangUp(h holder) {
	for _, set := range Sets {
		s.setConnected(link{h, set}, false)
	}
}

// setConnected is called with changing held.
func (s *Server) setConnected(l link, to bool) {
	s.mu.Lock()
	changed := s.connected[l] != to
	if to {
		s.connected[l] = true
	} else {
		delete(s.connected, l)
	}
	s.mu.Unlock()
	if changed && s.cfg.OnConnection != nil {
		s.cfg.OnConnection(l.whale, l.set, to)
	}
}

func (s *Server) holder(h http.Header) (holder, bool) {
	token, ok := strings.CutPrefix(h.Get("Authorization"), "Bearer ")
	if !ok {
		return holder{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	to, ok := s.holders[token]
	return to, ok
}

// watchList marks a whale connected once its client has the tools of a set, and
// keeps what is only for a look from the others.
func (s *Server) watchList(set Set) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			res, err := next(ctx, method, req)
			if err == nil && method == "tools/list" {
				s.changing.Lock()
				defer s.changing.Unlock()
				// Looked up under changing: the token may have just been revoked.
				from, ok := s.holder(req.GetExtra().Header)
				if ok {
					s.setConnected(link{from, set}, true)
				}
				if list := res.(*mcp.ListToolsResult); !from.look {
					list.Tools = slices.DeleteFunc(slices.Clone(list.Tools), func(t *mcp.Tool) bool { return t.Name == WouldDo })
				}
			}
			return res, err
		}
	}
}
