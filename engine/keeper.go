package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/liustack/mywhale/memory"
)

// keeper owns the dsh process. Whales ask it before they start anything, and
// say when they are at rest, so that a restart never cuts one off.
type keeper struct {
	e *Engine
	*actor

	// building orders the reads of the wanted setup.
	building sync.Mutex

	mu       sync.Mutex
	wanted   Setup
	running  *Setup // nil while dsh is down
	gen      int    // counts the processes that came up
	closed   bool   // a restart is on its way, nobody may start
	busy     bool   // Start is being called
	fell     error  // the process ended while Start was being called
	shutting bool   // the engine closes, start nothing more
	force    bool   // restart even for the same setup
	active   map[int64]bool
	// needs are whales the running dsh does not know. While there are any the
	// others start nothing new, or a busy pod would keep them out for good.
	needs   map[int64]bool
	problem Problem // why it is not tried any more
	tries   int     // starts in a row that came to nothing
	upSince time.Time
	noRetry func() // keeps the next try from happening
	giveIn  func() // cancels the Start under way
}

func newKeeper(e *Engine) *keeper {
	return &keeper{e: e, actor: newActor(), closed: true, active: map[int64]bool{}, needs: map[int64]bool{}, noRetry: func() {}, giveIn: func() {}}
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

// enter asks to start something for a whale. After goAhead the whale counts as
// busy until leave.
func (k *keeper) enter(whaleID int64) (pass, verdict) {
	k.mu.Lock()
	p, v := k.admit(whaleID)
	k.mu.Unlock()
	if v == wait {
		k.restartIfDue()
	}
	return p, v
}

func (k *keeper) admit(whaleID int64) (pass, verdict) {
	switch {
	case k.problem != "":
		return pass{}, refused
	case k.running == nil || k.closed:
		return pass{}, wait
	}
	i := slices.IndexFunc(k.running.Presets, func(p Preset) bool { return p.Name == presetName(whaleID) })
	if i < 0 {
		k.needs[whaleID] = true
		return pass{}, wait
	}
	if !k.active[whaleID] && k.dirty() && len(k.needs) > 0 {
		return pass{}, wait
	}
	k.active[whaleID] = true
	return pass{k.gen, k.running.Presets[i]}, goAhead
}

// hold marks a whale busy without asking: dsh began something by itself.
func (k *keeper) hold(whaleID int64) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.active[whaleID] = true
}

func (k *keeper) leave(whaleID int64) {
	k.mu.Lock()
	delete(k.active, whaleID)
	k.mu.Unlock()
	k.restartIfDue()
}

// dirty says whether the running dsh has an old setup. What is resident
// changes without a restart.
func (k *keeper) dirty() bool {
	bare := func(s Setup) []Preset {
		ps := slices.Clone(s.Presets)
		for i := range ps {
			ps[i].Resident = ""
		}
		return ps
	}
	return k.force || !reflect.DeepEqual(bare(k.wanted), bare(*k.running))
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

func (k *keeper) restartIfDue() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.running == nil || k.closed || !k.dirty() || len(k.active) > 0 {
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
	err := k.e.cfg.Harness.Start(ctx, setup)
	cancel()
	k.mu.Lock()
	k.busy = false
	shuttingNow := k.shutting
	if err == nil {
		// It may have come up and ended before Start was back.
		err = k.fell
	}
	if err == nil {
		k.running, k.closed, k.upSince = &setup, false, k.e.now()
		k.gen++
		clear(k.needs)
	}
	k.mu.Unlock()
	if err != nil && shuttingNow {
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
	k.e.health.clear(0, NotInstalled, UnknownVersion, Broken, SignedOut)
	// Each one that comes to rest sees whether the setup has changed meanwhile.
	for _, c := range k.e.pod() {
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
	for _, c := range k.e.pod() {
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
	for _, c := range k.e.pod() {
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

// sessionShape is part of what a session is told apart by. Raise it when the
// tools change in a way an old session would trip over.
const sessionShape = "1"

func fingerprint(persona string) string {
	h := sha256.Sum256([]byte(sessionShape + "\n" + persona))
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
	var s Setup
	for _, w := range all {
		dir := e.whaleDir(w.ID)
		if err := os.MkdirAll(filepath.Join(dir, "inbox"), 0o755); err != nil {
			return Setup{}, err
		}
		core, err := e.memories.Core(ctx, w.ID)
		if err != nil {
			return Setup{}, err
		}
		p := Preset{
			Name: presetName(w.ID), Persona: PersonaText(w), ToolsURL: e.toolsURL, ToolsToken: e.token(w.ID),
			Permission: w.Permission, Dir: dir, Resident: memory.RenderCore(core),
		}
		for _, f := range w.Folders {
			// dsh does not come up at all for a folder that is not there.
			if info, err := os.Stat(f); err != nil || !info.IsDir() {
				e.log(fmt.Errorf("engine: folder of whale %d left out: %s", w.ID, f))
				continue
			}
			p.Folders = append(p.Folders, f)
		}
		s.Presets = append(s.Presets, p)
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
