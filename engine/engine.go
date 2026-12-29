package engine

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/liustack/sqlite/search"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/artifact"
	"github.com/liustack/mywhale/calendar"
	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/page"
	"github.com/liustack/mywhale/putback"
	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/spend"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

// Config is what an Engine is made of. DB, Harness, Dir and Log must be set.
// Everything else has a default.
type Config struct {
	DB      *sql.DB // opened with Migrations
	Harness Harness
	// Dir is where whales have their folders, absolute. The model is told of
	// them, so nothing private may be in the path.
	Dir string
	// Records is where the application keeps its own things, absolute, when
	// that is not Dir. Whales are not let in there either.
	Records string
	// FirstWhale is the name of the main whale that is made when there is no
	// whale at all, in the language of the user. Empty leaves it at none.
	FirstWhale string
	// FirstGoal is what the main whale is made to look after until the user
	// says otherwise, in their language. Empty for nothing.
	FirstGoal string
	Log       func(error)
	Clock     Clock
	// Notifier and Awake reach out to the system. Without them nothing is
	// shown outside the window, and the computer sleeps when it likes.
	Notifier Notifier
	Awake    Awake
	// Trash moves a file or folder to the Trash of the system, where the user can
	// put it back, and gives where it is now. Without it whales are told that
	// there is none. It must not wait for the engine to close.
	Trash func(path string) (landed string, err error)
	// Look opens a web page a whale made, cut off from everything, and says what came
	// of it. It shows one at a time, and is back as soon as ctx is done, or once it
	// has taken the time that is right for one page. Without it no page is seen, and
	// none is evidence.
	Look func(ctx context.Context, path string) page.Look
	// Operator is the program that controls the computer. Without it no whale does.
	Operator Operator
	// Calendar answers what whales ask of the user's Calendar and Reminders. Without
	// it neither can be connected.
	Calendar calendar.Source
	// Survey opens a file a whale hands over and says how large the picture or
	// the page in it is, 0 when that could not be told in time. shows is false
	// when there is nothing to see of it but its name. Without it nothing is
	// known of any file.
	Survey func(ctx context.Context, path string) (width, height int, shows bool)
	// Skills is the folder where the skills installed on this computer lie, which all
	// agents share. It is only read. Without it whales have those kept in the app.
	Skills string
	// Location is the user's time zone.
	Location *time.Location
	// Serve puts the tools on a local address. The default is a free port of
	// the loopback interface.
	Serve func(http.Handler) (url string, stop func() error, err error)

	// Secrets keeps the keys of connectors, by the numbers of rows in DB: another
	// database needs another place. There is no default, so that nothing gets
	// into the keychain of the user by mistake.
	Secrets connector.Secrets
	// ConnectorEnv is the environment connectors are started with. Nil means
	// that of this process.
	ConnectorEnv []string
	// ConnectorHTTP and Browser are those of connector.Config.
	ConnectorHTTP http.RoundTripper
	Browser       connector.Browser
	// MacOS is the version of the system, by default the one there is.
	MacOS string

	SaveEvery      time.Duration   // how often a reply being written is saved
	StartTimeout   time.Duration   // for dsh to come up
	SendTimeout    time.Duration   // for dsh to take a message or a decision
	StopTimeout    time.Duration   // for Stop to come back
	StopGrace      time.Duration   // for signals that lag behind Stop
	ToolsWait      time.Duration   // before missing tools are reported
	TidyTimeout    time.Duration   // for a round of tidying up
	CompactTimeout time.Duration   // for a compaction
	Restarts       []time.Duration // pauses before each try to start dsh again
	StableAfter    time.Duration   // up this long, a crash is not one in a row

	// The context is compacted at this share of the window or this many
	// tokens, whichever is less.
	ContextShare  float64
	ContextTokens int64
	// A session is replaced after this many failed turns in a row, and once it
	// is this old.
	ErrorsBeforeNew int
	SessionAge      time.Duration
	RecentChars     int // of the last messages, told to a new session

	ProfileChars int // of memories always in view, about the user
	WhaleChars   int // and of each whale
	// The Limits until the user sets others.
	DayTokens, TaskTokens, RunTokens int64
}

func (c Config) withDefaults() Config {
	if c.Clock == nil {
		c.Clock = RealClock{}
	}
	if c.MacOS == "" {
		c.MacOS = systemVersion()
	}
	if c.Location == nil {
		c.Location = time.Local
	}
	c.SaveEvery = cmp.Or(c.SaveEvery, 300*time.Millisecond)
	c.StartTimeout = cmp.Or(c.StartTimeout, time.Minute)
	c.SendTimeout = cmp.Or(c.SendTimeout, 30*time.Second)
	c.StopTimeout = cmp.Or(c.StopTimeout, 15*time.Second)
	c.StopGrace = cmp.Or(c.StopGrace, 2*time.Second)
	c.ToolsWait = cmp.Or(c.ToolsWait, 5*time.Second)
	c.TidyTimeout = cmp.Or(c.TidyTimeout, 5*time.Minute)
	c.CompactTimeout = cmp.Or(c.CompactTimeout, 5*time.Minute)
	if c.Restarts == nil {
		c.Restarts = []time.Duration{time.Second, 5 * time.Second, 30 * time.Second}
	}
	c.StableAfter = cmp.Or(c.StableAfter, time.Minute)
	c.ContextShare = cmp.Or(c.ContextShare, 0.6)
	c.ContextTokens = cmp.Or(c.ContextTokens, 200_000)
	c.ErrorsBeforeNew = cmp.Or(c.ErrorsBeforeNew, 3)
	c.SessionAge = cmp.Or(c.SessionAge, 14*24*time.Hour)
	c.RecentChars = cmp.Or(c.RecentChars, 8000)
	c.ProfileChars = cmp.Or(c.ProfileChars, 1500)
	c.WhaleChars = cmp.Or(c.WhaleChars, 6000)
	return c.withLimits()
}

// Engine runs the whales.
type Engine struct {
	cfg Config
	// ctx ends with the engine. Work on our records goes on until then, also
	// when whoever asked for it has given up.
	ctx    context.Context
	cancel context.CancelFunc
	// closing ends as soon as Close is called. What only waits gives up then.
	closing context.Context
	giveUp  context.CancelFunc

	whales    *whale.Store
	memories  *memory.Store
	approvals *approval.Store
	spending  *spend.Store
	tasks     *task.Store
	routines  *routine.Store
	artifacts *artifact.Store
	pages     *page.Store
	missed    misses // web pages that did not get their turn
	originals *putback.Store
	// stopTending keeps tendOriginals from coming again.
	stopTending func()
	store       store

	connectors *connector.Store
	relay      *connector.Relay
	gates      gates
	placing    lock // held while folders of skills are read or written
	shelfMu    sync.Mutex
	shelves    map[int64]*shelf // by whale
	installed  installed
	plugs      plugs

	inbox     inbox
	drafts    drafts // see notBefore
	tools     *tools.Server
	toolsURL  string
	stopTools func() error

	keeper   *keeper
	desk     *desk
	console  console
	surfers  surfers
	diaries  diaries
	schedule *schedule
	notices  *notifications
	awake    awakeState
	health   health
	events   hub
	sessions sessions
	live     liveText
	cards    sync.Map // pending request to its message
	shots    sync.Map // pending request to its picture, see BrowserPicture
	batches  sync.Map // whale to the *memory.Store of its round of tidying up
	statuses sync.Map // whale to Status
	// workStates is long task to workState, for as long as it is in memory.
	workStates sync.Map
	chatsAt    sync.Map // who to BusyWith
	busy       busyNote
	writers    writers

	settingMu lock // held while a setting is read, changed and written
	handing   lock // held while a request to another whale is checked and recorded

	beginning lock // held while a whale is begun

	telling lock // held while a long task is read and told of

	starting lock // held by Start until it is back, and Close waits for it

	mu      sync.Mutex
	byWhale map[int64]*conversation
	works   map[int64]*conversation // by number of the long task
	tokens  map[int64]string
	// lookTokens are those with which the whales only look.
	lookTokens map[int64]string
	begun      bool // Start was called
	started    bool // and all is running
	closed     bool
	running    sync.WaitGroup // actors, calls to dsh, and the reader of signals

	stopReading chan struct{}
}

// New makes an engine. Nothing runs before Start, but there is a whale to show,
// see Config.FirstWhale.
func New(cfg Config) (*Engine, error) {
	if cfg.DB == nil || cfg.Harness == nil || cfg.Log == nil || cfg.Secrets == nil || !filepath.IsAbs(cfg.Dir) || cfg.Records != "" && !filepath.IsAbs(cfg.Records) {
		return nil, errors.New("engine: DB, Harness, Log, Secrets and an absolute Dir are needed, and Records has to be absolute")
	}
	cfg = cfg.withDefaults()
	e := &Engine{
		cfg: cfg, store: store{cfg.DB},
		byWhale: map[int64]*conversation{}, works: map[int64]*conversation{}, tokens: map[int64]string{}, lookTokens: map[int64]string{}, stopReading: make(chan struct{}),
		settingMu: newLock(), handing: newLock(), telling: newLock(), starting: newLock(), beginning: newLock(),
		placing: newLock(), shelves: map[int64]*shelf{}, plugs: plugs{missing: map[int64][]MissingConnector{}, heard: map[int64]bool{}, trying: map[int64]int{}},
	}
	e.busy.mu, e.awake.mu = newLock(), newLock()
	now := cfg.Clock.Now
	e.whales = whale.NewStore(cfg.DB, now)
	e.memories = memory.NewStore(cfg.DB, now, memory.Config{ProfileBudget: cfg.ProfileChars, WhaleBudget: cfg.WhaleChars})
	e.approvals = approval.NewStore(cfg.DB, now)
	e.spending = spend.NewStore(cfg.DB, now)
	e.tasks = task.NewStore(cfg.DB, now)
	e.routines = routine.NewStore(cfg.DB, now)
	e.artifacts = artifact.NewStore(cfg.DB, now)
	e.pages = page.NewStore(cfg.DB, now)
	e.originals, e.stopTending = putback.NewStore(cfg.DB, now, cfg.originalsDir()), func() {}
	e.connectors = connector.NewStore(cfg.DB, connector.Config{
		Now: now, Secrets: cfg.Secrets, Env: cfg.ConnectorEnv, HTTP: cfg.ConnectorHTTP, Browser: cfg.Browser, Own: e.ownTools,
	})
	e.ctx, e.cancel = context.WithCancel(context.Background())
	e.closing, e.giveUp = context.WithCancel(context.Background())
	e.desk = newDesk()
	e.diaries = diaries{looking: newLock()}
	e.keeper = newKeeper(e)
	e.schedule = newSchedule(e)
	e.notices = newNotifications(e)
	e.health = health{e: e, items: map[healthKey]HealthItem{}}
	e.events = hub{subs: map[*Subscription]bool{}}
	e.sessions = sessions{byID: map[string]*live{}, called: make(chan struct{})}
	e.live = liveText{text: map[int64]string{}}
	e.surfers = surfers{at: map[who]bool{}}
	e.relay = connector.NewRelay(connector.RelayConfig{Store: e.connectors, Dir: e.connectorDir, Ask: e.askFirst, Agreed: e.agreedTo, Moved: e.browserMoved, Hold: e.holdCall})
	e.tools = tools.New(tools.Config{
		Backend: backend{e: e}, Log: cfg.Log, Location: cfg.Location, OnConnection: e.toolsConnected, Relay: e.relay.Serve,
	})
	return e, e.settleFirstWhale(e.ctx)
}

func (e *Engine) now() time.Time { return e.cfg.Clock.Now() }

func (e *Engine) log(err error) { e.cfg.Log(err) }

// Start puts the records of the last run in order and then brings dsh up
// behind. Once it returns everything can be read, and messages can be sent:
// they go out when dsh is there. Health says if it does not come.
//
// Until then the engine can be read, and all that would set a whale going gives
// ErrClosed. After an error it stays like that, and only Close is left.
func (e *Engine) Start(ctx context.Context) error {
	e.starting.Lock()
	defer e.starting.Unlock()
	e.mu.Lock()
	begun, closed := e.begun, e.closed
	e.begun = true
	e.mu.Unlock()
	switch {
	case closed:
		return ErrClosed
	case begun:
		return errors.New("engine: started before")
	}

	all, err := e.whales.Whales(ctx, true)
	if err != nil {
		return err
	}
	for _, w := range all {
		c := newConversation(e, w.ID)
		if err := c.load(ctx); err != nil {
			return err
		}
		e.mu.Lock()
		e.byWhale[w.ID] = c
		e.mu.Unlock()
	}
	if err := e.openInbox(ctx); err != nil {
		return err
	}
	if err := e.reconcile(ctx); err != nil {
		return err
	}
	if err := e.connectors.Sweep(ctx); err != nil {
		e.log(fmt.Errorf("engine: connectors: %w", err)) // it is tried with every start
	}
	if e.cfg.Serve != nil {
		e.toolsURL, e.stopTools, err = e.cfg.Serve(e.tools)
	} else {
		e.toolsURL, err = e.tools.Start()
	}
	if err != nil {
		return err
	}
	if err := e.tryOwn(ctx); err != nil {
		return err
	}
	untried, err := e.haveBrowser(ctx)
	if err != nil {
		return err
	}
	if err := e.keeper.changed(ctx); err != nil {
		return err
	}
	for _, c := range e.pod() {
		c.publish()
	}
	begin := func() { e.keeper.post(e.keeper.start) }
	if untried == 0 {
		begin()
	} else {
		e.afterFirstTry(untried, begin)
	}
	e.schedule.post(e.schedule.look)
	return e.setGoing()
}

// setGoing starts all goroutines, or none when Close came first: Close waits
// for each of them if there is one.
func (e *Engine) setGoing() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrClosed
	}
	e.started = true
	for _, c := range e.byWhale {
		e.running.Go(c.run)
	}
	for _, f := range []func(){e.read, e.keeper.run, e.notices.run, e.schedule.run, e.tendOriginals, e.tendInstalled, e.takeDoorbells, e.watchInbox} {
		e.running.Go(f)
	}
	e.kickInbox() // for what the last run left
	return nil
}

// Close ends dsh and everything of the engine. What was under way is told by
// the next Start.
func (e *Engine) Close() error {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil
	}
	e.closed = true
	e.mu.Unlock()
	e.giveUp()
	e.starting.Lock()
	defer e.starting.Unlock()
	e.mu.Lock()
	started := e.started
	e.stopTending()
	e.mu.Unlock()
	var errs []error
	if started {
		e.schedule.shut()
		e.notices.shut()
		e.keeper.shut()
		// What a whale wrote up to now is kept, and nothing after: how a turn
		// ends once dsh is told to quit is not how it would have ended. Long
		// tasks are left first, as they tell the chat.
		for _, c := range e.workers(0) {
			c.post(c.shelve)
			c.close()
			<-c.done
		}
		for _, c := range e.pod() {
			c.post(c.keepReply)
			c.close()
		}
		ctx, cancel := e.timeout(e.cfg.StopTimeout)
		errs = append(errs, e.cfg.Harness.Close(ctx))
		cancel()
		close(e.stopReading)
	}
	if e.stopTools != nil {
		errs = append(errs, e.stopTools())
	}
	e.letSleep()
	errs = append(errs, e.tools.Close())
	e.relay.Close()
	for _, c := range e.pod() {
		if started {
			<-c.done
		}
	}
	if started {
		errs = append(errs, e.store.set(e.ctx, settingBooksDone, true))
	}
	e.cancel()
	e.running.Wait()
	e.events.close()
	return errors.Join(errs...)
}

// keepReply is the last thing to do for a turn that will be cut off.
func (c *conversation) keepReply() {
	if c.turn == nil {
		return
	}
	c.cutOff(c.turn, "")
	if r := c.turn.reply; r != nil {
		c.check(c.e.whales.SaveStreaming(c.e.ctx, r.id, r.text))
	}
}

// spawn runs f on a goroutine that Close waits for.
func (e *Engine) spawn(f func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	e.running.Go(f)
}

// read hands every signal of dsh to whom it concerns, and never waits for them.
func (e *Engine) read() {
	signals := e.cfg.Harness.Signals()
	for {
		select {
		case <-e.stopReading:
			return
		case s, ok := <-signals:
			if !ok {
				return
			}
			if g, ok := s.What.(Gone); ok {
				e.keeper.gone(g.Detail)
				continue
			}
			e.pass(s)
		}
	}
}

// pass hands on a signal. Whoever finds a call in the sessions meanwhile can
// count on the conversation to hear of it first.
func (e *Engine) pass(s Signal) {
	e.sessions.passing.Lock()
	defer e.sessions.passing.Unlock()
	w, ok := e.sessions.watch(s)
	if !ok {
		return // a session that was replaced, or of a deleted whale
	}
	if c := e.of(w); c != nil {
		c.post(func() { c.handle(s.Session, s.What) })
	}
}

func (e *Engine) conversation(whaleID int64) (*conversation, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	switch c := e.byWhale[whaleID]; {
	case !e.started || e.closed:
		return nil, ErrClosed
	case c == nil:
		return nil, whale.ErrWhaleNotFound
	default:
		return c, nil
	}
}

// of gives the conversation of a session, nil when it is gone.
func (e *Engine) of(w who) *conversation {
	e.mu.Lock()
	defer e.mu.Unlock()
	if w.task != 0 {
		return e.works[w.task]
	}
	return e.byWhale[w.whale]
}

// everyone gives the chats, and after them the long tasks.
func (e *Engine) everyone() []*conversation {
	return slices.Concat(e.pod(), e.workers(0))
}

func (e *Engine) isOpen() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.started && !e.closed
}

// pod gives the chats in the order of their whales.
func (e *Engine) pod() []*conversation {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]*conversation, 0, len(e.byWhale))
	for _, id := range slices.Sorted(maps.Keys(e.byWhale)) {
		out = append(out, e.byWhale[id])
	}
	return out
}

func (e *Engine) adopt(c *conversation) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.started || e.closed {
		return ErrClosed
	}
	e.byWhale[c.whale] = c
	e.running.Go(c.run)
	return nil
}

// token gives a whale's token for the tools, the same for as long as the
// engine runs.
func (e *Engine) token(whaleID int64) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.tokens[whaleID] == "" {
		e.tokens[whaleID] = e.tools.Grant(whaleID)
	}
	return e.tokens[whaleID]
}

// lookToken is token for the whale while it only looks.
func (e *Engine) lookToken(whaleID int64) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.lookTokens[whaleID] == "" {
		e.lookTokens[whaleID] = e.tools.GrantLook(whaleID)
	}
	return e.lookTokens[whaleID]
}

// toolsConnected is told by the tool server and must not hold it up.
func (e *Engine) toolsConnected(whaleID int64, set tools.Set, connected bool) {
	if !connected {
		return
	}
	if e.tools.Connected(whaleID, set) { // and not only its look
		e.health.clear(whaleID, without[set])
	}
	if c, err := e.conversation(whaleID); err == nil {
		for _, c := range append(e.workers(whaleID), c) {
			c.post(c.next)
		}
	}
}

// Subscribe starts a stream of events. Subscribe first and read after, so that
// nothing falls in between.
func (e *Engine) Subscribe() *Subscription { return e.events.subscribe() }

type (
	// SearchQuery says what to look for in what was said.
	SearchQuery = whale.SearchQuery
	// SnippetPart is a piece of a found message, marked when it matches.
	SnippetPart = search.Part
)

// Found is a message that matches.
type Found struct {
	Message Message
	Snippet []SnippetPart
}

// Search looks through the conversations, the closest matches first.
func (e *Engine) Search(ctx context.Context, q SearchQuery) ([]Found, error) {
	hits, err := e.whales.Search(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]Found, len(hits))
	for i, h := range hits {
		m, err := e.view(ctx, h.Message)
		if err != nil {
			return nil, fmt.Errorf("engine: message %d: %w", h.Message.ID, err)
		}
		out[i] = Found{m, h.Snippet}
	}
	return out, nil
}
