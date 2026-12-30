// Package harness lets the engine drive the real dsh: it implements
// engine.Harness with package dsh. The engine knows nothing of dsh, and dsh
// nothing of the engine.
//
// Where the two see things differently this package makes up for it:
//
//   - dsh leaves messages alone that were still unread when a turn failed. They
//     are handed over again, so that they get their turn.
//   - dsh never takes a request id twice, not even of a message that was thrown
//     away unread or read by a process that is gone. Such a message goes out
//     with "~" and a number behind its id, and signals name it without.
//   - dsh needs at least one preset. Without any whale it runs with a spare one,
//     so that a missing login shows before the first whale is made.
//   - An upload of session logs ends dsh for good, until the application is
//     started again. A new try would only upload more.
//
// One whale that is shown the wrong tools does not end dsh. Its turn fails with
// engine.WhaleBroken, and from then on its calls return an *engine.WhaleError.
package harness

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/tools/toolname"
	"github.com/liustack/mywhale/whale"
)

// Config says how to run dsh. The rest comes with engine.Setup.
type Config struct {
	// Dir is where dsh keeps its things: its data in home, and in agents the
	// rules file it looks for, which is not the user's.
	Dir string
	// CredentialsFile is the login of DeepSeek Harness desktop.
	CredentialsFile string
	Model           string // of whales nobody chose one for
	// Tools are the tools of dsh that whales get. Nil means Tools.
	Tools []string

	// See the fields of the same names in dsh.Config.
	Helper   *dsh.Helper
	Command  []string
	Env      []string
	Launcher dsh.Launcher
}

// Tools are the tools of dsh that suit a whale.
var Tools = []string{
	"bash", "job_list", "job_output", "job_kill",
	"read", "read_image", "write", "edit", "glob", "grep",
	"ask_user_question", "web_search", "web_fetch",
}

// optional are those of Tools that are up to the account. A whale does without.
var optional = []string{"web_search"}

// looked are the tools of dsh a whale has that only looks. It has none that writes a
// file or runs a command: dsh would do both without asking where the whale may
// write, and what a command does out on the network nothing holds back, not even
// the narrowest sandbox.
func (h *Harness) looked() []string {
	return slices.DeleteFunc(slices.Clone(h.cfg.Tools), func(name string) bool { return !slices.Contains(engine.LookTools, name) })
}

// wouldDo is what such a whale has in their place.
var wouldDo = toolname.In(toolname.Standing, tools.WouldDo)

// allowed are the tools of a set that package tools serves to the chat or to a
// task, by the names the model sees. dsh shows no others, so they are never
// written down a second time.
func allowed(whom tools.Whom, set tools.Set) []string {
	names := tools.For(whom, set)
	for i := range names {
		names[i] = toolname.In(string(set), names[i])
	}
	return names
}

// spare is the preset dsh runs with when there is no whale.
const spare = "nobody"

// Harness is an engine.Harness.
type Harness struct {
	cfg     Config
	signals chan engine.Signal

	// changing is held while dsh is started or closed.
	changing sync.Mutex
	// adding is held while the configuration of the dsh that runs is changed, so
	// that nothing is left of it when the next one is given its own.
	adding   sync.Mutex
	closed   bool
	uploaded error

	mu  sync.Mutex
	run *run // nil while dsh is down
}

var _ engine.Harness = (*Harness)(nil)

// New makes a harness. Nothing runs before Start.
func New(cfg Config) *Harness {
	if cfg.Tools == nil {
		cfg.Tools = Tools
	}
	return &Harness{cfg: cfg, signals: make(chan engine.Signal)}
}

// Signals implements engine.Harness.
func (h *Harness) Signals() <-chan engine.Signal { return h.signals }

// Start implements engine.Harness. A single whale whose tools do not work does
// not keep the others from working: its sessions do not open and say why.
//
// What the model is shown can only be checked with the first turn of a session.
func (h *Harness) Start(ctx context.Context, setup engine.Setup) error {
	h.changing.Lock()
	defer h.changing.Unlock()
	if h.closed {
		return errors.New("harness: closed")
	}
	h.end(ctx)
	h.adding.Lock()
	defer h.adding.Unlock()
	if h.uploaded != nil {
		return &engine.StartError{Problem: engine.LogUploaded, Detail: h.uploaded.Error()}
	}
	if h.cfg.Helper == nil && slices.ContainsFunc(setup.Presets, func(p engine.Preset) bool { return p.Computer }) {
		return fmt.Errorf("%w: there is none", engine.ErrOtherOperator)
	}
	cfg, err := h.config(setup)
	if err != nil {
		return startError(err)
	}
	for _, p := range setup.Presets {
		if err := dsh.WriteBriefing(filepath.Dir(p.Dir), p.Name, p.Resident); err != nil {
			return err
		}
	}
	client, err := dsh.Start(ctx, cfg)
	if err != nil {
		return startError(err)
	}
	if err := allBroken(client, setup); err != nil {
		client.Close(ctx)
		return err
	}
	r := &run{
		h: h, client: client, quit: make(chan struct{}), watched: make(chan struct{}),
		presets: map[string]engine.Preset{}, sessions: map[string]*session{}, asks: map[string]*session{}, computer: map[string]bool{},
	}
	for _, p := range setup.Presets {
		r.presets[p.Name] = p
	}
	h.mu.Lock()
	h.run = r
	h.mu.Unlock()
	go r.watch()
	return nil
}

// AddPreset implements engine.Harness.
func (h *Harness) AddPreset(ctx context.Context, p engine.Preset) error {
	h.adding.Lock()
	defer h.adding.Unlock()
	r, err := h.current()
	if err != nil {
		return err
	}
	w, err := h.whale(p)
	if err != nil {
		return err
	}
	if err := dsh.WriteBriefing(filepath.Dir(p.Dir), p.Name, p.Resident); err != nil {
		return err
	}
	// Known before dsh has it: nobody asks for it until this is back.
	r.mu.Lock()
	r.presets[p.Name] = p
	r.mu.Unlock()
	if err := r.client.AddWhale(ctx, w); err != nil {
		r.mu.Lock()
		delete(r.presets, p.Name)
		r.mu.Unlock()
		if errors.Is(err, dsh.ErrNeedsRestart) {
			return fmt.Errorf("%w: %w", engine.ErrNeedsStart, err)
		}
		return r.fault(err)
	}
	return nil
}

// Close implements engine.Harness.
func (h *Harness) Close(ctx context.Context) error {
	h.changing.Lock()
	defer h.changing.Unlock()
	if h.closed {
		return nil
	}
	h.closed = true
	err := h.end(ctx)
	close(h.signals)
	return err
}

// end takes dsh down, if it is up, and returns when it has said its last.
func (h *Harness) end(ctx context.Context) error {
	h.mu.Lock()
	r := h.run
	h.run = nil
	h.mu.Unlock()
	if r == nil {
		return nil
	}
	close(r.quit)
	err := r.client.Close(ctx)
	<-r.watched
	if errors.Is(r.client.Err(), dsh.ErrSessionLogUploaded) {
		h.uploaded = r.client.Err()
	}
	return err
}

// current gives the dsh that runs.
func (h *Harness) current() (*run, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.run == nil || h.run.client.Err() != nil {
		return nil, engine.ErrGone
	}
	return h.run, nil
}

func (h *Harness) config(setup engine.Setup) (dsh.Config, error) {
	c := dsh.Config{
		DataDir: filepath.Join(h.cfg.Dir, "home"), RulesDir: filepath.Join(h.cfg.Dir, "agents"),
		CredentialsFile: h.cfg.CredentialsFile, Model: h.cfg.Model,
		Helper: h.cfg.Helper, Command: h.cfg.Command, Env: h.cfg.Env, Launcher: h.cfg.Launcher,
		// So that a whale can take a look while the others are at work.
		Later: []string{wouldDo},
	}
	for _, p := range setup.Presets {
		w, err := h.whale(p)
		if err != nil {
			return c, err
		}
		c.Whales = append(c.Whales, w)
	}
	if len(c.Whales) == 0 {
		c.Whales = []dsh.Whale{{ID: spare, Persona: "Say nothing.", Permission: dsh.ReadOnly}}
	}
	return c, nil
}

// whale is a preset in the words of dsh.
func (h *Harness) whale(p engine.Preset) (dsh.Whale, error) {
	may := slices.DeleteFunc(slices.Clone(optional), func(name string) bool { return !slices.Contains(h.cfg.Tools, name) })
	dir, err := filepath.EvalSymlinks(p.Dir)
	if err != nil {
		return dsh.Whale{}, err
	}
	whom := tools.ForChat
	if p.Task {
		whom = tools.ForTask
	}
	w := dsh.Whale{
		ID: p.Name, Name: p.Name, Persona: p.Persona, Home: filepath.Dir(dir),
		Tools: slices.Concat(h.cfg.Tools, allowed(whom, tools.Standing)), Optional: may, ToolServer: &dsh.ToolServer{URL: p.ToolsURL, Token: p.ToolsToken},
		Kit:        &dsh.Kit{ToolServer: dsh.ToolServer{URL: p.KitURL, Token: p.ToolsToken}, Tools: allowed(whom, tools.OnDemand)},
		Permission: permissions[p.Permission],
	}
	if w.Connectors, err = dsh.Connectors(p.Connectors, p.ConnectorTools); err != nil {
		return w, err
	}
	for _, dir := range p.SkillDirs {
		if dir, err = filepath.EvalSymlinks(dir); err != nil {
			return w, err
		}
		w.SkillDirs = append(w.SkillDirs, dir)
	}
	if len(w.SkillDirs) > 0 {
		w.Tools = append(w.Tools, "skill")
	}
	if p.Computer {
		w.Tools = append(w.Tools, "cua_run_code")
	}
	if p.Look {
		if p.Permission != whale.PermissionReadOnly || p.Computer {
			return w, fmt.Errorf("harness: %s is to look and could do more", p.Name)
		}
		w.Tools = append(slices.DeleteFunc(w.Tools, func(name string) bool { return slices.Contains(h.cfg.Tools, name) }), wouldDo)
		w.Tools = append(w.Tools, h.looked()...)
	}
	return w, nil
}

var permissions = map[engine.Permission]dsh.Permission{
	whale.PermissionReadOnly:       dsh.ReadOnly,
	whale.PermissionWorkspaceWrite: dsh.WorkspaceWrite,
	whale.PermissionFull:           dsh.DangerFullAccess,
}

// allBroken gives the reason when no whale can work. That is our tool server's
// doing and may pass, so it is no *engine.StartError.
func allBroken(c *dsh.Client, s engine.Setup) error {
	var first error
	for _, p := range s.Presets {
		err := c.WhaleErr(p.Name)
		if err == nil {
			return nil
		}
		if first == nil {
			first = err
		}
	}
	return first
}

func broken(err error) error {
	return &engine.StartError{Problem: engine.Broken, Detail: err.Error()}
}

// startError sorts out what the user can do something about. Anything else is
// worth another try.
func startError(err error) error {
	var version *dsh.VersionError
	var parts *dsh.PartsError
	var config *dsh.ConfigError
	var helper *dsh.HelperError
	switch {
	case errors.As(err, &helper):
		return fmt.Errorf("%w: %w", engine.ErrOtherOperator, err)
	case errors.Is(err, dsh.ErrNotInstalled):
		return &engine.StartError{Problem: engine.NotInstalled, Detail: err.Error()}
	case errors.Is(err, dsh.ErrNotSignedIn), errors.Is(err, dsh.ErrLoginExpired):
		return &engine.StartError{Problem: engine.SignedOut, Detail: err.Error()}
	case errors.As(err, &version):
		return &engine.StartError{Problem: engine.UnknownVersion, Detail: err.Error()}
	case errors.As(err, &parts), errors.As(err, &config):
		return broken(err)
	}
	return err
}

// NewSession implements engine.Harness.
func (h *Harness) NewSession(ctx context.Context, preset, dir string) (string, error) {
	r, err := h.current()
	if err != nil {
		return "", err
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return "", err
	}
	outside := false
	if p, ok := r.preset(preset); ok {
		home, err := filepath.EvalSymlinks(p.Dir)
		if err != nil {
			return "", err
		}
		// dsh itself would let it work next to its folder as well, where the
		// others live, and it would see their briefings.
		if !within(dir, home) {
			if within(dir, filepath.Dir(home)) {
				return "", fmt.Errorf("harness: %s is next to the folder of %s", dir, preset)
			}
			outside = true
		}
	}
	s, err := r.client.NewSession(ctx, dsh.SessionOptions{Whale: preset, WorkDir: dir, WithoutBriefing: outside})
	if err != nil {
		return "", r.fault(err)
	}
	return s.ID(), r.attach(s)
}

// within says whether a path is a folder or lies in it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// Skills implements engine.Harness.
func (h *Harness) Skills(ctx context.Context, id string) ([]string, error) {
	r, s, err := h.session(id)
	if err != nil {
		return nil, err
	}
	names, err := s.dsh.Skills(ctx)
	return names, r.fault(err)
}

// ResumeSession implements engine.Harness. The session goes on in the directory
// it was made with.
func (h *Harness) ResumeSession(ctx context.Context, id, preset, _ string) error {
	r, err := h.current()
	if err != nil {
		return err
	}
	s, err := r.client.OpenSession(ctx, id, dsh.FromNow)
	if err := r.opened(s, err, preset); err != nil {
		return err
	}
	return r.attach(s)
}

// opened looks at what came of opening a session from before: it has to be there
// and to be one of the preset.
func (r *run) opened(s *dsh.Session, err error, preset string) error {
	var refused *dsh.RemoteError
	var other *dsh.PresetError
	switch {
	case errors.As(err, &refused) && refused.Code == "session/not-found",
		errors.As(err, &other) && other.Whale != preset:
		return engine.ErrNoSession
	case err != nil:
		return r.fault(err)
	case s.Whale() != preset:
		s.Close()
		return engine.ErrNoSession
	}
	return nil
}

// CloseSession implements engine.Harness.
func (h *Harness) CloseSession(_ context.Context, id string) error {
	r, s, err := h.session(id)
	if err != nil {
		return err
	}
	r.mu.Lock()
	delete(r.sessions, id)
	maps.DeleteFunc(r.asks, func(_ string, of *session) bool { return of == s })
	r.mu.Unlock()
	s.dsh.Close()
	return nil
}

// Send implements engine.Harness.
func (h *Harness) Send(ctx context.Context, p engine.Prompt) error {
	r, s, err := h.session(p.Session)
	if err != nil {
		return err
	}
	return r.fault(s.send(ctx, p))
}

// Stop implements engine.Harness. Messages the whale has not read are thrown
// away: dsh would keep them until the next one and then take them along.
func (h *Harness) Stop(ctx context.Context, id string) ([]string, error) {
	r, s, err := h.session(id)
	if err != nil {
		return nil, err
	}
	left, err := s.stop(ctx)
	return left, r.fault(err)
}

// Compact implements engine.Harness.
func (h *Harness) Compact(ctx context.Context, id string) error {
	r, s, err := h.session(id)
	if err != nil {
		return err
	}
	if err := s.gone(); err != nil {
		return err
	}
	if err := s.dsh.Compact(ctx); err != nil && !errors.Is(err, dsh.ErrNothingToCompact) {
		return r.fault(err)
	}
	return r.fault(s.dsh.Sync(ctx))
}

// SetResident implements engine.Harness.
func (h *Harness) SetResident(_ context.Context, preset, text string) error {
	r, err := h.current()
	if err != nil {
		return err
	}
	p, ok := r.preset(preset)
	if !ok {
		return fmt.Errorf("harness: no preset %q", preset)
	}
	return dsh.WriteBriefing(filepath.Dir(p.Dir), p.Name, text)
}

// SetPermission implements engine.Harness.
func (h *Harness) SetPermission(ctx context.Context, id string, p engine.Permission) error {
	r, s, err := h.session(id)
	if err != nil {
		return err
	}
	level, ok := permissions[p]
	if !ok {
		return fmt.Errorf("harness: no permission %q", p)
	}
	return r.fault(s.dsh.SetPermission(ctx, level))
}

// SetModel implements engine.Harness.
func (h *Harness) SetModel(ctx context.Context, id string, m engine.ModelChoice) error {
	r, s, err := h.session(id)
	if err != nil {
		return err
	}
	return r.fault(s.dsh.SetModel(ctx, cmp.Or(m.ID, h.cfg.Model), m.Effort))
}

// Models implements engine.Harness.
func (h *Harness) Models(ctx context.Context) (engine.ModelList, error) {
	r, err := h.current()
	if err != nil {
		return engine.ModelList{}, err
	}
	all, err := r.client.Models(ctx)
	out := engine.ModelList{Default: h.cfg.Model}
	for _, m := range all {
		x := engine.Model{ID: m.ID, Name: m.Name, DefaultEffort: m.DefaultEffort}
		for _, e := range m.Efforts {
			x.Efforts = append(x.Efforts, engine.Effort(e))
		}
		out.Models = append(out.Models, x)
	}
	return out, r.fault(err)
}

// Decide implements engine.Harness.
func (h *Harness) Decide(ctx context.Context, askID string, allow bool) error {
	computer := h.aboutComputer(askID)
	return h.settle(askID, func(s *dsh.Session) error {
		if computer {
			return s.Let(ctx, askID, allow)
		}
		return s.Approve(ctx, askID, allow)
	})
}

// Answer implements engine.Harness.
func (h *Harness) Answer(ctx context.Context, askID string, answers []engine.Answer) error {
	computer := h.aboutComputer(askID)
	return h.settle(askID, func(s *dsh.Session) error {
		if computer {
			return s.Let(ctx, askID, len(answers) == 1 && slices.Equal(answers[0].Choices, []string{engine.AppOnce}))
		}
		if answers == nil {
			return s.Decline(ctx, askID)
		}
		out := make([]dsh.Answer, len(answers))
		for i, a := range answers {
			out[i] = dsh.Answer{ID: a.QuestionID, Selected: a.Choices, Custom: a.Text}
		}
		return s.Answer(ctx, askID, out)
	})
}

// Refuse implements engine.Harness.
func (h *Harness) Refuse(ctx context.Context, askID, why string) error {
	return h.settle(askID, func(s *dsh.Session) error { return s.Refuse(ctx, askID, why) })
}

// Picture implements engine.Harness.
func (h *Harness) Picture(ctx context.Context, id, picture string) ([]byte, error) {
	r, s, err := h.session(id)
	if err != nil {
		return nil, err
	}
	data, err := s.dsh.Picture(ctx, picture)
	return data, r.fault(err)
}

func (h *Harness) aboutComputer(askID string) bool {
	r, err := h.current()
	if err != nil {
		return false // settle says so
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.computer[askID]
}

// settle gives dsh an answer. One that comes after the call was cut off is not
// an error: nothing waits for it any more.
func (h *Harness) settle(askID string, f func(*dsh.Session) error) error {
	r, err := h.current()
	if err != nil {
		return err
	}
	r.mu.Lock()
	s := r.asks[askID]
	r.mu.Unlock()
	if s == nil {
		return dsh.ErrUnknownRequest
	}
	if err := f(s.dsh); !errors.Is(err, dsh.ErrWithdrawn) {
		return r.fault(err)
	}
	return nil
}

func (h *Harness) session(id string) (*run, *session, error) {
	r, err := h.current()
	if err != nil {
		return nil, nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.sessions[id]
	if s == nil {
		return nil, nil, engine.ErrNoSession
	}
	return r, s, nil
}

// run is one dsh process.
type run struct {
	h       *Harness
	client  *dsh.Client
	quit    chan struct{} // closed when nobody wants to hear from it any more
	watched chan struct{} // closed when nothing more comes from it
	readers sync.WaitGroup

	mu       sync.Mutex
	over     bool
	presets  map[string]engine.Preset
	sessions map[string]*session
	asks     map[string]*session // that waits for the answer
	computer map[string]bool     // the asks that are about controlling it
}

func (r *run) preset(name string) (engine.Preset, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.presets[name]
	return p, ok
}

// fault is err in the words of the engine when it has any for it.
func (r *run) fault(err error) error {
	var tools *dsh.ToolsError
	var preset *dsh.PresetError
	switch {
	case err == nil:
		return nil
	case r.client.Err() != nil:
		return engine.ErrGoneMidway
	case errors.As(err, &tools), errors.As(err, &preset):
		return &engine.WhaleError{Detail: err.Error()}
	case errors.Is(err, dsh.ErrModelUnavailable):
		return fmt.Errorf("%w: %w", engine.ErrNoModel, err)
	case errors.Is(err, dsh.ErrNoPictures):
		return fmt.Errorf("%w: %w", engine.ErrNoPictures, err)
	}
	return err
}

func (r *run) attach(d *dsh.Session) error {
	s := newSession(r, d)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.over {
		return engine.ErrGone
	}
	r.sessions[d.ID()] = s
	r.readers.Go(s.read)
	return nil
}

// watch says that dsh is gone, after everything else there was to say.
func (r *run) watch() {
	defer close(r.watched)
	<-r.client.Done()
	r.mu.Lock()
	r.over = true
	r.mu.Unlock()
	r.readers.Wait()
	r.tell("", engine.Gone{Detail: r.client.Err().Error()})
}

func (r *run) tell(session string, w engine.What) {
	select {
	case <-r.quit:
		return
	default:
	}
	select {
	case r.h.signals <- engine.Signal{Session: session, What: w}:
	case <-r.quit:
	}
}

// load reads an attachment and says what dsh is to do with it.
func load(p *dsh.Prompt, a engine.Attachment) error {
	data, err := os.ReadFile(a.Path)
	if err != nil {
		return err
	}
	switch a.MIME {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		p.Images = append(p.Images, dsh.Image{Name: a.Name, MediaType: a.MIME, Data: data})
	default:
		p.Files = append(p.Files, dsh.File{Name: a.Name, Data: data})
	}
	return nil
}
