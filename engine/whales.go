package engine

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/tools/toolname"
	"github.com/liustack/mywhale/whale"
)

// WhaleState is what a whale is up to, and what its portrait shows.
type WhaleState string

const (
	Idle     WhaleState = "idle"
	Thinking WhaleState = "thinking"
	Working  WhaleState = "working" // using a tool, or a command of its runs
	Waiting  WhaleState = "waiting" // for the user to decide or answer
	Blocked  WhaleState = "blocked" // cut off by an error, or kept from starting
	Done     WhaleState = "done"    // finished something the user has not seen
)

// Status is a whale at this moment.
type Status struct {
	State WhaleState
	// Doing is the tool call under way, for Working. Jobs are the commands it
	// left running, when there is none. Task is the title of a long task at
	// work, when the chat itself has nothing under way.
	Doing string
	Task  string
	Jobs  []string
	// Answering says that the whale is at something in the chat itself and waits for
	// nobody. State can be about more: a long task at work, a question of it, a
	// command left running.
	Answering bool
	// Drafting is the call that writes or changes a file, in the form of Doing, while
	// the model is still writing out what goes into it.
	Drafting string
	// Stopping holds from the press of the stop button until everything is
	// known to have ended.
	Stopping bool
	// Wait is what a message has to wait for before the whale gets it.
	Wait Wait
	// Retry is about a try that failed, until one gets through.
	Retry Retry
	// Door is why what came in for the whale, as a long task it follows ending,
	// has not begun a turn of its own yet.
	Door Door
}

// Retry says that the model did not answer and is being asked once more.
type Retry struct {
	Problem      Problem // what went wrong, empty when nothing did
	Attempt, Max int
}

// WaitFor is what something has to wait for before it can begin.
type WaitFor string

const (
	// WaitOthers is for whales that are at something. dsh has to be set up
	// anew first, and that would cut them off.
	WaitOthers WaitFor = "others"
	// WaitJoining is for dsh to take up a whale that is new, which takes a few
	// seconds and nobody else's time.
	WaitJoining WaitFor = "joining"
	WaitDsh     WaitFor = "dsh"     // it is being started
	WaitTidying WaitFor = "tidying" // the whale puts its memories in order
	WaitUpdate  WaitFor = "update"  // nothing starts any more, see Engine.Hold
	// WaitFolder is for a long task: another one, Wait.Task, changes the folder it
	// is to change. It begins once that one stops working.
	WaitFolder WaitFor = "folder"
	// WaitComputer is for the whale in Whales, or its long task in Task, to be done
	// with the computer. It is the one of these that keeps a turn under way, not a
	// message.
	WaitComputer WaitFor = "computer"
)

// Wait says why something has not begun. It is empty when nothing is in the
// way.
type Wait struct {
	For    WaitFor
	Whales []int64 // for WaitOthers and WaitComputer, by number. The whale itself can be among them.
	Task   int64   // for WaitFolder and WaitComputer
}

func (c *conversation) waitsFor() Wait {
	switch {
	case len(c.outbox) == 0:
		return c.e.console.waitsFor(c.who())
	case c.round != nil || c.compacting:
		return Wait{For: WaitTidying}
	case c.kept:
		return c.e.keeper.waitsFor(c.who())
	}
	return Wait{}
}

// status decides the state. The first rule that fits counts: what needs the
// user comes before what the whale is doing, and that before what is over.
func (c *conversation) currentStatus() Status {
	s := Status{State: Idle, Stopping: c.stopping != nil && !c.stopping.silent, Wait: c.waitsFor(), Door: c.door()}
	asks, at := c.e.tasksOf(c.whale)
	visible := c.turn != nil && !c.turn.hidden
	if visible {
		s.Retry, s.Drafting = c.turn.retry, c.turn.drafting
		for _, k := range c.turn.order {
			if !k.done && !toolname.Loads(k.tool) {
				s.Doing = k.String()
			}
		}
	}
	if s.Doing == "" && len(c.jobs) > 0 {
		s.Jobs = c.jobNames()
	}
	toSend := len(c.outbox) > 0 || c.sending != nil
	s.Answering = visible || toSend || c.awaiting != "" && c.round == nil
	switch {
	case len(c.asks) > 0 || asks:
		s.State, s.Doing, s.Jobs = Waiting, "", nil
		s.Answering = s.Answering && len(c.asks) == 0
	case toSend && c.turn == nil && c.e.health.toolless(c.whale), c.cutShort, c.e.health.has(WakeStuck, c.whale):
		s.State, s.Doing, s.Jobs, s.Answering = Blocked, "", nil, false
	case s.Doing != "", len(s.Jobs) > 0:
		s.State = Working
	case s.Answering:
		s.State = Thinking
	case at != "":
		s.State, s.Task = Working, at
	case c.unseen:
		s.State = Done
	}
	return s
}

// tasksOf says whether a long task of the whale waits for the user, and gives
// the title of one that is at work.
func (e *Engine) tasksOf(whaleID int64) (asks bool, at string) {
	first := int64(0)
	e.workStates.Range(func(_, v any) bool {
		s := v.(workState)
		switch {
		case s.whale != whaleID, s.look: // a trial does nothing of the whale's work
		case s.phase == task.AwaitingApproval, s.phase == task.AwaitingAnswer:
			asks = true
		case s.phase == task.Running && (first == 0 || s.task < first):
			first, at = s.task, s.title
		}
		return true
	})
	return asks, at
}

func (h *health) has(p Problem, whaleID int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.items[healthKey{p, whaleID}]
	return ok
}

// publish tells the interface when the state has changed.
func (c *conversation) publish() {
	if c.work != nil {
		c.publishWork()
		return
	}
	if at, had := c.at(), atRest; true {
		if v, ok := c.e.chatsAt.Swap(c.who(), at); ok {
			had = v.(BusyWith)
		}
		if at != had {
			defer c.e.noteBusy()
		}
	}
	s := c.currentStatus()
	if _, known := c.e.statuses.Load(c.whale); known && sameStatus(s, c.status) {
		return
	}
	c.status = s
	c.e.statuses.Store(c.whale, s)
	c.e.events.emit(Event{Kind: StatusChanged, WhaleID: c.whale, Status: &s})
}

func sameStatus(a, b Status) bool { return reflect.DeepEqual(a, b) }

// Whale is a whale as the list shows it.
type Whale struct {
	ID         int64
	Name       string
	Duty       string
	NameByUser bool // or else by a whale, or made from what the user said first
	DutyByUser bool // or else in the words of a whale, or nobody's when empty
	// DutyKind and DoneWhen are how the goal counts, see whale.Whale.
	DutyKind     whale.DutyKind
	DoneWhen     string
	CountsByUser bool
	// ReachedAt is when the user agreed that the goal is done, zero while not.
	ReachedAt  time.Time
	Look       Look
	Primary    bool
	Pinned     bool
	Hidden     bool // wrapped up, see Engine.WrapUp
	Notify     bool
	Permission Permission
	Model      ModelChoice // of its own, zero for the one of Models
	// Folders are those the user added for it. Its long tasks may change them
	// without asking, see Engine.Folders.
	Folders  []string
	Computer bool   // the user lets it control the computer, see Engine.Computer
	Dir      string // its own
	Status   Status
	// LastText is the newest thing that was said in the chat, on one line. When
	// the newest line is not something said, Last has it instead, for the
	// interface to put into words.
	LastText string
	Last     *Message
	LastAt   time.Time
	Unread   int
	Waiting  int // things that wait for the user, without those they put off, Halted among them
	PutOff   int // things the user put off, which hold up the work all the same
	// StoppedRoutines are those that stopped when it was wrapped up. Ask whether
	// they go on once it is no longer Hidden, see Engine.SettleRoutines.
	StoppedRoutines int
}

// Whales lists the whales in the order to show them.
func (e *Engine) Whales(ctx context.Context, hidden bool) ([]Whale, error) {
	all, err := e.whales.Whales(ctx, hidden)
	if err != nil {
		return nil, err
	}
	sums, err := e.whales.Summaries(ctx)
	if err != nil {
		return nil, err
	}
	waiting, later, err := e.approvals.PendingCounts(ctx)
	if err != nil {
		return nil, err
	}
	halted, err := e.halted(ctx)
	if err != nil {
		return nil, err
	}
	for _, k := range halted {
		if k.Later.IsZero() {
			waiting[k.WhaleID]++
		} else {
			later[k.WhaleID]++
		}
	}
	operates, err := e.operates(ctx)
	if err != nil {
		return nil, err
	}
	stopped, err := e.routines.Stopped(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Whale, len(all))
	for i, w := range all {
		out[i] = e.viewWhale(w)
		out[i].StoppedRoutines = stopped[w.ID]
		out[i].Computer = operates(w.ID)
		sum := sums[w.ID]
		out[i].LastText, out[i].LastAt, out[i].Unread, out[i].Waiting = sum.Text, sum.At, sum.Unread, waiting[w.ID]
		out[i].PutOff = later[w.ID]
		if out[i].Last, err = e.unsaid(ctx, sum.MessageID, sum.Kind); err != nil {
			return nil, err
		}
		if out[i].Last != nil {
			out[i].LastText = ""
		}
	}
	return out, nil
}

// unsaid gives the newest message of a list when it is not something said, and
// nil when it is.
func (e *Engine) unsaid(ctx context.Context, id int64, kind Kind) (*Message, error) {
	switch kind {
	case whale.KindSystem, whale.KindTask, whale.KindRoutine, whale.KindOffer, whale.KindWay, whale.KindTrial, whale.KindHandoff, whale.KindApproval:
	default:
		return nil, nil
	}
	m, err := e.Message(ctx, id)
	if errors.Is(err, whale.ErrMessageNotFound) {
		return nil, nil // its whale was deleted at this moment
	}
	return &m, err
}

func (e *Engine) viewWhale(w whale.Whale) Whale {
	out := Whale{
		ID: w.ID, Name: w.Name, Duty: w.Duty, NameByUser: w.NameByUser, DutyByUser: w.DutyByUser,
		DutyKind: w.DutyKind, DoneWhen: w.DoneWhen, CountsByUser: w.CountsByUser, ReachedAt: w.ReachedAt,
		Look: w.Look, Primary: w.Primary, Pinned: w.Pinned, Hidden: w.Hidden,
		Notify: w.Notify, Permission: w.Permission, Model: w.Model, Folders: w.Folders, Dir: e.whaleDir(w.ID), Status: Status{State: Idle},
	}
	if s, ok := e.statuses.Load(w.ID); ok {
		out.Status = s.(Status)
	}
	return out
}

type (
	// NewWhale is what a whale is made from.
	NewWhale = whale.NewWhale
	// WhaleUpdate changes the fields that are not nil.
	WhaleUpdate = whale.WhaleUpdate
)

var (
	// ErrFolder refuses a folder that cannot be handed to a whale.
	ErrFolder = errors.New("engine: not a folder with an absolute path")
	// ErrOwnFolder refuses the folders of the application, what is in them and
	// what lies around them, such as the whole home folder. A whale that could
	// write there could agree to its own requests, and dsh does not start with
	// one. A narrower folder will do.
	ErrOwnFolder = errors.New("engine: the folder holds the records of the application")
)

// Folder is one of the user that whales may change besides their own.
type Folder struct {
	Path string
	// WhaleIDs are the whales it was added for. Their long tasks may change it,
	// and those of no other whale.
	WhaleIDs []int64
}

// Folders lists the folders added for whales, by path. A whale does not write
// to one itself: it starts a long task there. A whale that asks before every
// change asks there too.
func (e *Engine) Folders(ctx context.Context) ([]Folder, error) {
	all, err := e.whales.Whales(ctx, true)
	if err != nil {
		return nil, err
	}
	by := map[string][]int64{}
	for _, w := range all {
		for _, f := range w.Folders {
			if real, err := e.usable(f); err == nil {
				f = real // two ways to write it are one folder
			}
			by[f] = append(by[f], w.ID)
		}
	}
	out := make([]Folder, 0, len(by))
	for _, path := range slices.Sorted(maps.Keys(by)) {
		out = append(out, Folder{path, by[path]})
	}
	return out, nil
}

// usable gives the path of a folder without links, if whales can be let in.
func (e *Engine) usable(folder string) (string, error) {
	real, err := realFolder(folder)
	if err != nil {
		return "", fmt.Errorf("%w: %s", ErrFolder, folder)
	}
	for _, dir := range []string{e.cfg.Dir, cmp.Or(e.cfg.Records, e.cfg.Dir)} {
		own, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return "", err
		}
		if within(real, own) || within(own, real) {
			return "", fmt.Errorf("%w: %s", ErrOwnFolder, folder)
		}
	}
	return real, nil
}

// Private reports whether a path is one of the application's own, or in one of
// them. What whales have in their folders is not, and neither is what is in the
// copies their tasks work in: it is their work, and goes from one to another.
func (e *Engine) Private(path string) bool {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false // there is nothing
	}
	for _, dir := range []string{e.cfg.Dir, cmp.Or(e.cfg.Records, e.cfg.Dir)} {
		own, err := filepath.EvalSymlinks(dir)
		if err != nil || !within(real, own) {
			continue
		}
		for _, work := range []string{"whales", "copies"} {
			if rel, err := filepath.Rel(filepath.Join(own, work), real); err == nil && !strings.HasPrefix(rel, "..") && strings.Contains(rel, "/") {
				return false
			}
		}
		return true
	}
	return false
}

func (e *Engine) checkFolders(folders []string) error {
	for _, f := range folders {
		if err := checkFolder(f); err != nil {
			return err
		}
		if _, err := e.usable(f); err != nil {
			return err
		}
	}
	return nil
}

func checkFolder(f string) error {
	if info, err := os.Lstat(f); !filepath.IsAbs(f) || err != nil || !info.IsDir() {
		return fmt.Errorf("%w: %s", ErrFolder, f)
	}
	return nil
}

// CreateWhale adds a whale. The first one is the primary whale. It can be
// talked to right away. If others are at work, its first message waits for
// dsh to be restarted once they are done.
func (e *Engine) CreateWhale(ctx context.Context, n NewWhale) (Whale, error) {
	if err := e.checkFolders(n.Folders); err != nil {
		return Whale{}, err
	}
	if !e.isOpen() {
		return Whale{}, ErrClosed
	}
	w, err := e.whales.CreateWhale(ctx, n)
	if err != nil {
		return Whale{}, err
	}
	if _, err := e.conversation(w.ID); err == nil {
		return e.viewWhale(w), nil // made before, see NewWhale.Key
	}
	if err := e.addProgress(ctx, w.ID); err != nil {
		return Whale{}, err
	}
	if err := e.adopt(newConversation(e, w.ID)); err != nil {
		return Whale{}, err
	}
	e.placeSkills(w.ID)
	err = e.whalesChanged(ctx)
	return e.viewWhale(w), err
}

// UpdateWhale changes a whale for the user. It hears of a new name or duty with
// the next message, in the session it has. A new permission is in force at once
// for a whale at rest, and otherwise when its turn is over. What it has asked the
// user before then stays with them. A new model is in force in the same way.
func (e *Engine) UpdateWhale(ctx context.Context, id int64, u WhaleUpdate) error {
	if u.Folders != nil {
		if err := e.checkFolders(*u.Folders); err != nil {
			return err
		}
	}
	if err := e.whales.UpdateWhale(ctx, id, u); err != nil {
		return err
	}
	err := e.whalesChanged(ctx)
	if u.Permission != nil {
		for _, c := range e.everyone() {
			if c.whale == id {
				c.post(c.next)
			}
		}
	}
	if u.Model != nil {
		e.modelChanged(id)
	}
	return err
}

// SetPrimary makes another whale the primary one.
func (e *Engine) SetPrimary(ctx context.Context, id int64) error {
	if err := e.whales.SetPrimary(ctx, id); err != nil {
		return err
	}
	return e.whalesChanged(ctx)
}

// ReorderWhales sets the order of the list, hidden whales included.
func (e *Engine) ReorderWhales(ctx context.Context, ids []int64) error {
	if err := e.whales.Reorder(ctx, ids); err != nil {
		return err
	}
	e.events.emit(Event{Kind: WhalesChanged})
	return nil
}

func (e *Engine) whalesChanged(ctx context.Context) error {
	e.events.emit(Event{Kind: WhalesChanged})
	if !e.isOpen() {
		return nil // Start reads them
	}
	return e.keeper.changed(ctx)
}

// ErrStillRunning refuses to delete a whale that cannot be stopped.
var ErrStillRunning = errors.New("engine: something the whale started cannot be stopped")

// DeleteWhale stops a whale and removes all records of it. What it spent goes
// on counting without its name. The files in its folder stay: they may be the
// user's, and nothing would bring them back.
func (e *Engine) DeleteWhale(ctx context.Context, id int64) error {
	w, err := e.whales.Whale(ctx, id)
	if err != nil {
		return err
	}
	if w.Primary {
		return whale.ErrPrimaryWhale
	}
	c, err := e.conversation(id)
	if err != nil {
		return err
	}
	var cards []int64 // of what was forwarded to it, which show its answers
	err = c.call(ctx, func() error {
		// While this runs no long task can be added. One that ends in between
		// has nothing left to stop.
		works := e.workers(id)
		for _, w := range works {
			if err := w.call(e.ctx, w.silence); err != nil && !errors.Is(err, ErrClosed) {
				return err
			}
		}
		c.withdraw()
		if err := c.silence(); err != nil {
			return err
		}
		if err := e.dropHandoffs(e.ctx, id); err != nil {
			return err
		}
		if cards, err = e.cardsTo(e.ctx, id); err != nil {
			return err
		}
		for _, w := range works {
			// From here on the records go, so it writes no more.
			w.call(e.ctx, func() error { w.work.closed = true; return nil })
		}
		if err := e.store.write(e.ctx, func(tx *sql.Tx) error {
			for _, remove := range []func(context.Context, *sql.Tx, int64) error{
				e.memories.DeleteWhale, e.approvals.DeleteWhale, e.spending.DeleteWhale, e.tasks.DeleteWhale,
				e.routines.DeleteWhale, e.artifacts.DeleteWhale, e.pages.DeleteWhale, e.originals.DeleteWhale, e.connectors.DeleteWhale, e.store.deleteWhale, e.whales.DeleteWhale,
			} {
				if err := remove(e.ctx, tx, id); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
		for _, w := range works {
			w.call(e.ctx, func() error { w.dismissWork(); return nil })
		}
		c.dismiss()
		return nil
	})
	if err != nil {
		return err
	}
	e.spawn(e.clearOriginals) // those of its tasks have no record left
	e.reshow(cards)
	return e.whalesChanged(ctx)
}

// silence stops the session of a whale that is to be deleted. These are the
// only calls to dsh its goroutines wait for: nothing else may happen to the
// whale any more.
func (c *conversation) silence() error {
	if c.calling != nil {
		c.calling()
	}
	if c.session == nil || c.attached == 0 || c.attached != c.pass.gen ||
		c.turn == nil && c.awaiting == "" && c.sending == nil && len(c.jobs) == 0 {
		if c.work != nil {
			c.outbox = nil
		}
		return nil
	}
	if k := c.work; k != nil && k.atWork() && k.ending == nil {
		// Should the whale be there still in the end, this one was stopped.
		k.ending = &ending{to: task.Stopped, why: Notice{Kind: NoticeStopped}}
		c.outbox = nil
	}
	ctx, cancel := c.e.timeout(c.e.cfg.StopTimeout)
	left, err := c.e.cfg.Harness.Stop(ctx, c.session.SessionID)
	cancel()
	if len(left) > 0 {
		return fmt.Errorf("%w: %s", ErrStillRunning, strings.Join(left, ", "))
	}
	if err != nil && !errors.Is(err, ErrGone) {
		return fmt.Errorf("%w: %w", ErrStillRunning, err)
	}
	return nil
}

// dismiss takes a deleted whale out of everything. Nothing queued behind this
// may touch its records any more.
func (c *conversation) dismiss() {
	e := c.e
	e.mu.Lock()
	delete(e.byWhale, c.whale)
	delete(e.tokens, c.whale)
	delete(e.lookTokens, c.whale)
	e.mu.Unlock()
	c.leaveComputer()
	c.leaveBrowser()
	c.closeSession()
	e.tools.Revoke(c.whale)
	e.sessions.closeWhale(c.whale)
	e.batches.Delete(c.whale)
	e.statuses.Delete(c.whale)
	e.shelfMu.Lock()
	delete(e.shelves, c.whale)
	e.shelfMu.Unlock()
	e.unplug(c.whale)
	e.chatsAt.Delete(c.who())
	for id := range c.asks {
		e.cards.Delete(id)
	}
	e.health.clear(c.whale, urgency...)
	c.ageTimer()
	c.noToolsTimer()
	c.abandon()
	e.keeper.leave(c.who())
}

// Draft gives what the user put into the box of a whale and has not sent, see
// SaveDraft.
func (e *Engine) Draft(ctx context.Context, whaleID int64) (Draft, error) {
	return e.whales.Draft(ctx, whaleID)
}
