package dsh

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// supportedVersions were recorded and tested against. Extend it only after
// "make test-dsh" passes with the new version.
var supportedVersions = []string{"0.3.0-rc.5"}

const (
	// startLimit is needed because dsh can hang silently, for example when the
	// credentials file is readable by others.
	startLimit     = 30 * time.Second
	reconnectLimit = 30 * time.Second
	reconnectPause = 200 * time.Millisecond
	trackEvery     = 2 * time.Second
)

// Client drives one dsh process.
type Client struct {
	cfg     Config
	proc    Process
	address *url.URL
	stderr  *stderrLog
	started time.Time

	mu       sync.Mutex
	changed  chan struct{} // closed and replaced on every change below
	link     *link         // nil while reconnecting
	err      error
	sessions map[string]*Session
	requests map[string]*request
	expired  bool
	broken   map[string]error             // by whale
	checked  map[string]ConnectorsChecked // by session, the latest one

	failed   chan struct{} // closed with err
	done     chan struct{} // closed when the process is gone too
	trackNow chan struct{}
}

// Start runs dsh and checks it. A client that is returned has loaded every
// part, knows every whale and is signed in.
//
// A whale whose own tool server cannot be reached does not keep the others from
// starting. WhaleErr has the reason, and its sessions do not open.
//
// Canceling ctx stops only the start. Stop the client with Close.
func Start(ctx context.Context, cfg Config) (*Client, error) {
	patch, err := cfg.Patch()
	if err != nil {
		return nil, err
	}
	if err := cfg.checkDirs(); err != nil {
		return nil, err
	}
	launcher := cfg.Launcher
	if launcher == nil {
		launcher = Exec{}
	}
	ctx, cancel := context.WithTimeout(ctx, startLimit+cfg.slowestConnector())
	defer cancel()

	version, err := launcher.Version(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(supportedVersions, version) {
		return nil, &VersionError{Got: version, Supported: supportedVersions}
	}
	patchFile := filepath.Join(cfg.DataDir, "mywhale.patch.json")
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, err
	}
	if err := writeFile(patchFile, patch); err != nil {
		return nil, err
	}
	proc, err := launcher.Launch(ctx, cfg, patchFile)
	if err != nil {
		return nil, err
	}
	c := &Client{
		cfg: cfg, proc: proc, started: time.Now(),
		stderr:   newStderrLog(proc, cfg.secrets()),
		changed:  make(chan struct{}),
		sessions: map[string]*Session{},
		requests: map[string]*request{},
		broken:   map[string]error{},
		checked:  map[string]ConnectorsChecked{},
		failed:   make(chan struct{}),
		done:     make(chan struct{}),
		trackNow: make(chan struct{}, 1),
	}
	if err := c.comeUp(ctx); err != nil {
		c.fail(err)
		proc.Stop(context.Background())
		close(c.done)
		return nil, c.Err()
	}
	go c.watchProcess()
	go c.keepLinked()
	go c.trackCommands()
	return c, nil
}

// slowestConnector is how long one connector may hold up the start of dsh, which
// waits for all of them at once.
func (c Config) slowestConnector() time.Duration {
	var most time.Duration
	for _, w := range c.Whales {
		for _, conn := range w.Connectors {
			most = max(most, conn.startLimit)
		}
	}
	return most
}

// checkDirs repeats what dsh demands of the extra directories. dsh itself
// would only drop the sandbox part and warn.
func (c Config) checkDirs() error {
	for _, d := range c.WritableDirs {
		if fi, err := os.Lstat(d); err != nil || !fi.IsDir() {
			return bad("WritableDirs", "must hold existing directories and no symlinks, got %q", d)
		}
	}
	return nil
}

func (c *Client) comeUp(ctx context.Context) error {
	address := make(chan *url.URL, 1)
	go readAddress(c.proc, address)
	select {
	case c.address = <-address:
	case <-c.stderr.parts:
		return c.stderr.partsError()
	case <-c.proc.Done():
		return &StartError{Problem: "it exited", Stderr: c.stderr.tail()}
	case <-ctx.Done():
		return &StartError{Problem: "it printed no address: " + ctx.Err().Error(), Stderr: c.stderr.tail()}
	}
	l, err := c.connect(ctx, 1)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.link = l
	c.mu.Unlock()
	if err := c.checkWhales(ctx, l); err != nil {
		return err
	}
	if err := c.checkLogin(ctx, l); err != nil {
		return err
	}
	select {
	case <-c.stderr.parts:
		return c.stderr.partsError()
	default:
		return nil
	}
}

// checkWhales notes the whales that are broken. A missing whale, or a preset we
// meant to turn off, is an error for all: dsh did not take our configuration,
// and then nothing in it can be relied on.
func (c *Client) checkWhales(ctx context.Context, l *link) error {
	var list struct {
		Presets []struct {
			ID     string `json:"id"`
			Broken string `json:"broken"`
		} `json:"presets"`
	}
	if err := l.call(ctx, "agentPresets/list", obj{}, &list); err != nil {
		return err
	}
	found := map[string]bool{}
	for _, p := range list.Presets {
		if _, ours := c.whale(p.ID); !ours {
			return &PresetError{Whale: p.ID, Reason: "is not one of ours, the configuration did not take effect"}
		}
		if p.Broken != "" {
			c.mu.Lock()
			c.broken[p.ID] = &PresetError{Whale: p.ID, Reason: c.stderr.hide.Replace(p.Broken)}
			c.mu.Unlock()
		}
		found[p.ID] = true
	}
	for _, w := range c.cfg.Whales {
		if !found[w.ID] {
			return &PresetError{Whale: w.ID, Reason: "is missing"}
		}
	}
	return nil
}

func (c *Client) checkLogin(ctx context.Context, l *link) error {
	var account struct {
		Status string `json:"status"`
	}
	if err := l.call(ctx, "account/getState", obj{}, &account); err != nil {
		return err
	}
	c.mu.Lock()
	expired := c.expired
	c.mu.Unlock()
	switch {
	case expired:
		return ErrLoginExpired
	case account.Status == "signed-out":
		return ErrNotSignedIn
	}
	return nil
}

func (c *Client) whale(id string) (Whale, bool) {
	i := slices.IndexFunc(c.cfg.Whales, func(w Whale) bool { return w.ID == id })
	if i < 0 {
		return Whale{}, false
	}
	return c.cfg.Whales[i], true
}

// Close ends dsh and the commands it runs, and returns when they are gone.
// When ctx ends first, dsh is killed.
func (c *Client) Close(ctx context.Context) error {
	c.fail(ErrClosed)
	err := c.proc.Stop(ctx)
	<-c.done
	return err
}

// Done is closed when the client can no longer be used and dsh is gone.
func (c *Client) Done() <-chan struct{} { return c.done }

// Err says why the client stopped, nil while it runs. After a *CrashError,
// call Start again and continue the sessions with OpenSession.
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// WhaleErr says why a whale cannot work: a *PresetError when its tool server
// did not answer at the start, a *ToolsError when the model was shown the wrong
// tools. Nil means that nothing is known against it, the tools are only checked
// with the first turn. Only a new client gives the whale another chance.
func (c *Client) WhaleErr(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.broken[id]
}

// failWhale ends every session of the whale of s, and what s is doing. When
// that cannot be confirmed the whole client stops, as the whale might go on
// with tools it should not have.
func (c *Client) failWhale(s *Session, err error) {
	c.mu.Lock()
	id := s.whale.ID
	if c.broken[id] == nil {
		c.broken[id] = err
	}
	all := make([]*Session, 0, len(c.sessions))
	for _, other := range c.sessions {
		all = append(all, other)
	}
	c.mu.Unlock()
	for _, other := range all {
		other.mu.Lock()
		theirs := other.whale.ID != id
		other.mu.Unlock()
		if theirs {
			continue // also one still being opened, which looks at WhaleErr itself
		}
		other.end(err)
		if _, bad := other.Stop(context.Background(), StopOptions{Background: true}); bad != nil {
			c.fail(errors.Join(err, bad))
			return
		}
	}
}

// fail stops the client for good. The first reason wins.
func (c *Client) fail(err error) {
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return
	}
	c.err = err
	l := c.link
	c.link = nil
	sessions := make([]*Session, 0, len(c.sessions))
	for _, s := range c.sessions {
		sessions = append(sessions, s)
	}
	close(c.failed)
	c.broadcast()
	c.mu.Unlock()
	if l != nil {
		l.close()
	}
	for _, s := range sessions {
		s.end(err)
	}
}

// broadcast wakes everyone in await. The caller holds c.mu.
func (c *Client) broadcast() {
	close(c.changed)
	c.changed = make(chan struct{})
}

// await blocks until ready, called with c.mu held, says so.
func (c *Client) await(ctx context.Context, ready func() bool) error {
	for {
		c.mu.Lock()
		if c.err != nil {
			defer c.mu.Unlock()
			return c.err
		}
		if ready() {
			c.mu.Unlock()
			return nil
		}
		changed := c.changed
		c.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (c *Client) watchProcess() {
	select {
	case <-c.proc.Done():
		c.fail(&CrashError{ExitCode: c.proc.ExitCode(), Stderr: c.stderr.tail()})
	case <-c.failed:
		c.proc.Stop(context.Background())
	}
	close(c.done)
}

func (c *Client) keepLinked() {
	for {
		c.mu.Lock()
		l := c.link
		c.mu.Unlock()
		if l == nil {
			return
		}
		select {
		case <-l.dead:
		case <-c.failed:
			return
		}
		c.mu.Lock()
		if c.err != nil {
			c.mu.Unlock()
			return
		}
		c.link = nil
		c.broadcast()
		c.mu.Unlock()
		if err := c.relink(l.n + 1); err != nil {
			c.fail(err)
			return
		}
	}
}

func (c *Client) relink(n int) error {
	ctx, cancel := context.WithTimeout(context.Background(), reconnectLimit)
	defer cancel()
	for {
		l, err := c.connect(ctx, n)
		if err == nil {
			c.mu.Lock()
			if c.err != nil {
				c.mu.Unlock()
				l.close()
				return nil
			}
			c.link = l
			sessions := make([]*Session, 0, len(c.sessions))
			for _, s := range c.sessions {
				sessions = append(sessions, s)
			}
			c.broadcast()
			c.mu.Unlock()
			for _, s := range sessions {
				s.follow(l, false)
			}
			return nil
		}
		select {
		case <-c.failed:
			return nil
		case <-c.proc.Done():
			// watchProcess reports the crash.
			return nil
		case <-ctx.Done():
			return ErrUnresponsive
		case <-time.After(reconnectPause):
		}
	}
}

// connect opens a link and its host event stream.
func (c *Client) connect(ctx context.Context, n int) (*link, error) {
	l, err := dial(ctx, c.address, n)
	if err != nil {
		return nil, err
	}
	ready := make(chan string, 1)
	_, err = l.open("$events", obj{}, func(value json.RawMessage, err error) {
		if err != nil {
			l.close()
			return
		}
		c.hostEvent(l, value, ready)
	})
	if err != nil {
		return nil, err
	}
	select {
	case l.clientID = <-ready:
		return l, nil
	case <-l.dead:
		return nil, errLinkLost
	case <-ctx.Done():
		l.close()
		return nil, ctx.Err()
	}
}

func (c *Client) hostEvent(l *link, value json.RawMessage, ready chan<- string) {
	var m struct {
		Type     string          `json:"type"`
		ClientID string          `json:"clientId"`
		Event    string          `json:"event"`
		EventID  string          `json:"eventId"`
		AgentID  string          `json:"agentId"`
		Request  json.RawMessage `json:"request"`
	}
	if err := json.Unmarshal(value, &m); err != nil {
		c.fail(&ProtocolError{Problem: "host event: " + err.Error()})
		return
	}
	switch m.Type {
	case "ready":
		ready <- m.ClientID
	case "waterfall":
		c.requested(l, m.EventID, m.AgentID, m.Event, m.Request)
	case "cancel":
		c.withdrawn(m.EventID)
	case "emit":
		if m.Event == "deepseek-account/session-expired" {
			c.mu.Lock()
			c.expired = true
			c.mu.Unlock()
		}
	}
}

// call sends a request that must not run twice. It fails when the link breaks,
// and then the request may or may not have been carried out.
func (c *Client) call(ctx context.Context, method string, args, out any) error {
	var l *link
	if err := c.await(ctx, func() bool { l = c.link; return l != nil }); err != nil {
		return err
	}
	return l.call(ctx, method, args, out)
}

// callSafe sends a request that is harmless to repeat, until it gets through.
func (c *Client) callSafe(ctx context.Context, method string, args, out any) error {
	for {
		err := c.call(ctx, method, args, out)
		if !errors.Is(err, errLinkLost) {
			return err
		}
		if err := c.lostLink(ctx); err != nil {
			return err
		}
	}
}

// lostLink waits until a broken link has been taken out of service.
func (c *Client) lostLink(ctx context.Context) error {
	return c.await(ctx, func() bool {
		if c.link == nil {
			return true
		}
		select {
		case <-c.link.dead:
			return false
		default:
			return c.link.ctx.Err() == nil
		}
	})
}

// trackCommands keeps the process informed about running commands, in case dsh
// crashes and leaves them behind.
func (c *Client) trackCommands() {
	for {
		select {
		case <-c.trackNow:
		case <-c.failed:
			return
		}
		for busy := true; busy; {
			c.proc.Track()
			select {
			case <-time.After(trackEvery):
			case <-c.failed:
				return
			}
			busy = false
			c.mu.Lock()
			sessions := make([]*Session, 0, len(c.sessions))
			for _, s := range c.sessions {
				sessions = append(sessions, s)
			}
			c.mu.Unlock()
			for _, s := range sessions {
				busy = busy || s.hasJobs()
			}
		}
	}
}

func (c *Client) commandStarted() {
	select {
	case c.trackNow <- struct{}{}:
	default:
	}
}

var addressLine = regexp.MustCompile(`http://\S+\?token=\S+`)

// readAddress finds the address in standard output and then keeps reading, so
// that dsh never blocks on a full pipe.
func readAddress(p Process, found chan<- *url.URL) {
	lines := bufio.NewReader(p.Stdout())
	for sent := false; ; {
		line, err := lines.ReadString('\n')
		if !sent {
			if u, bad := url.Parse(addressLine.FindString(line)); bad == nil && u.Host != "" {
				found <- u
				sent = true
			}
		}
		if err != nil {
			return
		}
	}
}

// stderrLog keeps the end of standard error and spots the only sign dsh gives
// when it runs without some of its parts.
type stderrLog struct {
	mu       sync.Mutex
	lines    []string
	warnings []string
	parts    chan struct{}
	ended    chan struct{}
	hide     *strings.Replacer
}

const keepLines = 40

func newStderrLog(p Process, secrets []string) *stderrLog {
	var pairs []string
	for _, secret := range secrets {
		pairs = append(pairs, secret, "[hidden]")
	}
	s := &stderrLog{parts: make(chan struct{}), ended: make(chan struct{}), hide: strings.NewReplacer(pairs...)}
	go s.read(p)
	return s
}

func (s *stderrLog) read(p Process) {
	defer close(s.ended)
	lines := bufio.NewReader(p.Stderr())
	for {
		line, err := lines.ReadString('\n')
		if line = strings.TrimRight(line, "\r\n"); line != "" {
			s.add(line)
		}
		if err != nil {
			return
		}
	}
}

func (s *stderrLog) add(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	line = addressLine.ReplaceAllString(s.hide.Replace(line), "[hidden]")
	s.lines = append(s.lines, line)
	if len(s.lines) > keepLines {
		s.lines = s.lines[1:]
	}
	if s.warnings != nil {
		s.warnings = append(s.warnings, line)
	} else if strings.Contains(line, "did not activate") {
		s.warnings = []string{line}
		close(s.parts)
	}
}

func (s *stderrLog) tail() string {
	// The process is usually gone by now, its last words may still be read.
	s.settle()
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.lines, "\n")
}

func (s *stderrLog) partsError() error {
	// The causes follow the warning line by line.
	s.settle()
	s.mu.Lock()
	defer s.mu.Unlock()
	return &PartsError{Warnings: slices.Clone(s.warnings)}
}

func (s *stderrLog) settle() {
	select {
	case <-s.ended:
	case <-time.After(200 * time.Millisecond):
	}
}
