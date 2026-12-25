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
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/app/updates"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/engine"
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
	turn   gate
	talks  map[int64]*talk
	status map[int64]engine.Status
	asks   map[int64]*approvals.Request // 等着定的审批，要改的文件是它来问的那一刻读的
	broken map[string]bool              // 正读不出来的东西，只说一次

	// mu 只护着下面这几份列表，拿着它不做别的事。
	mu       sync.Mutex
	all      []engine.Whale
	pod      []whales.Whale
	items    []pending.Item
	waiting  map[int64]engine.Ask
	problem  health.Problem
	cause    engine.Problem              // problem 在引擎里是哪一种，几种会显示成同一样
	memories map[int64][]memories.Memory // 界面看过的那几头
	unseen   map[int64]bool              // 引擎还没起来时看过的
	// leftToLogin 是你去 DeepSeek Harness 登录了，回来还没重试。
	leftToLogin atomic.Bool

	asides                        map[int64]*talk // 界面正看着的消息串，按挂着的那条消息。归拿着 turn 的人
	sides                         lists[chat.Side]
	extras                        extras
	podW, trayW, healthW, memoryW signal
	faults                        faults
	drafts                        drafts
	work                          work
	keys                          keys
}

// New 接上一个引擎，把现状读进来。引擎起没起来都行，还没起就用 Start 起。
func New(c Config) (*Live, error) {
	l := &Live{
		Config: c, eng: c.Engine, sub: c.Engine.Subscribe(), turn: make(gate, 1),
		talks: map[int64]*talk{}, status: map[int64]engine.Status{}, asks: map[int64]*approvals.Request{},
		broken:  map[string]bool{},
		waiting: map[int64]engine.Ask{}, memories: map[int64][]memories.Memory{}, unseen: map[int64]bool{},
		asides: map[int64]*talk{},
	}
	l.sides = newLists(l, "消息串", l.readSides)
	l.extras.init(l)
	l.ctx, l.cancel = context.WithCancel(context.Background())
	l.drafts.init(l)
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
		l.faults.tell(plain(fmt.Errorf("引擎没起来：%w", err)))
		return err
	}
	l.seenEarly()
	return nil
}

// seenEarly 补上引擎起来之前看过的那些。
func (l *Live) seenEarly() {
	l.mu.Lock()
	seen := l.unseen
	l.unseen = map[int64]bool{}
	l.mu.Unlock()
	for id := range seen {
		pod{l}.seen(id, true)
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
		Whales: pod{l}, Conversations: talks{l}, Desk: desk{l}, Pending: tray{l}, Memories: book{l}, Health: monitor{l},
		Tasks: noTasks{}, Routines: noRoutines{}, Artifacts: noFiles{},
		Updates: l.Updates, News: l.News, Now: l.Now, Faults: l.faults.watch,
		Threads: sides{l}, Skills: library{l}, Connectors: rack{l}, Computer: control{l},
	}
}

// dirt 是要重读的几份列表。
type dirt struct {
	pod, tray, health bool
	memories          map[int64]bool
	sides             map[int64]bool // 哪几头鲸鱼的消息串
	skills, plugs     bool           // 技能和它们到没到鲸鱼手上，连接器和操作电脑的开关也一样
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
		d := dirt{memories: map[int64]bool{}, sides: map[int64]bool{}}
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
		t = nil // 长活里的话在它自己那一段对话里
	}
	if ev.ThreadID != 0 {
		t = l.asides[ev.ThreadID] // 消息串里的话也是
	}
	switch ev.Kind {
	case engine.MessageAdded, engine.MessageChanged:
		d.pod = true
		d.tray = d.tray || ev.Message.Ask != nil
		if t != nil {
			t.put(*ev.Message, ev.Kind == engine.MessageAdded)
		}
	case engine.ReplyGrew:
		if t != nil {
			t.grow(ev)
		}
	case engine.StatusChanged:
		d.pod = true
		l.status[ev.WhaleID] = *ev.Status
		if t != nil {
			t.paced()
		}
	case engine.WhalesChanged:
		d.pod, d.tray = true, true
		d.skills, d.plugs = true, true
	case engine.ThreadChanged:
		d.sides[ev.WhaleID] = true
		l.sideChanged(*ev.Thread)
	case engine.SkillsChanged:
		d.skills = true
	case engine.ConnectorsChanged:
		d.plugs = true
	case engine.MemoriesChanged:
		d.memories[ev.WhaleID] = true
	case engine.HealthChanged:
		d.health = true
	case engine.Lost:
		l.check("reload", l.reload())
	case engine.ThoughtGrew:
		// 界面不显示它在想什么。
	case engine.TaskChanged, engine.RoutinesChanged, engine.BusyChanged:
		// 长活和例行任务的界面还没接，卡片变样走 MessageChanged。更新器自己定时来问忙不忙。
	}
}

// reload 全部重读一遍，和手上的比，说出差在哪。拿着 turn 叫。
func (l *Live) reload() error {
	err := errors.Join(l.readPod(), l.readTray())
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
	for _, t := range l.talks {
		err = errors.Join(err, t.reread())
		t.paced()
	}
	for _, id := range owners {
		err = errors.Join(err, l.readMemories(id))
	}
	for _, t := range l.asides {
		err = errors.Join(err, t.reread())
		t.paced()
	}
	err = errors.Join(err, l.sides.refresh(anyone), l.extras.refreshSkills(), l.extras.refreshPlugs())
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
	if d.health {
		l.readHealth()
	}
	if len(d.sides) > 0 {
		l.check("threads", l.sides.refresh(func(id int64) bool { return d.sides[id] }))
	}
	if d.skills {
		l.check("skills", l.extras.refreshSkills())
	}
	if d.plugs {
		l.check("connectors", l.extras.refreshPlugs())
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
	p, cause := health.None, engine.Problem("")
	if all := l.eng.Health(); len(all) > 0 {
		cause = all[0].Problem
		p = problems[cause]
	}
	l.mu.Lock()
	same := l.problem == p
	l.problem, l.cause = p, cause
	l.mu.Unlock()
	if !same {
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

var errRestarting = errors.New("正要重开，等它回来再说")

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
	free, busy := l.eng.Hold()
	if busy != "" {
		l.work.free()
		return nil, busy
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
		return "正在打开"
	case w.held:
		return "正要重开"
	case w.busy > 0:
		return "有话正在送出去"
	}
	w.held = true
	return ""
}

func (w *work) free() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.held = false
}

// read 给读数据库的错加上读的是什么。
func reading(what string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("读不出%s：%w", what, err)
}
