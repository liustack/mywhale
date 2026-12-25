// Package tools serves what the app can do to the whales, as MCP tools on
// local HTTP. dsh is the client, one token per whale.
//
// The package only speaks the protocol and describes the tools: it knows the
// token, checks the arguments, hands the call to a Backend and turns the
// answer into short text. It keeps no data of its own.
//
// The server is the official Go SDK in stateless mode, which is what the
// SDK requires for protocol 2026-07-28 and which still serves older clients.
// So there is no HTTP session that could break when the app or dsh restarts,
// and also none whose end would tell us that a client is gone. See Connected.
package tools

import (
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
)

// Config is what a Server is made of.
type Config struct {
	Backend Backend
	// Log gets every internal error. The model only learns that there was one.
	Log func(error)
	// Location is the user's time zone, for dates read and shown. Nil means
	// the machine's.
	Location *time.Location
	// OnConnection hears when a whale's client has listed the tools, and when
	// that stops being true. Calls come one at a time and in order. It may call
	// Connected but must not call Grant, Revoke, Disconnect or Close.
	OnConnection func(whaleID int64, connected bool)
	// Relay answers what whales ask below /connectors/, which is not about the
	// tools of the app. Nil means that there is nothing.
	Relay func(w http.ResponseWriter, r *http.Request, whaleID int64)
}

// Server is the MCP service. It is an http.Handler.
type Server struct {
	cfg     Config
	mcp     *mcp.Server
	handler http.Handler
	defs    []*mcp.Tool

	// changing orders changes of state together with their notices, mu only
	// guards the maps so that OnConnection can ask Connected.
	changing  sync.Mutex
	mu        sync.Mutex
	whales    map[string]int64 // token to whale
	connected map[int64]bool
	http      *http.Server
}

// New builds a server with every tool registered.
func New(cfg Config) *Server {
	if cfg.Location == nil {
		cfg.Location = time.Local
	}
	s := &Server{cfg: cfg, whales: map[string]int64{}, connected: map[int64]bool{}}
	s.mcp = mcp.NewServer(&mcp.Implementation{Name: "mywhale", Version: "1"}, &mcp.ServerOptions{
		Instructions: instructions,
		// The set of tools never changes while the app runs.
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	s.addMemoryTools()
	s.addHistoryTools()
	s.addTaskTools()
	s.addRoutineTools()
	s.addWhaleTools()
	s.addSkillTools()
	s.addDeliveryTools()
	s.mcp.AddReceivingMiddleware(s.watchList)
	s.handler = mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return s.mcp },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	return s
}

// Names lists the tools every server has, in order.
func Names() []string {
	var out []string
	for _, d := range New(Config{Backend: struct{ Backend }{}}).defs {
		out = append(out, d.Name)
	}
	slices.Sort(out)
	return out
}

// Fingerprint stands for all the model is told about the tools. It changes
// when one of them does, also in wording, and is the same on every machine.
func (s *Server) Fingerprint() string {
	h := sha256.New()
	// Maps are written in the order of their keys.
	if err := json.NewEncoder(h).Encode([]any{instructions, s.defs}); err != nil {
		panic(err) // the schemas are our own
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ServeHTTP answers 401 with nothing else to anyone without a live token.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id, ok := s.whale(r.Header)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if s.cfg.Relay != nil && strings.HasPrefix(r.URL.Path, "/connectors/") {
		s.cfg.Relay(w, r, id)
		return
	}
	s.handler.ServeHTTP(w, r)
}

// Start listens on a free loopback port and returns the URL to give to dsh.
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
	return "http://" + l.Addr().String() + "/mcp", nil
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
	gone := slices.Sorted(maps.Keys(s.connected))
	clear(s.whales)
	s.mu.Unlock()
	for _, id := range gone {
		s.setConnected(id, false)
	}
	return err
}

// Grant gives a whale a new token, which replaces any it had.
func (s *Server) Grant(whaleID int64) (token string) {
	b := make([]byte, 32)
	rand.Read(b) // never fails
	token = hex.EncodeToString(b)
	s.changing.Lock()
	defer s.changing.Unlock()
	s.mu.Lock()
	s.drop(whaleID)
	s.whales[token] = whaleID
	s.mu.Unlock()
	s.setConnected(whaleID, false)
	return token
}

// Revoke takes a whale's token back.
func (s *Server) Revoke(whaleID int64) {
	s.changing.Lock()
	defer s.changing.Unlock()
	s.mu.Lock()
	s.drop(whaleID)
	s.mu.Unlock()
	s.setConnected(whaleID, false)
}

// Disconnect forgets that a whale's client had listed the tools. The protocol
// keeps no connection open, so the engine, which owns the dsh process, says
// when that process is gone or about to restart. The token stays good.
func (s *Server) Disconnect(whaleID int64) {
	s.changing.Lock()
	defer s.changing.Unlock()
	s.setConnected(whaleID, false)
}

// Connected reports whether the whale's client has listed the tools with its
// current token since the last Disconnect.
func (s *Server) Connected(whaleID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connected[whaleID]
}

// drop removes a whale's token, with mu held.
func (s *Server) drop(whaleID int64) {
	maps.DeleteFunc(s.whales, func(_ string, id int64) bool { return id == whaleID })
}

// setConnected is called with changing held.
func (s *Server) setConnected(whaleID int64, to bool) {
	s.mu.Lock()
	changed := s.connected[whaleID] != to
	if to {
		s.connected[whaleID] = true
	} else {
		delete(s.connected, whaleID)
	}
	s.mu.Unlock()
	if changed && s.cfg.OnConnection != nil {
		s.cfg.OnConnection(whaleID, to)
	}
}

func (s *Server) whale(h http.Header) (int64, bool) {
	token, ok := strings.CutPrefix(h.Get("Authorization"), "Bearer ")
	if !ok {
		return 0, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.whales[token]
	return id, ok
}

// watchList marks a whale connected once its client has the list of tools.
func (s *Server) watchList(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		res, err := next(ctx, method, req)
		if err == nil && method == "tools/list" {
			s.changing.Lock()
			defer s.changing.Unlock()
			// Looked up under changing: the token may have just been revoked.
			if id, ok := s.whale(req.GetExtra().Header); ok {
				s.setConnected(id, true)
			}
		}
		return res, err
	}
}
