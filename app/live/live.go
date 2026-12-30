// Package live 让界面用上真引擎：把 engine 的说法翻成 app.Services 里那组小接口，
// 把引擎的一条事件流分成界面的几种订阅。
//
// 它只翻译，不拿主意。对话、鲸鱼、记忆、审批都归引擎，这里手上的只是界面正看着的那一段
// 对话和几份最近一次读到的列表，随时能丢掉重读。
//
// 改动只有一条路：一个协程按顺序读引擎的事件，改手上的那一段，算出界面该看到的变化，
// 再交给订阅的人。所以变化不重、不漏、不乱序，订阅的人各自不带协程，退订就干净了。
// 订阅的函数是在这条路上叫的，它只能把事情转交出去，不能回头调这个包。
package live

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/updates"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

// Config 是一个 Live 要的东西，都要给。
type Config struct {
	Engine *engine.Engine
	Now    func() time.Time
	// Updates 是更新器，不更新的地方给 updates.None()。News 是它说的这次打开的结果，没有就空着。
	Updates updates.Updater
	News    updates.News
	// Open 用系统的浏览器打开一个网址。
	Open func(url string) error
	// Relaunch 关掉应用再打开。
	Relaunch func()
}

// Live 是接在引擎上的一组界面服务。
type Live struct {
	Config
	eng    *engine.Engine
	sub    *engine.Subscription
	ctx    context.Context // 跟着 Live 结束
	cancel context.CancelFunc
	wait   sync.WaitGroup

	// turn 让改动一件一件来。下面这一组归拿着它的人。
	turn    gate
	talks   map[int64]*talk // 主对话，按鲸鱼
	insides map[int64]*talk // 后台任务里的对话，按后台任务
	status  map[int64]engine.Status
	handed  map[int64]map[string]int64 // 每头鲸鱼交过的文件是几号产物
	cards   map[int64]int64            // 后台任务的卡片在主对话里的哪一条
	asks    map[int64]*laid            // 等着定的审批
	stills  map[int64]*still           // 它们要改的东西，是来问的那一刻读的
	broken  map[string]bool            // 正读不出来的东西，只说一次

	// mu 只护着下面这几份列表，拿着它不做别的事。
	mu       sync.Mutex
	all      []engine.Whale
	pod      []whales.Whale
	items    []pending.Item
	digest   []pending.Card // 小鲸对话底下的卡片
	waiting  map[int64]engine.Ask
	problems []health.Item
	blocked  bool // 系统不让弹通知
	owned    bool // 上面这件你已经知道了，不再说
	works    works
	memories map[int64][]memories.Memory   // 界面看过的那几头
	became   map[int64]map[int64]int64     // 它们那里换成了新的的，每条换成了哪条
	unseen   map[int64]func(whales.Missed) // 引擎还没起来时看过的，和看的时候要不要知道错过了什么
	// leftToFix 是你出去登录或下载了，回来还没重试。
	leftToFix atomic.Bool

	extras   extras
	routines lists[routines.Routine]
	files    lists[artifacts.File]

	podW, trayW, healthW, memoryW, boardW signal
	digestW                               signal
	folderW, purseW, bellW, browserW      signal
	modelW                                signal
	screenW                               signal
	faults                                faults
	drafts                                drafts
	work                                  work
	keys                                  keys
}

// New 接上一个引擎，把现状读进来。引擎起没起来都行，还没起就用 Start 起。
func New(c Config) (*Live, error) {
	l := &Live{
		Config: c, eng: c.Engine, sub: c.Engine.Subscribe(), turn: make(gate, 1),
		talks: map[int64]*talk{}, status: map[int64]engine.Status{}, asks: map[int64]*laid{}, stills: map[int64]*still{},
		broken: map[string]bool{}, insides: map[int64]*talk{}, handed: map[int64]map[string]int64{}, cards: map[int64]int64{},
		works:   works{got: map[int64]tasks.Task{}, of: map[int64][]int64{}, drafts: map[int64]string{}},
		waiting: map[int64]engine.Ask{}, memories: map[int64][]memories.Memory{}, became: map[int64]map[int64]int64{}, unseen: map[int64]func(whales.Missed){},
	}
	l.extras.init(l)
	l.ctx, l.cancel = context.WithCancel(context.Background())
	l.drafts.init(l)
	l.routines, l.files = newLists(l, "routines", locales.ReadRoutines, l.readRoutines), newLists(l, "artifacts", locales.ReadFiles, l.readFiles)
	l.work.none.L = &l.work.mu
	l.turn.Lock()
	err := l.reload()
	l.turn.Unlock()
	if err != nil {
		l.cancel()
		l.sub.Close()
		return nil, err
	}
	l.wait.Go(l.pump)
	l.wait.Go(l.drafts.run)
	l.wait.Go(l.daily)
	return l, nil
}

// Start 起引擎。引擎起来时会对账，改掉上次没完的那些而不逐条说，所以完了要重读一遍。
// 返回错就是引擎没起来。这个错和重读时的错，都从 Services 的 Faults 说出来。
//
// 起的时候谁也不碰引擎：它正在改记录，那时读到的是改了一半的，送进去的它也不收。
func (l *Live) Start(ctx context.Context) error {
	err := l.work.start(func() error {
		l.turn.Lock()
		defer l.turn.Unlock()
		if err := l.eng.Start(ctx); err != nil {
			return err
		}
		l.check("reload", l.reload())
		return nil
	})
	if err != nil {
		l.faults.tell(plain(told{func() string { return locales.ErrorEngine(err.Error()) }, err}))
		return err
	}
	l.seenEarly()
	return nil
}

// seenEarly 补上引擎起来之前看过的那些。
func (l *Live) seenEarly() {
	l.mu.Lock()
	seen := slices.Collect(maps.Keys(l.unseen))
	l.mu.Unlock()
	for _, id := range seen {
		pod{l}.seen(id, nil, true)
	}
}

// Close 把没存的草稿存下，不再听引擎的事。引擎不归它关，要在这之后关。
func (l *Live) Close() {
	l.drafts.flush()
	l.cancel()
	l.sub.Close()
	l.wait.Wait()
}

// Services 是界面要的那一组。
func (l *Live) Services() app.Services {
	return app.Services{
		Whales: pod{l}, Conversations: talks{l}, Desk: desk{l}, Pending: tray{l}, Digest: digest{l}, Memories: book{l}, Health: monitor{l},
		Tasks: board{l}, Routines: agenda{l}, Artifacts: shelf{l}, Folders: cabinet{l}, Spending: purse{l}, Notices: bell{l}, Models: choice{l},
		Updates: l.Updates, News: l.News, Now: l.Now, Faults: l.faults.watch,
		Skills: library{l}, Connectors: rack{l}, Computer: control{l}, Diaries: diaries{l}, Browsers: browsers{l}, Pages: looks{l}, Screen: screen{l},
	}
}

// dirt 是要重读的几份列表。
type dirt struct {
	pod, tray, health, folders, spent bool
	memories, routines, files         map[int64]bool // 哪几头鲸鱼的
	tasks                             map[int64]bool // 哪几个后台任务
	skills, plugs                     bool           // 技能和它们到没到鲸鱼手上，连接器和操作电脑的开关也一样
}

func clean() dirt {
	return dirt{memories: map[int64]bool{}, routines: map[int64]bool{}, files: map[int64]bool{}, tasks: map[int64]bool{}}
}

// batch 是一口气最多处理多少件事，再多也要停下来把列表刷新一次。
const batch = 256

func (l *Live) pump() {
	over, stop := context.WithCancel(l.ctx)
	stop() // 拿它去取，取空了就回来，不等
	for {
		ev, ok := l.sub.Next(l.ctx)
		if !ok {
			return
		}
		l.turn.Lock()
		d := clean()
		for n := 0; ok; n++ {
			l.take(ev, &d)
			if n == batch {
				break
			}
			ev, ok = l.sub.Next(over)
		}
		l.refresh(d)
		l.turn.Unlock()
	}
}

func (l *Live) take(ev engine.Event, d *dirt) {
	t := l.talks[ev.WhaleID]
	if ev.TaskID != 0 {
		t = l.insides[ev.TaskID] // 后台任务里的话在它自己那一段对话里
	}
	switch ev.Kind {
	case engine.MessageAdded, engine.MessageChanged:
		d.pod = true
		d.tray = d.tray || ev.Message.Ask != nil
		if ev.TaskID != 0 && ev.Message.Ask != nil {
			d.tasks[ev.TaskID] = true // 它等着你定的事变了
		}
		if t != nil {
			t.put(*ev.Message, ev.Kind == engine.MessageAdded)
		}
	case engine.ReplyGrew:
		if t != nil {
			t.grow(ev)
		}
	case engine.StatusChanged:
		d.pod, d.spent = true, true
		was := l.status[ev.WhaleID]
		l.status[ev.WhaleID] = *ev.Status
		if t != nil {
			if !reflect.DeepEqual(was.Wait, ev.Status.Wait) {
				t.change() // 还在做的那一步说得出在等谁用完电脑
			}
			t.paced()
		}
	case engine.WhalesChanged:
		d.pod, d.tray, d.folders = true, true, true
		d.skills, d.plugs = true, true
	case engine.SkillsChanged:
		d.skills = true
	case engine.ComputerChanged:
		l.check("computer", l.extras.control.refresh(anyone))
	case engine.CalendarsChanged:
		l.check("calendars", l.extras.diaries.refresh(anyone))
	case engine.ConnectorsChanged:
		d.plugs = true
	case engine.BrowserChanged:
		d.pod = true
		l.browserW.tell()
	case engine.ComputerMoved:
		d.pod = true
		l.screenW.tell()
		for _, of := range []map[int64]*talk{l.talks, l.insides} {
			for _, t := range of {
				if t.whale == ev.WhaleID {
					t.change()
				}
			}
		}
	case engine.MemoriesChanged:
		d.memories[ev.WhaleID] = true
	case engine.ModelsChanged:
		l.modelW.tell()
	case engine.DraftChanged:
		if t != nil {
			t.boxed()
		}
	case engine.HealthChanged:
		d.health = true
	case engine.Lost:
		l.check("reload", l.reload())
	case engine.ThoughtGrew:
		// 界面不显示它在想什么。
	case engine.TaskChanged:
		// 事件里是它那一刻的样子，手上的可能已经更新，照着改就倒退了，所以重读。
		d.spent = true
		d.tasks[ev.TaskID] = true
		// 停在半路等你定的，进出「需要你的」，左栏的数跟着变。
		if l.halts(ev.TaskID) || ev.Task != nil && (ev.Task.Phase == engine.TaskInterrupted || len(ev.Task.Left) > 0) {
			d.pod, d.tray = true, true
		}
	case engine.RoutinesChanged:
		d.routines[ev.WhaleID] = true
		d.spent = true // 一次没跑成，可能是今天的上限挡的，「需要你的」要数它
	case engine.ArtifactsChanged:
		d.files[ev.WhaleID] = true
		delete(l.handed, ev.WhaleID)
		if t != nil {
			t.change() // 刚交的那张卡片知道自己是几号了
		}
	case engine.BusyChanged:
		// 更新器自己定时来问忙不忙。
	}
}

// reload 全部重读一遍，和手上的比，说出差在哪。拿着 turn 叫。
func (l *Live) reload() error {
	err := errors.Join(l.readPod(), l.readTray(), l.readDigest())
	l.mu.Lock()
	all := l.all
	owners := make([]int64, 0, len(l.memories))
	for id := range l.memories {
		owners = append(owners, id)
	}
	l.mu.Unlock()
	clear(l.status)
	for _, w := range all {
		l.status[w.ID] = w.Status
	}
	clear(l.handed)
	err = errors.Join(err, l.readWorks())
	for _, of := range []map[int64]*talk{l.talks, l.insides} {
		for _, t := range of {
			err = errors.Join(err, t.reread())
			t.paced()
		}
	}
	err = errors.Join(err, l.routines.refresh(anyone), l.files.refresh(anyone))
	l.folderW.tell()
	l.browserW.tell()
	l.screenW.tell()
	l.purseW.tell()
	for _, id := range owners {
		err = errors.Join(err, l.readMemories(id))
	}
	err = errors.Join(err, l.extras.refreshSkills(), l.extras.refreshPlugs())
	l.readHealth()
	return err
}

func anyone(int64) bool { return true }

// refresh 重读几份列表，变了就告诉在看的人。拿着 turn 叫。
func (l *Live) refresh(d dirt) {
	if d.pod {
		l.check("whales", l.readPod())
	}
	if d.tray {
		l.check("waiting", l.readTray())
	}
	if d.pod || d.tray { // 有结果了的支线是对话里多了一条，看过了是鲸鱼变了
		l.check("digest", l.readDigest())
	}
	if d.health {
		l.readHealth()
	}
	if d.skills {
		l.check("skills", l.extras.refreshSkills())
	}
	if d.plugs {
		l.check("connectors", l.extras.refreshPlugs())
	}
	for id := range d.tasks {
		l.check("task", l.rereadTask(id))
	}
	if len(d.routines) > 0 {
		l.check("routines", l.routines.refresh(func(id int64) bool { return d.routines[id] }))
	}
	if len(d.files) > 0 {
		l.check("artifacts", l.files.refresh(func(id int64) bool { return d.files[id] }))
		l.files.tell() // a page looked at again has another picture, and the list is the same
	}
	if d.folders {
		l.folderW.tell()
	}
	if d.spent {
		l.purseW.tell()
	}
	if len(d.memories) > 0 {
		l.mu.Lock()
		var owners []int64
		for id := range l.memories {
			if d.memories[id] || d.memories[engine.Profile] {
				owners = append(owners, id)
			}
		}
		l.mu.Unlock()
		for _, id := range owners {
			l.check("memories", l.readMemories(id))
		}
	}
}

// now 是界面自己刚改了什么，等不及事件绕回来。
func (l *Live) now(d dirt) {
	l.turn.Lock()
	defer l.turn.Unlock()
	l.refresh(d)
}

// check 报一次读不出来的错。同一样东西一直读不出来只说一次，读出来了才重新算。
func (l *Live) check(what string, err error) {
	if err == nil {
		delete(l.broken, what)
		return
	}
	if l.ctx.Err() != nil || l.broken[what] {
		return
	}
	l.broken[what] = true
	l.faults.tell(plain(err))
}

func (l *Live) readHealth() {
	var now []health.Item
	for _, i := range l.eng.Health() {
		now = append(now, health.Item{Problem: problems[i.Problem], Whale: i.WhaleID, Detail: i.Detail, Since: i.Since})
	}
	l.mu.Lock()
	if l.blocked && !l.owned { // 不耽误干活，排在后面。没有联网搜索是一直在的，窗口说过就收起来，不能让它挡住这一件
		i := slices.IndexFunc(now, func(i health.Item) bool { return i.Problem == health.NoSearch })
		if i < 0 {
			i = len(now)
		}
		now = slices.Insert(now, i, health.Item{Problem: health.NoNotices})
	}
	l.mu.Unlock()
	if swap(&l.mu, &l.problems, now) {
		l.healthW.tell()
	}
}

// swap 换掉一份列表，报告变了没有。
func swap[T any](mu *sync.Mutex, at *T, now T) (changed bool) {
	mu.Lock()
	defer mu.Unlock()
	if reflect.DeepEqual(*at, now) {
		return false
	}
	*at = now
	return true
}

// gate 是一把锁，给拿着它要读写数据库的地方用。数据库忙时靠计时器等，而测试里的时钟
// 只在人人都等着时才走，等在 sync.Mutex 上的不算在等，两边就一起卡住。等在通道上的算。
type gate chan struct{}

func (g gate) Lock()   { g <- struct{}{} }
func (g gate) Unlock() { <-g }

// signal 是一样东西变了要叫的那些函数。
type signal struct {
	mu   sync.Mutex
	next int
	fns  map[int]func()
}

// watch 记下 fn，并马上叫一次：看的人先读后登记，这一声补上两步之间漏掉的。
func (s *signal) watch(fn func()) (stop func()) {
	s.mu.Lock()
	if s.fns == nil {
		s.fns = map[int]func(){}
	}
	s.next++
	id := s.next
	s.fns[id] = fn
	s.mu.Unlock()
	fn()
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.fns, id)
	}
}

func (s *signal) tell() {
	s.mu.Lock()
	fns := make([]func(), 0, len(s.fns))
	for _, fn := range s.fns {
		fns = append(fns, fn)
	}
	s.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// faults 收没有地方返回的错。还没人听就先攒着，窗口开之前出的错也说得出来。
type faults struct {
	mu   sync.Mutex
	next int
	fns  map[int]func(error)
	kept []error
}

func (f *faults) watch(fn func(error)) (stop func()) {
	f.mu.Lock()
	if f.fns == nil {
		f.fns = map[int]func(error){}
	}
	f.next++
	id := f.next
	f.fns[id] = fn
	kept := f.kept
	f.kept = nil
	f.mu.Unlock()
	for _, err := range kept {
		fn(err)
	}
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		delete(f.fns, id)
	}
}

func (f *faults) tell(err error) {
	f.mu.Lock()
	if len(f.fns) == 0 {
		f.kept = append(f.kept, err)
		f.mu.Unlock()
		return
	}
	fns := make([]func(error), 0, len(f.fns))
	for _, fn := range f.fns {
		fns = append(fns, fn)
	}
	f.mu.Unlock()
	for _, fn := range fns {
		fn(err)
	}
}

// work 数着正在碰引擎的事。引擎正在起时谁也不能碰，准备重开应用时挡住新的话。
type work struct {
	mu       sync.Mutex
	none     sync.Cond // uses 到了 0
	uses     int       // 正在碰引擎的
	busy     int       // 其中正在送话、定事情的，重开要等它们
	starting bool
	up       bool // 是这里起的，而且起来了
	held     bool
}

var errRestarting = &saying{locales.ErrorRestarting}

// use 开始碰一下引擎，done 说碰完了。
func (w *work) use() (done func(), err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.starting {
		return nil, plain(engine.ErrClosed)
	}
	w.uses++
	return func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.uses--
		w.none.Broadcast()
	}, nil
}

// begin 开始送一件重开之前要送完的事，done 说送完了。
func (w *work) begin() (done func(), err error) {
	used, err := w.use()
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	held := w.held
	if !held {
		w.busy++
	}
	w.mu.Unlock()
	if held {
		used()
		return nil, errRestarting
	}
	return func() {
		w.mu.Lock()
		w.busy--
		w.mu.Unlock()
		used()
	}, nil
}

// start 等正在碰的都完了，挡住新的，再叫 f。
func (w *work) start(f func() error) error {
	w.mu.Lock()
	w.starting = true
	for w.uses > 0 {
		w.none.Wait()
	}
	w.mu.Unlock()
	err := f()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.starting, w.up = false, err == nil
	return err
}

func (w *work) started() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.up
}

// using 碰一下引擎。
func (l *Live) using(f func() error) error {
	done, err := l.work.use()
	if err != nil {
		return err
	}
	defer done()
	return plain(f())
}

// Hold 给更新器用：能不能现在就重开。有鲸鱼在忙就说出是谁在忙什么，
// 都闲着就挡住新活，直到 release。忙不忙由引擎说，这里只多管一样：
// 界面正送着的话和正定着的事，和挡住以后不再收新的。
func (l *Live) Hold() (release func(), busy string) {
	if busy := l.work.hold(); busy != "" {
		return nil, busy
	}
	free, why := l.eng.Hold()
	if len(why) > 0 {
		l.work.free()
		return nil, busyWith(why)
	}
	return sync.OnceFunc(func() {
		l.work.free()
		free()
	}), ""
}

// hold 挡住新的话。挡不了就说为什么。
func (w *work) hold() (busy string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch {
	case w.starting:
		return locales.BusyOpening()
	case w.held:
		return locales.BusyReopening()
	case w.busy > 0:
		return locales.BusySending()
	}
	w.held = true
	return ""
}

func (w *work) free() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.held = false
}

// reading 给读数据库的错加上读的是什么。
func reading(what func() string, err error) error {
	if err == nil {
		return nil
	}
	return told{func() string { return locales.ReadFailed(what(), err.Error()) }, err}
}

// Reworded 在应用换了一种语言以后叫。画面自己的字会跟着换，从这里给出去的句子要重写一遍。
// 正等着你定的那几张卡片只换字：里面的文件内容还是问的那一刻的，你看到什么，批准的就是什么。
func (l *Live) Reworded() {
	l.turn.Lock()
	defer l.turn.Unlock()
	clear(l.asks)
	l.check("reload", l.reload())
}
