package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

// keeper owns the dsh process. Whales ask it before they start anything, and
// say when they are at rest, so that a restart never cuts one off. A whale that
// is new joins the running process and takes no restart.
type keeper struct {
	e *Engine
	*actor

	// building orders the reads of the wanted setup.
	building lock

	mu       sync.Mutex
	wanted   Setup
	running  *Setup // nil while dsh is down
	gen      int    // counts the processes that came up
	closed   bool   // a restart is on its way, nobody may start
	busy     bool   // Start is being called
	fell     error  // the process ended while Start was being called
	shutting bool   // the engine closes, start nothing more
	force    bool   // restart even for the same setup
	joining  bool   // AddPreset is being called, see join
	apart    bool   // the running dsh takes no more whales, only a restart helps
	active   map[who]bool
	// needs are whales that cannot start before dsh has the new setup. While
	// there are any the others start nothing new, or a busy pod would keep them
	// out for good. Chats go on all the same while a long task is at work, as
	// that may take hours.
	needs  map[string]bool // by preset
	barred bool            // see Hold
	// kept are those told to wait. They hear when that is for something else.
	kept map[who]bool
	// resident is what the running dsh has as resident memories, by preset.
	resident map[string]string
	// looking are the whales that tried a routine out. Each keeps the preset for
	// it: to take one away again would take a restart of dsh.
	looking map[int64]bool
	problem Problem // why it is not tried any more
	tries   int     // starts in a row that came to nothing
	upSince time.Time
	noRetry func() // keeps the next try from happening
	giveIn  func() // cancels the Start under way
}

func newKeeper(e *Engine) *keeper {
	return &keeper{e: e, actor: newActor(), building: newLock(), closed: true, active: map[who]bool{}, needs: map[string]bool{}, kept: map[who]bool{}, resident: map[string]string{}, looking: map[int64]bool{}, noRetry: func() {}, giveIn: func() {}}
}

// pass is leave to use the running dsh.
type pass struct {
	gen    int
	preset Preset
}

type verdict int

const (
	goAhead verdict = iota
	wait            // cameUp or refused will follow
	refused
)

// enter asks to start something. After goAhead the session counts as busy
// until leave.
func (k *keeper) enter(w who) (pass, verdict) {
	k.mu.Lock()
	p, v := k.admit(w)
	if delete(k.kept, w); v == wait {
		k.kept[w] = true
	}
	missed := v == wait && !slices.ContainsFunc(k.wanted.Presets, func(p Preset) bool { return p.Name == w.preset() })
	k.mu.Unlock()
	if v == wait {
		k.restartIfDue()
	}
	if missed {
		// The setup could not be read when it was made. Without another look it
		// would wait for ever.
		k.post(func() {
			if err := k.changed(k.e.ctx); err != nil {
				k.giveBack(w, err)
			}
		})
	}
	k.tellKept()
	return p, v
}

// giveBack has somebody who waits give up on what they wanted to send.
func (k *keeper) giveBack(w who, err error) {
	if c := k.e.of(w); c != nil {
		c.post(func() { c.broken(err); c.publish() })
	}
}

// tellKept has those that wait look what for.
func (k *keeper) tellKept() {
	k.mu.Lock()
	kept := slices.Collect(maps.Keys(k.kept))
	k.mu.Unlock()
	for _, w := range kept {
		if c := k.e.of(w); c != nil {
			c.post(c.publish)
		}
	}
}

// waitsFor is what keeps somebody who was told to wait.
func (k *keeper) waitsFor(w who) Wait {
	k.mu.Lock()
	defer k.mu.Unlock()
	switch {
	case k.problem != "":
		return Wait{} // it is about to be refused
	case k.barred:
		return Wait{For: WaitUpdate}
	case k.running == nil || k.closed:
		return Wait{For: WaitDsh}
	case k.comes(w.preset()):
		return Wait{For: WaitJoining}
	case len(k.active) == 0:
		return Wait{For: WaitDsh}
	}
	var others []int64
	for w := range k.active {
		others = append(others, w.whale)
	}
	slices.Sort(others)
	return Wait{For: WaitOthers, Whales: slices.Compact(others)}
}

func (k *keeper) admit(w who) (pass, verdict) {
	switch {
	case k.problem != "":
		return pass{}, refused
	case k.running == nil || k.closed || k.barred:
		return pass{}, wait
	}
	i := slices.IndexFunc(k.running.Presets, func(p Preset) bool { return p.Name == w.preset() })
	if i < 0 {
		if !k.comes(w.preset()) {
			k.needs[w.preset()] = true
		}
		return pass{}, wait
	}
	p := k.running.Presets[i]
	if !k.active[w] && k.dirty() && len(k.needs) > 0 && (w.task != 0 || !k.tasksAtWork()) {
		return pass{}, wait
	}
	k.active[w] = true
	return pass{k.gen, p}, goAhead
}

// bar keeps everything new from starting, or lets it again.
func (k *keeper) bar(on bool) {
	k.mu.Lock()
	k.barred = on
	k.mu.Unlock()
	k.tellKept()
}

func (k *keeper) isBarred() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.barred
}

func (k *keeper) tasksAtWork() bool {
	for w := range k.active {
		if w.task != 0 {
			return true
		}
	}
	return false
}

// hold marks a session busy without asking: dsh began something by itself.
func (k *keeper) hold(w who) {
	k.mu.Lock()
	k.active[w] = true
	k.mu.Unlock()
	k.tellKept()
}

func (k *keeper) leave(w who) {
	k.mu.Lock()
	delete(k.active, w)
	k.mu.Unlock()
	k.restartIfDue()
	k.tellKept()
}

// takeResident says whether dsh has to be given this text for a preset, and
// counts on whoever asks to do so.
func (k *keeper) takeResident(preset, text string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if had, ok := k.resident[preset]; ok && had == text {
		return false
	}
	k.resident[preset] = text
	return true
}

func (k *keeper) forgetResident(preset string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.resident, preset)
}

// waitsForRest says that dsh is to be set up anew once everybody is at rest.
func (k *keeper) waitsForRest() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.running != nil && !k.closed && k.dirty() && k.newcomers() == nil && len(k.active) > 0
}

// why gives the problem that keeps dsh from being started.
func (k *keeper) why() Problem {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.problem
}

// dirty says whether the running dsh has an old setup. What is resident, and what
// a whale may do, change without a restart.
func (k *keeper) dirty() bool {
	return k.force || !reflect.DeepEqual(bare(k.wanted), bare(*k.running))
}

// bare is a setup without what changes while dsh runs. See giveResident and
// givePermission for how it does.
func bare(s Setup) Setup {
	s.Presets = slices.Clone(s.Presets)
	for i := range s.Presets {
		s.Presets[i].Resident, s.Presets[i].Permission = "", ""
	}
	return s
}

// newcomers gives the whales the running dsh does not have, when they are all
// that is new. Those it takes up while the others go on.
func (k *keeper) newcomers() []Preset {
	if k.running == nil || k.force || k.apart {
		return nil
	}
	// dsh with no whale runs with a stand-in, which only a start takes away.
	if len(k.running.Presets) == 0 {
		return nil
	}
	sort := func(ps, there []Preset) (in, out []Preset) {
		for _, p := range ps {
			if slices.ContainsFunc(there, func(o Preset) bool { return o.Name == p.Name }) {
				in = append(in, p)
			} else {
				out = append(out, p)
			}
		}
		return in, out
	}
	old, have := k.wanted, *k.running
	var fresh []Preset
	old.Presets, fresh = sort(k.wanted.Presets, k.running.Presets)
	// One that was deleted may stay in dsh until the next restart.
	have.Presets, _ = sort(k.running.Presets, k.wanted.Presets)
	if !reflect.DeepEqual(bare(old), bare(have)) {
		return nil
	}
	return fresh
}

// comes says that a preset is about to join the running dsh.
func (k *keeper) comes(preset string) bool {
	return slices.ContainsFunc(k.newcomers(), func(p Preset) bool { return p.Name == preset })
}

// join gives the running dsh the whales it does not have yet, on the keeper's
// goroutine.
func (k *keeper) join() {
	for {
		k.mu.Lock()
		fresh := k.newcomers()
		if len(fresh) == 0 || k.closed || k.shutting {
			k.joining = false
			k.mu.Unlock()
			k.restartIfDue()
			k.tellKept()
			return
		}
		p, gen := fresh[0], k.gen
		ctx, cancel := k.e.timeout(k.e.cfg.StartTimeout)
		k.giveIn = cancel
		k.mu.Unlock()
		err := k.e.cfg.Harness.AddPreset(ctx, p)
		cancel()
		k.mu.Lock()
		still := k.running != nil && k.gen == gen
		switch {
		case !still || k.shutting:
			// The next one starts with it.
		case err == nil:
			now := *k.running
			now.Presets = append(slices.Clone(now.Presets), p)
			slices.SortFunc(now.Presets, func(a, b Preset) int { return compareNames(a.Name, b.Name) })
			k.running, k.resident[p.Name] = &now, p.Resident
		default:
			k.apart = true
			if !errors.Is(err, ErrGone) {
				k.e.log(fmt.Errorf("engine: whale %d takes a restart of dsh: %w", p.whale, err))
			}
		}
		k.mu.Unlock()
		// It asks again, and is let in or counts as one that needs the restart.
		for _, c := range k.e.everyone() {
			if c.whale == p.whale {
				c.post(c.cameUp)
			}
		}
	}
}

// look sees to it that a whale can take a look, with a preset next to its own. It
// joins the running dsh as a new whale does.
func (k *keeper) look(whaleID int64) error {
	k.mu.Lock()
	had := k.looking[whaleID]
	k.looking[whaleID] = true
	k.mu.Unlock()
	if had {
		return nil
	}
	return k.changed(k.e.ctx)
}

func (k *keeper) looks(whaleID int64) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.looking[whaleID]
}

// changed reads the whales again and restarts dsh if that takes a new setup,
// now or when all of them are at rest.
func (k *keeper) changed(ctx context.Context) error {
	k.building.Lock()
	defer k.building.Unlock()
	s, err := k.e.setup(ctx)
	if err != nil {
		return err
	}
	k.mu.Lock()
	k.wanted = s
	k.mu.Unlock()
	k.restartIfDue()
	return nil
}

// restartIfDue sees to it that dsh gets the wanted setup: at once for a whale
// that is new, and for anything else when all are at rest.
func (k *keeper) restartIfDue() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.running == nil || k.closed || k.joining || !k.dirty() {
		return
	}
	if len(k.newcomers()) > 0 {
		k.joining = true
		k.post(k.join)
		return
	}
	if len(k.active) > 0 {
		return
	}
	k.closed = true
	k.post(k.start)
}

// start brings dsh up, on the keeper's goroutine.
func (k *keeper) start() {
	k.mu.Lock()
	shutting := k.shutting
	k.mu.Unlock()
	if shutting {
		return
	}
	if err := k.changed(k.e.ctx); err != nil {
		k.again(err)
		return
	}
	k.mu.Lock()
	setup := k.wanted
	k.running, k.closed, k.force, k.busy, k.fell = nil, true, false, true, nil
	ctx, cancel := k.e.timeout(k.e.cfg.StartTimeout)
	k.giveIn = cancel
	k.mu.Unlock()
	for _, c := range k.e.pod() {
		k.e.tools.Disconnect(c.whale)
	}
	k.e.relay.HangUp()
	err := k.e.cfg.Harness.Start(ctx, setup)
	cancel()
	k.mu.Lock()
	k.busy = false
	shuttingNow, asked := k.shutting, k.force
	if err == nil {
		// It may have come up and ended before Start was back.
		err = k.fell
	}
	if err == nil {
		k.running, k.closed, k.apart, k.upSince = &setup, false, false, k.e.now()
		k.gen++
		clear(k.needs)
		clear(k.resident)
		for _, p := range setup.Presets {
			k.resident[p.Name] = p.Resident
		}
	}
	k.mu.Unlock()
	if err == nil {
		k.e.connectorsForgotten()
		k.e.sweepFolders(setup)
		k.e.RefreshModels()
	}
	if err != nil && shuttingNow {
		return
	}
	if err != nil && asked {
		// Somebody asked for another try during this one. What came of it may be
		// about how things were before that.
		k.e.log(fmt.Errorf("engine: start dsh: %w", err))
		k.post(k.start)
		return
	}
	if errors.Is(err, ErrOtherOperator) {
		k.e.leaveOperator(err)
		k.post(k.start)
		return
	}
	if err != nil {
		var known *StartError
		if errors.As(err, &known) {
			k.giveUp(known.Problem, known.Detail)
		} else {
			k.again(err)
		}
		return
	}
	k.e.health.clear(0, NotInstalled, NotFound, UnknownVersion, Broken, SignedOut)
	for _, p := range setup.Presets {
		k.e.health.clear(p.whale, WhaleBroken)
	}
	// Each one that comes to rest sees whether the setup has changed meanwhile.
	for _, c := range k.e.everyone() {
		c.post(c.cameUp)
	}
}

// gone hears from the reader of signals that the process ended by itself.
func (k *keeper) gone(detail string) {
	ended := fmt.Errorf("dsh ended: %s", detail)
	k.mu.Lock()
	if k.busy {
		k.fell = ended
	}
	if k.running == nil {
		k.mu.Unlock()
		return
	}
	k.running, k.closed = nil, true
	clear(k.active)
	if k.e.now().Sub(k.upSince) >= k.e.cfg.StableAfter {
		k.tries = 0
	}
	k.mu.Unlock()
	for _, c := range k.e.everyone() {
		c.post(c.wentDown)
	}
	k.post(func() { k.again(ended) })
}

// again tries once more after a while, a few times.
func (k *keeper) again(err error) {
	k.e.log(fmt.Errorf("engine: start dsh: %w", err))
	k.mu.Lock()
	k.tries++
	n := k.tries
	k.mu.Unlock()
	if n > len(k.e.cfg.Restarts) {
		k.giveUp(Broken, err.Error())
		return
	}
	stop := k.e.cfg.Clock.AfterFunc(k.e.cfg.Restarts[n-1], func() { k.post(k.start) })
	k.mu.Lock()
	k.noRetry = stop
	k.mu.Unlock()
}

func (k *keeper) giveUp(p Problem, detail string) {
	k.mu.Lock()
	k.problem = p
	k.mu.Unlock()
	k.e.health.report(p, 0, detail)
	k.e.relay.HangUp()
	for _, c := range k.e.everyone() {
		c.post(c.cameUp)
	}
}

// retry is the user pressing try again. It restarts dsh even if it runs.
func (k *keeper) retry() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.noRetry()
	k.noRetry = func() {}
	k.problem, k.tries, k.force = "", 0, true
	k.e.desk.refit() // the user may have changed dsh
	switch {
	case k.busy:
	case k.running == nil:
		k.post(k.start)
	case !k.closed && len(k.active) == 0:
		k.closed = true
		k.post(k.start)
	}
}

// isUp says whether a process is still the running one, as far as is known.
func (k *keeper) isUp(gen int) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.running != nil && k.gen == gen
}

// proven says that dsh did a whole turn, so that a later crash is a new story.
func (k *keeper) proven() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.tries = 0
}

// shut ends the keeper and waits for a Start under way to give in.
func (k *keeper) shut() {
	k.mu.Lock()
	k.shutting = true
	k.noRetry()
	k.giveIn()
	k.mu.Unlock()
	k.close()
	<-k.done
}

func presetName(whaleID int64) string { return fmt.Sprintf("whale-%d", whaleID) }

// preset is the name of the one a conversation runs with.
func (w who) preset() string {
	switch {
	case w.look:
		return presetName(w.whale) + "-look"
	case w.task != 0:
		return presetName(w.whale) + "-task"
	}
	return presetName(w.whale)
}

// taskOf makes the preset of the long tasks of a whale out of that of its chat.
// Those in its folder see what is resident of the whale, and not what is about the
// chat alone.
func (e *Engine) taskOf(p Preset, w whale.Whale, core memory.Core) Preset {
	p.Name, p.Persona, p.Task = presetName(w.ID)+"-task", TaskPersonaText(), true
	p.ToolsURL, p.KitURL = tools.URL(e.toolsURL, tools.ForTask, tools.Standing), tools.URL(e.toolsURL, tools.ForTask, tools.OnDemand)
	p.Resident = TaskResidentText(w, core, e.cfg.Location)
	return p
}

// lookOf makes the preset with which a whale only looks out of the one of its
// tasks. It knows the same and is told apart by its token: the tools of ours and
// the connectors do nothing for that one that changes anything, and dsh has none
// that would.
func (e *Engine) lookOf(ctx context.Context, p Preset) (Preset, error) {
	p.Name = who{whale: p.whale, look: true}.preset()
	p.Look, p.Permission, p.Computer, p.ToolsToken = true, whale.PermissionReadOnly, false, e.lookToken(p.whale)
	return p, e.plugIn(ctx, &p)
}

// fingerprint is what a session is told apart by: who the whale is, and the
// tools it was shown when the session began. Those it loads do not count, see
// tools.Server.Fingerprint.
func (e *Engine) fingerprint(p Preset) string {
	whom := tools.ForChat
	if p.Task {
		whom = tools.ForTask
	}
	h := sha256.Sum256([]byte(e.tools.Fingerprint(whom) + "\n" + p.Persona))
	return hex.EncodeToString(h[:])
}

// whaleDir is where a whale works.
func (e *Engine) whaleDir(whaleID int64) string {
	return filepath.Join(e.cfg.Dir, "whales", fmt.Sprint(whaleID))
}

// setup reads what dsh has to be configured with.
func (e *Engine) setup(ctx context.Context) (Setup, error) {
	all, err := e.whales.Whales(ctx, true)
	if err != nil {
		return Setup{}, err
	}
	operates, err := e.operates(ctx)
	if err != nil {
		return Setup{}, err
	}
	usable := e.canOperate()
	shown := slices.DeleteFunc(slices.Clone(all), func(w whale.Whale) bool { return w.Hidden })
	var s Setup
	for _, w := range all {
		dir := e.whaleDir(w.ID)
		if err := os.MkdirAll(filepath.Join(dir, InboxDir), 0o755); err != nil {
			return Setup{}, err
		}
		core, err := e.memories.Core(ctx, w.ID)
		if err != nil {
			return Setup{}, err
		}
		if err := os.MkdirAll(e.installedDir(), 0o700); err != nil {
			return Setup{}, err
		}
		p := Preset{
			Name: presetName(w.ID), Persona: PersonaText(w.Primary), ToolsURL: e.toolsURL, KitURL: tools.KitURL(e.toolsURL), ToolsToken: e.token(w.ID),
			Permission: w.Permission, Dir: dir, Resident: ResidentText(w, shown, core, e.cfg.Location), whale: w.ID,
			SkillDirs: []string{e.installedDir()}, Computer: usable && operates(w.ID),
		}
		if err := e.plugIn(ctx, &p); err != nil {
			return Setup{}, err
		}
		t := e.taskOf(p, w, core)
		s.Presets = append(s.Presets, p, t)
		if e.keeper.looks(w.ID) {
			look, err := e.lookOf(ctx, t)
			if err != nil {
				return Setup{}, err
			}
			s.Presets = append(s.Presets, look)
		}
	}
	// The order in the list is not part of the setup.
	slices.SortFunc(s.Presets, func(a, b Preset) int { return compareNames(a.Name, b.Name) })
	return s, nil
}

func compareNames(a, b string) int {
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	if a < b {
		return -1
	}
	return 1
}

// presets gives a whale as dsh is to have it and as the running one has it, in
// its chat. The zero Preset stands for not at all.
func (k *keeper) presets(whaleID int64) (wanted, running Preset) {
	k.mu.Lock()
	defer k.mu.Unlock()
	find := func(s Setup) Preset {
		if i := slices.IndexFunc(s.Presets, func(p Preset) bool { return p.whale == whaleID && !p.Look && !p.Task }); i >= 0 {
			return s.Presets[i]
		}
		return Preset{}
	}
	if k.running != nil {
		running = find(*k.running)
	}
	return find(k.wanted), running
}

// computerDiffers says whether other whales control the computer than should.
func (k *keeper) computerDiffers() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	var running Setup
	if k.running != nil {
		running = *k.running
	}
	who := func(s Setup) (ids []int64) {
		for _, p := range s.Presets {
			if p.Computer {
				ids = append(ids, p.whale)
			}
		}
		return ids
	}
	return !slices.Equal(who(k.wanted), who(running))
}

// toolsOf gives the tools a whale is to have of a connector.
func (p Preset) toolsOf(name string) []string {
	var out []string
	for _, t := range p.ConnectorTools {
		if strings.HasPrefix(t, connector.ToolName(name, "")) {
			out = append(out, t)
		}
	}
	return out
}

// sameConnector tells whether a whale has a connector the way it should.
func sameConnector(wanted, running Preset, name string) bool {
	row := func(p Preset) int {
		return slices.IndexFunc(p.Connectors, func(r connector.Row) bool { return r.Config.ServerName == name })
	}
	i, j := row(wanted), row(running)
	return i >= 0 && j >= 0 && reflect.DeepEqual(wanted.Connectors[i], running.Connectors[j]) &&
		slices.Equal(wanted.toolsOf(name), running.toolsOf(name))
}
