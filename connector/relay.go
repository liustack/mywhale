package connector

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Call is one that a whale wants to make and the user has to agree to.
type Call struct {
	WhaleID   int64
	Connector Connector
	Tool      string          // the server's name for it
	Args      json.RawMessage // just as they will be passed on
	// Page is what it is about when it is one of the browser, nil otherwise. With
	// a Step nil means that the user has done it.
	Page *Page
	// Shot is a picture of the page, a JPEG, for the user only. Nil when there is
	// none.
	Shot []byte
	// Seat is the same for every question about one call, nil when there is only
	// one. Whoever asks keeps there what they found out about it.
	Seat *Seat
}

// Seat is for whoever asks.
type Seat struct{ Value any }

// RelayConfig is what a Relay works with. All but CallLimit must be set, and Hold
// only when somebody looks.
type RelayConfig struct {
	Store *Store
	// Dir is the folder the connectors may use for a whale. Each has one of its
	// own in there.
	Dir func(whaleID int64) string
	// Ask asks the user about a call and waits for the answer. The call is only
	// made when it gives nil. The model reads any error.
	Ask func(context.Context, Call) error
	// Hold notes a call of a whale that only looks, which is not made. asks says
	// that the user would have been asked about it. The model reads any error.
	Hold func(ctx context.Context, c Call, asks bool) error
	// Agreed says whether the user has said yes to an ActSite already, for what the
	// whale is at. It is asked about nothing else, and does not ask the user.
	// Without it they are asked each time.
	Agreed func(context.Context, Call) bool
	// Moved tells that Browser says something else of a whale now. Optional.
	Moved func(whaleID int64)
	// CallLimit is how long a call may take, 2 minutes when zero.
	CallLimit time.Duration
}

// Relay stands between dsh and the connectors: dsh only knows the Relay, which
// makes the calls. So the keys never get to dsh, what the user switches off is off
// with the next call, and a tool that is to be asked about is not called without
// a yes.
//
// A connector is started or reached when it is first needed, once for each
// whale, and all that the whale does at the same time shares it. When it ends
// the next call starts it anew. No call is made twice.
type Relay struct {
	cfg     RelayConfig
	handler http.Handler
	ctx     context.Context
	cancel  context.CancelFunc
	running sync.WaitGroup

	mu    sync.Mutex
	lines map[route]*line
	laps  map[int64]*lap // by whale, see Browser
}

// route is where a request leads: a connector as it was when dsh was told of
// it, for a whale.
type route struct{ whale, connector, revision int64 }

const relayPath = "/connectors/"

func (r route) String() string { return fmt.Sprintf("%s%d/%d", relayPath, r.connector, r.revision) }

func routeOf(path string, whaleID int64) (route, bool) {
	rest, ok := strings.CutPrefix(path, relayPath)
	id, revision, both := strings.Cut(rest, "/")
	r := route{whale: whaleID}
	var err1, err2 error
	r.connector, err1 = strconv.ParseInt(id, 10, 64)
	r.revision, err2 = strconv.ParseInt(revision, 10, 64)
	return r, ok && both && err1 == nil && err2 == nil
}

// line is an open connection to a connector.
type line struct {
	up      chan struct{} // closed once it is connected, or will not be
	over    chan struct{} // closed when nothing of it is left
	hangUp  context.CancelFunc
	session *mcp.ClientSession
	secrets map[string]string
	err     error
}

type routeKey struct{}

// caller is where a request leads and whether whoever makes it only looks. Both
// kinds share a line.
type caller struct {
	route
	look bool
}

// NewRelay makes a Relay. Close ends it.
func NewRelay(cfg RelayConfig) *Relay {
	if cfg.CallLimit == 0 {
		cfg.CallLimit = 2 * time.Minute
	}
	r := &Relay{cfg: cfg, lines: map[route]*line{}, laps: map[int64]*lap{}}
	r.ctx, r.cancel = context.WithCancel(context.Background())
	r.handler = mcp.NewStreamableHTTPHandler(func(req *http.Request) *mcp.Server {
		return r.server(req.Context().Value(routeKey{}).(caller))
	}, &mcp.StreamableHTTPOptions{
		// The answer is a stream, which is kept alive for as long as a call
		// takes. A call dsh gives up ends here as well.
		Stateless: true, PropagateRequestCancellation: true,
	})
	if b := cfg.Store.cfg.Browser; b != nil {
		b.Closed(r.shut)
	}
	return r
}

// Serve answers a request of a whale, whose token was looked at before. With look
// only calls go through that the connector says change nothing and that the user
// need not be asked about. The others are held.
func (r *Relay) Serve(w http.ResponseWriter, req *http.Request, whaleID int64, look bool) {
	to, ok := routeOf(req.URL.Path, whaleID)
	if !ok {
		http.NotFound(w, req)
		return
	}
	r.handler.ServeHTTP(w, req.WithContext(context.WithValue(req.Context(), routeKey{}, caller{to, look})))
}

// HangUp ends every connection and waits until the programs are gone. The next
// call starts them anew. Call it when dsh is gone or about to start.
func (r *Relay) HangUp() {
	r.mu.Lock()
	var all []*line
	for _, l := range r.lines {
		all = append(all, l)
	}
	r.mu.Unlock()
	for _, l := range all {
		l.hangUp()
	}
	for _, l := range all {
		<-l.over
	}
}

// Close is HangUp for good.
func (r *Relay) Close() {
	r.mu.Lock()
	r.cancel()
	r.mu.Unlock()
	r.running.Wait()
}

// server speaks for one connector. The tools and the calls are taken over from
// what is behind it.
func (r *Relay) server(from caller) *mcp.Server {
	to := from.route
	s := mcp.NewServer(&mcp.Implementation{Name: "mywhale-relay", Version: "1"}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	s.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "tools/call" {
				return r.call(ctx, from, req.GetParams().(*mcp.CallToolParamsRaw))
			}
			res, err := next(ctx, method, req)
			if err != nil {
				return res, err
			}
			switch res := res.(type) {
			case *mcp.InitializeResult:
				res.Instructions, err = r.instructions(ctx, to)
			case *mcp.DiscoverResult:
				res.Instructions, err = r.instructions(ctx, to)
			case *mcp.ListToolsResult:
				res.Tools, err = r.tools(ctx, to)
			}
			return res, err
		}
	})
	return s
}

func (r *Relay) instructions(ctx context.Context, to route) (string, error) {
	_, l, err := r.reach(ctx, to)
	if err != nil {
		return "", err
	}
	return l.session.InitializeResult().Instructions, nil
}

// tools gives those the user has seen and lets whales use.
func (r *Relay) tools(ctx context.Context, to route) ([]*mcp.Tool, error) {
	c, l, err := r.reach(ctx, to)
	if err != nil {
		return nil, err
	}
	out := []*mcp.Tool{}
	for t, err := range l.session.Tools(ctx, nil) {
		if err != nil {
			return nil, errors.New(hide(err.Error(), l.secrets))
		}
		if have := c.tool(t.Name); have == nil || have.Tier == Off {
			continue
		}
		if line, ok := whenToUse[t.Name]; ok && c.Builtin == browserKey {
			worded := *t
			worded.Description = line + "\n" + t.Description
			t = &worded
		}
		out = append(out, t)
	}
	if c.Builtin == browserKey {
		out = append(out, handOver)
	}
	return out, nil
}

// refusal is an answer the model gets to read.
func refusal(format string, args ...any) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf(format, args...)}}}
}

var errOff = errors.New("The user has switched this tool off. Go on without it.")

// notDone answers a call that was held.
const notDone = "Not done: this is a trial run, in which nothing is changed. The app has noted the call for the user. Go on as if it had worked, and do not try another way."

var errHeld = errors.New(notDone)

// passes says whether a whale that only looks may call a tool. What it does is
// the server's word, there is no other. The tools of the browser are held, all of
// them: the pages know who the user is, and to open one can set something off.
func passes(c Connector, t *Tool) bool {
	return t.ReadOnly && t.Tier == Direct && c.Builtin != browserKey
}

// admitLook is admit for a whale that only looks. Nothing is started for a call
// that is held, and what the user says in the meantime counts.
func (r *Relay) admitLook(ctx context.Context, to route, p *mcp.CallToolParamsRaw) (*line, error) {
	if err := r.lookAt(ctx, to, p); err != nil {
		return nil, err
	}
	_, l, err := r.reach(ctx, to)
	if err != nil {
		return nil, fmt.Errorf("The tool was not called: %w", err)
	}
	return l, r.lookAt(ctx, to, p)
}

// lookAt decides on a call of a whale that only looks. It is nil for one that may
// be made.
func (r *Relay) lookAt(ctx context.Context, to route, p *mcp.CallToolParamsRaw) error {
	c, _, err := r.cfg.Store.follow(ctx, to)
	if err != nil {
		return fmt.Errorf("The tool was not called: %w", err)
	}
	browser := c.Builtin == browserKey
	asks := browser && !slices.Contains(looks, p.Name)
	if t := c.tool(p.Name); !browser || p.Name != HandOver {
		if t == nil || t.Tier == Off {
			return errOff
		}
		if passes(c, t) {
			return nil
		}
		asks = asks || t.Tier == Ask
	}
	if err := r.cfg.Hold(ctx, Call{WhaleID: to.whale, Connector: c, Tool: p.Name, Args: arguments(p)}, asks); err != nil {
		return err
	}
	return errHeld
}

// admit finds out whether a call may be made, and over which connection. What
// the user says while it waits, for the connection or for the answer, counts.
func (r *Relay) admit(ctx context.Context, to route, p *mcp.CallToolParamsRaw) (*line, error) {
	for asked := false; ; asked = true {
		_, l, err := r.reach(ctx, to)
		if err != nil {
			return nil, fmt.Errorf("The tool was not called: %w", err)
		}
		c, _, err := r.cfg.Store.follow(ctx, to)
		if err != nil {
			return nil, fmt.Errorf("The tool was not called: %w", err)
		}
		t := c.tool(p.Name)
		switch {
		case t == nil || t.Tier == Off:
			return nil, errOff
		case t.Tier == Direct || asked:
			return l, nil
		}
		if err := r.cfg.Ask(ctx, Call{WhaleID: to.whale, Connector: c, Tool: p.Name, Args: arguments(p)}); err != nil {
			return nil, err
		}
	}
}

func (r *Relay) call(ctx context.Context, from caller, p *mcp.CallToolParamsRaw) (res *mcp.CallToolResult, err error) {
	to := from.route
	c, _, err := r.cfg.Store.follow(ctx, to)
	switch {
	case err != nil:
		err = fmt.Errorf("The tool was not called: %w", err)
	case from.look:
		var l *line
		if l, err = r.admitLook(ctx, to, p); err == nil {
			res, err = r.make(ctx, l, Call{Tool: p.Name, Args: arguments(p)})
		}
	case c.Builtin == browserKey:
		res, err = r.browse(ctx, to, c, p)
	default:
		var l *line
		if l, err = r.admit(ctx, to, p); err == nil {
			res, err = r.make(ctx, l, Call{Tool: p.Name, Args: arguments(p)})
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(err, errHeld) {
		// No error to the model: it is to go on.
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: notDone}}}, nil
	}
	if err != nil {
		return refusal("%v", err), nil
	}
	return res, nil
}

// make makes a call. An error is only that ctx has ended.
func (r *Relay) make(ctx context.Context, l *line, k Call) (*mcp.CallToolResult, error) {
	limited, cancel := context.WithTimeout(ctx, r.cfg.CallLimit)
	defer cancel()
	res, err := l.session.CallTool(limited, &mcp.CallToolParams{Name: k.Tool, Arguments: k.Args})
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case limited.Err() != nil:
		return refusal("No answer in %v. It may have been done all the same.", r.cfg.CallLimit), nil
	case err != nil:
		return refusal("%s", hide(err.Error(), l.secrets)), nil
	case res.NeedsInput():
		return refusal("The tool wants to ask something back, which it cannot do here."), nil
	}
	if res.IsError {
		for _, part := range res.Content {
			if text, ok := part.(*mcp.TextContent); ok {
				text.Text = hide(text.Text, l.secrets)
			}
		}
	}
	return res, nil
}

// arguments gives those of a call, which may leave them out.
func arguments(p *mcp.CallToolParamsRaw) json.RawMessage {
	if len(p.Arguments) == 0 {
		return json.RawMessage("{}")
	}
	return p.Arguments
}

// errNoRoute is for the model too.
var errNoRoute = errors.New("the user has switched this connector off or changed it")

// follow gives the connector at the end of a route, if the whale has it at this
// moment and it is still the one dsh was told of.
func (s *Store) follow(ctx context.Context, to route) (c Connector, vs []stored, err error) {
	err = s.read(ctx, func(tx *sql.Tx) error {
		cs, err := ofWhale(ctx, tx, to.whale)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(cs, func(c Connector) bool { return c.ID == to.connector && c.revision == to.revision && c.Ready() })
		if i < 0 {
			return errNoRoute
		}
		c = cs[i]
		vs, err = values(ctx, tx, c.ID)
		return err
	})
	return c, vs, err
}

// reach follows a route and gives the connection, which it makes if there is
// none.
func (r *Relay) reach(ctx context.Context, to route) (Connector, *line, error) {
	c, vs, err := r.cfg.Store.follow(ctx, to)
	if err != nil {
		return c, nil, err
	}
	r.mu.Lock()
	l := r.lines[to]
	if l == nil {
		if r.ctx.Err() != nil {
			r.mu.Unlock()
			return c, nil, errors.New("the app is closing")
		}
		var ctx context.Context
		l = &line{up: make(chan struct{}), over: make(chan struct{})}
		ctx, l.hangUp = context.WithCancel(r.ctx)
		r.lines[to] = l
		r.running.Go(func() { r.hold(ctx, to, l, c, vs) })
	}
	r.mu.Unlock()
	select {
	case <-l.up:
		return c, l, l.err
	case <-ctx.Done():
		return c, nil, ctx.Err()
	}
}

// hold makes a connection and stays with it until it ends.
func (r *Relay) hold(ctx context.Context, to route, l *line, c Connector, vs []stored) {
	defer close(l.over)
	defer l.hangUp()
	forget := func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.lines[to] == l {
			delete(r.lines, to)
		}
	}
	w, err := r.connect(ctx, to.whale, l, c, vs)
	if err != nil {
		l.err = errors.New(tidy(hide(err.Error(), l.secrets)))
		forget()
		close(l.up)
		return
	}
	l.session = w.ClientSession
	close(l.up)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		w.Wait() // how it ended shows in the calls
	}()
	select {
	case <-ctx.Done():
	case <-ended:
	}
	w.hangUp()
	forget()
	<-ended
}

func (r *Relay) connect(ctx context.Context, whaleID int64, l *line, c Connector, vs []stored) (w *wire, err error) {
	if l.secrets, err = r.cfg.Store.secretsOf(vs); err != nil {
		return nil, err
	}
	dir := filepath.Join(r.cfg.Dir(whaleID), c.Name)
	if c.Transport == Stdio {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	limited, cancel := context.WithTimeout(ctx, r.cfg.Store.cfg.CheckLimit)
	defer cancel()
	return r.cfg.Store.dial(limited, c, l.secrets, whaleID, dir)
}
