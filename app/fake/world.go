// Package fake 是演示用的假数据，实现界面要的全部接口。
// 时间由调用方推着走：真窗口里用 Run，测试里自己调 Step。
package fake

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/browse"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/computer"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/folders"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/models"
	"github.com/liustack/mywhale/app/notices"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/spending"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/updates"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
)

var errNotFound = errors.New("fake: not found")

// World 是一整套假数据。
type World struct {
	mu   sync.Mutex
	now  func() time.Time
	next int64
	dir  string // 说到的文件都在这下面
	own  string // 应用自己的文件夹

	whales   []whales.Whale
	talks    map[int64][]chat.Entry
	paces    map[int64]chat.Pace
	drafting map[int64]chat.Step // 正写着、写完才动手的那一步
	drafts   map[int64]chat.Draft
	replies  map[int64]*reply
	cards    map[int64]spot // 一头鲸鱼下一条回复要放上去的那张回复卡
	tasks    []tasks.Task
	plans    map[int64][]tasks.Change // 后台任务改过、还没放回的文件
	put      map[int64][]tasks.Change // 放回了的
	memories map[int64][]memories.Memory
	versions map[int64][]memories.Version // 改过的记忆先后的样子，按记忆
	forgot   map[int64]forgotten
	changes  map[int64]change // 鲸鱼给自己改的，按对话里那一行的号
	learned  map[int64]int64  // 对话里「记住了」那一行记下的是哪一条记忆，按那一行的号
	// proposals 是小鲸提议新开的，按卡片的号。goals 是按了「新目标」说的那一句，到哪张卡片。
	proposals map[int64]*proposal
	goals     map[int64]int64
	missed    map[int64]whales.Missed // 你不在时出了什么，下次去看就给你
	routines  map[int64][]routines.Routine
	runs      map[int64][]routines.Run // 新的在前
	trials    map[int64]*routines.Trial
	stopped   map[int64]bool // 归档时停下、还没问过你的例行任务
	// reachedHere 是归档时选了做成了才记下的，撤销时清掉。
	reachedHere map[int64]bool
	files       map[int64][]artifacts.File
	folders     []folders.Folder
	limits      spending.Limits
	held        int                // 到了今天的上限停下、等着放宽的有几件
	wentOn      map[int64][]string // 卡片上拨开以后叫它接着做的，按鲸鱼
	trusted     []int64            // 在卡片上让工具以后直接用的审批
	muted       map[notices.Kind]bool
	models      models.List
	problem     health.Problem
	step        int
	later       []timer
	// refuse 让下一次 Send 发不出去，演示「没发出去」。
	refuse bool

	browsing map[int64]browse.State
	surf     surf
	extras   extras
	watchers map[int]func()
	listen   map[int]listener
	watchID  int
}

// timer 是再过几步要做的一件事。
type timer struct {
	steps int
	fn    func()
}

type listener struct {
	whale int64
	fn    func(chat.Event)
}

type forgotten struct {
	whale int64
	at    int
	m     memories.Memory
}

// reply 是一条正在往外写的回复。
type reply struct {
	entry int64
	rest  []rune
	wait  int  // 还要等几步才开始写，这期间是「在想」
	stop  int  // 大于 0 是正在停，数到 0 就停下
	card  spot // 它回的是一张回复卡上写的话，回完了那张卡片跟着换。零值是没有
}

// spot 是哪头鲸鱼对话里的哪一条。
type spot struct{ whale, entry int64 }

// New 用 now 当时钟造一个世界，各种状态都凑齐了，给测试和样图用。平常的一天是 Calm。history 是主鲸鱼的旧消息条数。
func New(now func() time.Time, history int) *World { return NewIn(shared(), now, history) }

// NewIn 同 New，说到的文件放在 dir 里，不和别人共用。要改、要删那些文件的测试用。
func NewIn(dir string, now func() time.Time, history int) *World {
	furnish(dir)
	w := Empty(now)
	w.dir = dir
	w.seed(history)
	return w
}

// Nobody 是第一次打开、引擎还没起来的那一会儿，一头鲸鱼都没有。
func Nobody(now func() time.Time) *World {
	return &World{
		now: now, next: 100000,
		missed: map[int64]whales.Missed{}, talks: map[int64][]chat.Entry{}, paces: map[int64]chat.Pace{}, drafting: map[int64]chat.Step{}, drafts: map[int64]chat.Draft{}, replies: map[int64]*reply{}, cards: map[int64]spot{},
		memories: map[int64][]memories.Memory{}, versions: map[int64][]memories.Version{}, forgot: map[int64]forgotten{}, changes: map[int64]change{}, learned: map[int64]int64{}, proposals: map[int64]*proposal{}, goals: map[int64]int64{},
		routines: map[int64][]routines.Routine{}, runs: map[int64][]routines.Run{}, trials: map[int64]*routines.Trial{}, stopped: map[int64]bool{}, reachedHere: map[int64]bool{}, files: map[int64][]artifacts.File{},
		extras: extras{switched: map[[2]int64]bool{}, sockets: map[[2]int64]connectors.State{}, control: computer.Use{Everyone: true, Usable: true, System: "27.3", Control: computer.None, Screen: computer.None}, diaries: map[connectors.Diary]connectors.DiaryUse{
			connectors.Calendar: {Usable: true, Leave: connectors.LeaveUnasked}, connectors.Reminders: {Usable: true, Leave: connectors.LeaveUnasked}}},
		limits: spending.Limits{Day: 20_000_000, Task: 5_000_000, Run: 2_000_000}, muted: map[notices.Kind]bool{},
		watchers: map[int]func(){}, listen: map[int]listener{}, plans: map[int64][]tasks.Change{}, put: map[int64][]tasks.Change{},
	}
}

// Services 把这个世界交给界面。
func (w *World) Services() app.Services {
	return app.Services{
		Whales: pod{w}, Conversations: talks{w}, Desk: desk{w}, Pending: tray{w}, Digest: digest{w}, Tasks: board{w},
		Memories: book{w}, Routines: routineBook{w}, Artifacts: shelf{w},
		Folders: cabinet{w}, Spending: purse{w}, Notices: bell{w}, Models: choice{w}, Health: monitor{w}, Updates: updates.None(), Now: w.now,
		Faults: func(func(error)) func() { return func() {} }, // 假数据不会读不出来
		Skills: library{w}, Connectors: rack{w}, Computer: control{w}, Diaries: diaries{w}, Browsers: browsers{w}, Pages: looks{w}, Screen: screen{w},
	}
}

// SetProblem 换一种问题，看界面怎么说。
func (w *World) SetProblem(p health.Problem) {
	w.mu.Lock()
	w.problem = p
	w.mu.Unlock()
	w.changed()
}

// RefuseNext 让下一句话发不出去。
func (w *World) RefuseNext() {
	w.mu.Lock()
	w.refuse = true
	w.mu.Unlock()
}

// Run 每 40 毫秒走一步，直到 ctx 结束。
func (w *World) Run(ctx context.Context) {
	t := time.NewTicker(40 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.Step()
		}
	}
}

// Overrule 演示你批准了却没做成的那一种，是应用里少数几件要喊一声的事。
func (w *World) Overrule(whale int64) {
	w.mu.Lock()
	e := w.add(whale, chat.Entry{Kind: chat.Notice, Notice: chat.NoticeAlarm, Text: "你批准了，DeepSeek Harness 却没让它做。", Detail: "运行 make docs-check"})
	w.mu.Unlock()
	w.emit(whale, chat.Event{What: chat.Added, Entry: e})
}

// Alter 改一头鲸鱼此刻的样子。
func (w *World) Alter(whale int64, change func(k *whales.Whale)) {
	w.mu.Lock()
	change(w.whale(whale))
	w.mu.Unlock()
	w.changed()
}

// Finish 让一头鲸鱼显示成做完了，你还没看。
func (w *World) Finish(whale int64) {
	w.mu.Lock()
	w.state(whale, whales.Done, "")
	w.mu.Unlock()
	w.changed()
}

// Pace 说一头鲸鱼这会儿忙不忙。
func (w *World) Pace(whale int64) chat.Pace {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.pace(whale)
}

// Step 让所有正在写的回复往前走一步。
func (w *World) Step() {
	type out struct {
		whale int64
		ev    chat.Event
	}
	var outs []out
	var podChanged bool
	var due []func()
	w.mu.Lock()
	w.later = slices.DeleteFunc(w.later, func(t timer) bool {
		if t.steps == w.step {
			due = append(due, t.fn)
		}
		return t.steps == w.step
	})
	w.step++
	for id, r := range w.replies {
		switch {
		case r.stop > 0:
			if r.stop--; r.stop > 0 {
				continue
			}
			delete(w.replies, id)
			w.paces[id] = chat.Resting
			if w.drafting[id].Do != "" {
				delete(w.drafting, id)
				outs = append(outs, out{id, chat.Event{What: chat.Drafting}})
			}
			if e := w.entry(id, r.entry); e != nil {
				if e.Text == "" {
					w.drop(id, r.entry)
					outs = append(outs, out{id, chat.Event{What: chat.Removed, Entry: chat.Entry{ID: r.entry}}})
				} else {
					e.Writing = false
					outs = append(outs, out{id, chat.Event{What: chat.Changed, Entry: *e}})
				}
			}
			if e := w.card(r.card, chat.Reply{State: chat.ReplyNone, Why: locales.HandoffWhyHalted()}); e != nil {
				outs = append(outs, out{r.card.whale, chat.Event{What: chat.Changed, Entry: *e}})
			}
			n := w.add(id, chat.Entry{Kind: chat.Notice, Notice: chat.NoticeStopped, Text: "已停", Detail: "停之前读了 3 个文件，没有改动"})
			outs = append(outs, out{id, chat.Event{What: chat.Added, Entry: n}}, out{id, chat.Event{What: chat.Paced, Pace: chat.Resting}})
			w.state(id, whales.Idle, "")
			podChanged = true
		case r.wait > 0:
			if r.wait--; r.wait == 0 {
				w.state(id, whales.Working, "在回你")
				podChanged = true
			}
		default:
			n := min(2, len(r.rest))
			text := string(r.rest[:n])
			r.rest = r.rest[n:]
			e := w.entry(id, r.entry)
			e.Text += text
			outs = append(outs, out{id, chat.Event{What: chat.Grew, Entry: chat.Entry{ID: r.entry}, Text: text}})
			if len(r.rest) == 0 {
				e.Writing = false
				delete(w.replies, id)
				w.paces[id] = chat.Resting
				w.state(id, whales.Idle, "")
				w.last(id, e.Text)
				outs = append(outs, out{id, chat.Event{What: chat.Changed, Entry: *e}}, out{id, chat.Event{What: chat.Paced, Pace: chat.Resting}})
				if c := w.card(r.card, chat.Reply{State: chat.ReplyGiven, Text: e.Text, At: w.now()}); c != nil {
					outs = append(outs, out{r.card.whale, chat.Event{What: chat.Changed, Entry: *c}})
				}
				podChanged = true
			}
		}
	}
	w.mu.Unlock()
	for _, fn := range due {
		fn()
	}
	for _, o := range outs {
		w.emit(o.whale, o.ev)
	}
	if podChanged {
		w.changed()
	}
}

// after 过 steps 步再做 fn。
func (w *World) after(steps int, fn func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.later = append(w.later, timer{w.step + steps, fn})
}

func (w *World) changed() {
	w.mu.Lock()
	fns := make([]func(), 0, len(w.watchers))
	for _, fn := range w.watchers {
		fns = append(fns, fn)
	}
	w.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

func (w *World) emit(whale int64, ev chat.Event) {
	w.mu.Lock()
	var fns []func(chat.Event)
	for _, l := range w.listen {
		if l.whale == whale {
			fns = append(fns, l.fn)
		}
	}
	w.mu.Unlock()
	for _, fn := range fns {
		fn(ev)
	}
}

func (w *World) watch(fn func()) func() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.watchID++
	id := w.watchID
	w.watchers[id] = fn
	return func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.watchers, id)
	}
}

// 下面几个都要拿着锁调用。

func (w *World) id() int64 { w.next++; return w.next }

func (w *World) add(whale int64, e chat.Entry) chat.Entry {
	if e.ID == 0 {
		e.ID = w.id()
	}
	if e.At.IsZero() {
		e.At = w.now()
	}
	w.talks[whale] = append(w.talks[whale], e)
	return e
}

func (w *World) entry(whale, id int64) *chat.Entry {
	es := w.talks[whale]
	for i := len(es) - 1; i >= 0; i-- {
		if es[i].ID == id {
			return &es[i]
		}
	}
	return nil
}

func (w *World) drop(whale, id int64) {
	w.talks[whale] = slices.DeleteFunc(w.talks[whale], func(e chat.Entry) bool { return e.ID == id })
}

func (w *World) whale(id int64) *whales.Whale {
	for i := range w.whales {
		if w.whales[i].ID == id {
			return &w.whales[i]
		}
	}
	return nil
}

func (w *World) pace(whale int64) chat.Pace {
	if p, ok := w.paces[whale]; ok {
		return p
	}
	return chat.Resting
}

func (w *World) state(id int64, st whales.State, doing string) {
	if k := w.whale(id); k != nil {
		k.State, k.Doing = st, doing
	}
}

func (w *World) last(id int64, text string) {
	if k := w.whale(id); k != nil {
		k.Last, k.LastAt = plain(text), w.now()
	}
}

// plain 去掉 Markdown 记号，只留第一行，给列表用。
func plain(text string) string {
	text, _, _ = strings.Cut(strings.TrimSpace(text), "\n")
	return strings.NewReplacer("**", "", "`", "", "# ", "").Replace(text)
}

// 鲸群。

type pod struct{ w *World }

func (p pod) Whales() []whales.Whale {
	p.w.mu.Lock()
	defer p.w.mu.Unlock()
	out := slices.Clone(p.w.whales)
	items := p.w.undecided()
	for i := range out {
		out[i].Hands = p.w.browsing[out[i].ID].Line()
		if at := p.w.extras.at; at.Whale == out[i].ID {
			out[i].Hands = at.Line()
		}
		for _, it := range items {
			switch {
			case it.Whale != out[i].ID:
			case putOff(it):
				out[i].PutOff++
			default:
				out[i].Waiting++
			}
		}
		if k := &out[i]; k.State == whales.Waiting && k.Waiting == 0 && k.PutOff > 0 {
			k.State = whales.Idle
		}
	}
	rank := func(k whales.Whale) int {
		switch {
		case k.Archived:
			return 2
		case k.Pinned:
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out, func(a, b whales.Whale) int { return rank(a) - rank(b) })
	return out
}

func (p pod) Watch(fn func()) func() { return p.w.watch(fn) }

func (p pod) edit(id int64, fn func(k *whales.Whale)) error {
	p.w.mu.Lock()
	k := p.w.whale(id)
	if k == nil {
		p.w.mu.Unlock()
		return errNotFound
	}
	fn(k)
	p.w.mu.Unlock()
	p.w.changed()
	return nil
}

func (p pod) Rename(id int64, name string) error {
	p.w.mu.Lock()
	taken := slices.ContainsFunc(p.w.whales, func(k whales.Whale) bool { return k.ID != id && k.Name == name })
	p.w.mu.Unlock()
	if taken {
		return errors.New(locales.ErrorWhaleName())
	}
	return p.edit(id, func(k *whales.Whale) { k.Name = name })
}

func (p pod) SetDuty(id int64, duty string) error {
	return p.edit(id, func(k *whales.Whale) { k.Duty = strings.TrimSpace(duty) })
}

func (p pod) SetCounts(id int64, kind whales.Kind, doneWhen string) error {
	return p.edit(id, func(k *whales.Whale) { k.Kind, k.DoneWhen = kind, strings.TrimSpace(doneWhen) })
}

func (p pod) SetPinned(id int64, on bool) error {
	return p.edit(id, func(k *whales.Whale) { k.Pinned = on })
}

func (p pod) SetPermission(id int64, to whales.Permission) error {
	return p.edit(id, func(k *whales.Whale) { k.Permission = to })
}

func (p pod) SetModel(id int64, c models.Choice) error {
	return p.edit(id, func(k *whales.Whale) { k.Model = c })
}

func (p pod) Reorder(ids []int64) error {
	p.w.mu.Lock()
	slices.SortStableFunc(p.w.whales, func(a, b whales.Whale) int { return slices.Index(ids, a.ID) - slices.Index(ids, b.ID) })
	p.w.mu.Unlock()
	p.w.changed()
	return nil
}

func (p pod) Seen(id int64, missed func(whales.Missed)) {
	p.w.mu.Lock()
	m, some := p.w.missed[id]
	delete(p.w.missed, id)
	k := p.w.whale(id)
	seen := k == nil || k.Unread == 0 && k.State != whales.Done
	if !seen {
		k.Unread = 0
		if k.State == whales.Done {
			k.State = whales.Idle
		}
	}
	p.w.mu.Unlock()
	if !seen {
		p.w.changed()
	}
	if some && missed != nil {
		missed(m)
	}
}

// Miss 演示你不在时一头鲸鱼那里出了事：做完两条支线，自动化跑了一次，一件没做成，一件等你定。下次去它那里就看得到。
func (w *World) Miss(whale int64) whales.Missed {
	w.mu.Lock()
	es := w.talks[whale]
	m := whales.Missed{After: es[len(es)-1].ID}
	var news []chat.Entry
	line := func(e chat.Entry) int64 {
		news = append(news, w.add(whale, e))
		return news[len(news)-1].ID
	}
	m.Threads = whales.Came{Count: 2, First: line(chat.Entry{Kind: chat.Notice, Notice: chat.NoticeInfo, Text: "「比三家酒店」做完了，已核对：浅草那家最便宜"})}
	line(chat.Entry{Kind: chat.Notice, Notice: chat.NoticeInfo, Text: "「查签证要什么」做完了，已核对：材料清单在文件里"})
	m.Runs = whales.Came{Count: 1, First: line(chat.Entry{Kind: chat.Notice, Notice: chat.NoticeInfo, Text: "「看一眼机票」做完了：没有比上周便宜的"})}
	m.Failed = whales.Came{Count: 1, First: line(chat.Entry{Kind: chat.Notice, Notice: chat.NoticeError, Text: "「订餐厅」没做成：网站要手机验证码"})}
	r := approvals.Request{ID: w.id(), Whale: whale, Title: "运行一条命令", Suggests: "行程表要导出成 PDF", Commands: []string{"pandoc 行程.md -o 行程.pdf"}, Verdict: approvals.Pending, At: w.now()}
	line(chat.Entry{Kind: chat.Approval, Request: &r})
	m.Waiting = []int64{r.ID}
	if k := w.whale(whale); k != nil {
		k.Unread += 5
	}
	w.missed[whale] = m
	w.mu.Unlock()
	for _, e := range news {
		w.emit(whale, chat.Event{What: chat.Added, Entry: e})
	}
	w.changed()
	return m
}

func (p pod) Delete(id int64) error {
	p.w.mu.Lock()
	p.w.whales = slices.DeleteFunc(p.w.whales, func(k whales.Whale) bool { return k.ID == id && !k.Main })
	p.w.mu.Unlock()
	p.w.changed()
	return nil
}

// 对话。

type talks struct{ w *World }

func (t talks) Entries(whale, before int64, n int) []chat.Entry {
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	return t.page(whale, before, n)
}

func (t talks) page(whale, before int64, n int) []chat.Entry {
	es := t.w.talks[whale]
	end := len(es)
	if before != 0 {
		end = max(slices.IndexFunc(es, func(e chat.Entry) bool { return e.ID == before }), 0)
	}
	return slices.Clone(es[max(end-n, 0):end])
}

func (t talks) Watch(whale int64, n int, fn func(chat.Event)) ([]chat.Entry, chat.Pace, func()) {
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	t.w.watchID++
	id := t.w.watchID
	t.w.listen[id] = listener{whale, fn}
	if st := t.w.drafting[whale]; st.Do != "" {
		fn(chat.Event{What: chat.Drafting, Step: st})
	}
	return t.page(whale, 0, n), t.w.pace(whale), func() {
		t.w.mu.Lock()
		defer t.w.mu.Unlock()
		delete(t.w.listen, id)
	}
}

func (t talks) Send(whale int64, d chat.Draft) error {
	points, err := sent(d.Points)
	if err != nil {
		return err
	}
	w := t.w
	w.mu.Lock()
	e := w.add(whale, chat.Entry{Kind: chat.User, Text: d.Text, Attachments: d.Attachments, Points: points, Delivery: chat.Sending})
	var card chat.Entry
	if d.NewGoal {
		card = w.blankGoal(e.ID, d.Text, d.Attachments)
	}
	w.last(whale, d.Text)
	w.whale(whale).Archived = false
	refuse := w.refuse || w.problem == health.Offline
	w.refuse = false
	closed := w.spoke(whale)
	w.mu.Unlock()
	for _, c := range closed {
		w.emit(whale, chat.Event{What: chat.Changed, Entry: c})
	}
	w.emit(whale, chat.Event{What: chat.Added, Entry: e})
	if card.ID != 0 {
		w.emit(whale, chat.Event{What: chat.Added, Entry: card})
	}
	w.changed()
	w.after(15, func() { t.settle(whale, e.ID, !refuse) })
	return nil
}

// ReplyOnCard 把话送到转发去的那头，像在它那里说的一样。那头回完，卡片换成这一次的回答。
func (t talks) ReplyOnCard(whale, entry int64, d chat.Draft) error {
	w := t.w
	w.mu.Lock()
	e := w.entry(whale, entry)
	if e == nil || e.Handover == nil || e.Handover.Reply == nil {
		w.mu.Unlock()
		return errNotFound
	}
	to := e.Handover.To
	at := spot{whale, entry}
	w.cards[to] = at
	last := *e.Handover.Reply
	ch := w.card(at, chat.Reply{State: chat.ReplyComing, Text: last.Text, At: last.At}) // 上一次的回答露着，回完再换
	w.mu.Unlock()
	w.emit(whale, chat.Event{What: chat.Changed, Entry: *ch})
	return t.Send(to, d)
}

// card 把一张回复卡换成 r，给回改好的那一条。at 是零值或者找不到就是 nil。要拿着锁调用。
func (w *World) card(at spot, r chat.Reply) *chat.Entry {
	e := w.entry(at.whale, at.entry)
	if at.entry == 0 || e == nil || e.Handover == nil {
		return nil
	}
	h := *e.Handover
	h.Reply = &r
	e.Handover = &h
	return e
}

// Keep 说应用自己的东西在 dir 里。
func (w *World) Keep(dir string) { w.own = dir }

func (t talks) Private(path string) bool {
	return t.w.own != "" && strings.HasPrefix(path+"/", t.w.own+"/")
}

// settle 定下一句话送到没有。送到了就开始回。
func (t talks) settle(whale, id int64, ok bool) {
	w := t.w
	w.mu.Lock()
	e := w.entry(whale, id)
	if e == nil {
		w.mu.Unlock()
		return
	}
	e.Delivery = chat.Unsent
	if ok {
		e.Delivery = chat.Sent
	}
	ch := *e
	w.mu.Unlock()
	w.emit(whale, chat.Event{What: chat.Changed, Entry: ch})
	w.mu.Lock()
	card := w.goals[id]
	w.mu.Unlock()
	switch {
	case ok && card != 0:
		w.fillGoal(card, ch.Text)
		w.Reply(whale, "卡片在上面，代号和目标都能改，好了按创建。")
	case ok && writes(ch.Text):
		w.Write(whale)
	case ok:
		w.Reply(whale, cmp.Or(about(ch.Text).says, answer))
	}
}

// Reply 让一头鲸鱼开始写一条回复。已经在写就不再起一条。
func (w *World) Reply(whale int64, text string) {
	w.mu.Lock()
	if w.replies[whale] != nil {
		w.mu.Unlock()
		return
	}
	e := w.add(whale, chat.Entry{Kind: chat.Whale, Writing: true})
	w.replies[whale] = &reply{entry: e.ID, rest: []rune(text), wait: 20, card: w.cards[whale]}
	delete(w.cards, whale)
	w.paces[whale] = chat.Busy
	w.state(whale, whales.Thinking, "在想")
	w.mu.Unlock()
	w.emit(whale, chat.Event{What: chat.Added, Entry: e})
	w.emit(whale, chat.Event{What: chat.Paced, Pace: chat.Busy})
	w.changed()
}

func (t talks) Retry(whale, entry int64) error {
	w := t.w
	w.mu.Lock()
	e := w.entry(whale, entry)
	if e == nil {
		w.mu.Unlock()
		return errNotFound
	}
	e.Delivery = chat.Sending
	ch := *e
	ok := w.problem != health.Offline
	w.mu.Unlock()
	w.emit(whale, chat.Event{What: chat.Changed, Entry: ch})
	w.after(15, func() { t.settle(whale, entry, ok) })
	return nil
}

// Undo 撤销「记住了」那一行：那条记忆没了，那一行的字照旧，不能再撤销。
func (t talks) Undo(whale, entry int64) error {
	w := t.w
	w.mu.Lock()
	e, id := w.entry(whale, entry), w.learned[entry]
	if e == nil || id == 0 || !e.Undo {
		w.mu.Unlock()
		return errNotFound
	}
	w.memories[whale] = slices.DeleteFunc(slices.Clone(w.memories[whale]), func(m memories.Memory) bool { return m.ID == id })
	e.Undo = false
	ch := *e
	w.mu.Unlock()
	w.emit(whale, chat.Event{What: chat.Changed, Entry: ch})
	w.changed()
	return nil
}

func (t talks) Amend(whale, entry int64, d chat.Draft) error {
	points, err := sent(d.Points)
	if err != nil {
		return err
	}
	t.w.mu.Lock()
	e := t.w.entry(whale, entry)
	if e == nil {
		t.w.mu.Unlock()
		return errNotFound
	}
	e.Points = append(slices.Clone(e.Points), points...)
	e.Text, e.Attachments = d.Text, append(slices.Clone(e.Attachments), d.Attachments...)
	t.w.mu.Unlock()
	return t.Retry(whale, entry)
}

func (t talks) Draft(whale int64) chat.Draft {
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	return t.w.drafts[whale]
}

func (t talks) SaveDraft(whale int64, d chat.Draft) {
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	t.w.drafts[whale] = chat.Draft{Text: d.Text, Attachments: d.Attachments}
}

func (t talks) Search(q chat.Quest, n int) []chat.Hit {
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	var out []chat.Hit
	for whale, es := range t.w.talks {
		var h chat.Hit
		if h.Whale = whale; whale >= inside {
			i := slices.IndexFunc(t.w.tasks, func(k tasks.Task) bool { return k.ID == whale-inside })
			if i < 0 {
				continue // 平常的一天里没有这件
			}
			k := t.w.tasks[i]
			h.Whale, h.Task = k.Whale, k.ID
			if i := slices.IndexFunc(t.w.talks[k.Whale], func(e chat.Entry) bool { return e.Kind == chat.Task && e.Task == k.ID }); i >= 0 {
				h.Card = t.w.talks[k.Whale][i].ID
			}
		}
		if q.Whale != 0 && h.Whale != q.Whale {
			continue
		}
		for _, e := range es {
			if e.At.Before(q.Since) || !q.Until.IsZero() && !e.At.Before(q.Until) {
				continue
			}
			text := strings.Join(strings.Fields(plain(e.Text)), " ")
			if i := strings.Index(strings.ToLower(text), strings.ToLower(q.Text)); i >= 0 {
				h.Entry, h.Text, h.At = e.ID, text, e.At
				out = append(out, h)
			}
		}
	}
	slices.SortFunc(out, func(a, b chat.Hit) int { return cmp.Or(b.At.Compare(a.At), cmp.Compare(a.Entry, b.Entry)) })
	return out[:min(n, len(out))]
}

func (t talks) Stop(whale int64) error {
	w := t.w
	w.mu.Lock()
	busy := w.paces[whale] == chat.Busy
	if busy {
		r := w.replies[whale]
		if r == nil { // 开场就在忙的那头，还没开始写回复
			r = &reply{}
			w.replies[whale] = r
		}
		r.stop = 20
		w.paces[whale] = chat.Stopping
	}
	w.mu.Unlock()
	if busy {
		w.emit(whale, chat.Event{What: chat.Paced, Pace: chat.Stopping})
	}
	return nil
}

// 审批和提问。

type desk struct{ w *World }

// touch 找到带着这张卡的那一条，改完通知出去。
func (d desk) touch(match func(e *chat.Entry) bool, change func(e *chat.Entry)) error {
	w := d.w
	w.mu.Lock()
	for whale, es := range w.talks {
		for i := len(es) - 1; i >= 0; i-- {
			if !match(&es[i]) {
				continue
			}
			change(&es[i])
			ev := chat.Event{What: chat.Changed, Entry: es[i]}
			if k := w.whale(whale); k != nil && k.State == whales.Waiting {
				k.State, k.Doing = whales.Working, "接着干"
			}
			w.mu.Unlock()
			w.emit(whale, ev)
			w.changed()
			return nil
		}
	}
	w.mu.Unlock()
	return errNotFound
}

func (d desk) decide(id int64, v approvals.Verdict) error {
	d.w.asked(id)
	return d.touch(func(e *chat.Entry) bool { return e.Request != nil && e.Request.ID == id }, func(e *chat.Entry) {
		r := *e.Request
		r.Verdict = v
		e.Request = &r
	})
}

func (d desk) Approve(id int64) error {
	d.w.mu.Lock()
	p := d.w.proposals[id]
	d.w.mu.Unlock()
	if p != nil && (p.name == "" || p.duty == "") {
		return errors.New("fake: a new goal needs a codename and a goal")
	}
	d.w.accept(id)
	d.w.reached(id)
	d.w.mu.Lock()
	var on int64
	for _, it := range d.w.undecided() {
		if it.Request != nil && it.Request.ID == id && it.Request.Stopped != nil {
			on = it.Request.Stopped.Routine
		}
	}
	d.w.mu.Unlock()
	if on != 0 {
		if err := (routineBook{d.w}).SetPaused(on, false); err != nil {
			return err
		}
	}
	return d.decide(id, approvals.Approved)
}
func (d desk) Deny(id int64) error { return d.decide(id, approvals.Denied) }

// Trust 批准，记下是在卡片上让它以后直接用的。
func (d desk) Trust(id int64) error {
	d.w.mu.Lock()
	d.w.trusted = append(d.w.trusted, id)
	d.w.mu.Unlock()
	return d.decide(id, approvals.Approved)
}

// Trusted 是在卡片上让工具以后直接用的那几张。
func (w *World) Trusted() []int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.trusted)
}

// Later 和引擎一样，到早上九点再提醒，离那时不到四小时就是明天。
func (d desk) Later(id int64) (time.Time, error) {
	until := laterFrom(d.w.now())
	return until, d.put(id, until)
}

// laterFrom 是现在推迟的什么时候回来。
func laterFrom(now time.Time) time.Time {
	until := time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, now.Location())
	for until.Sub(now) < 4*time.Hour {
		until = until.AddDate(0, 0, 1)
	}
	return until
}

func (d desk) TakeUp(id int64) error { return d.put(id, time.Time{}) }

// put 把一张卡片推迟到 until，零值是现在就回来。
func (d desk) put(id int64, until time.Time) error {
	w := d.w
	w.mu.Lock()
	for i := range w.tasks {
		t := &w.tasks[i]
		t.Requests, t.Questions = slices.Clone(t.Requests), slices.Clone(t.Questions)
		for j := range t.Requests {
			if t.Requests[j].ID == id {
				t.Requests[j].Later = until
			}
		}
		for j := range t.Questions {
			if t.Questions[j].ID == id {
				t.Questions[j].Later = until
			}
		}
	}
	type changed struct {
		whale int64
		chat.Event
	}
	var told []changed
	for whale, es := range w.talks {
		for i := range es {
			e := &es[i]
			switch {
			case e.Request != nil && e.Request.ID == id:
				r := *e.Request
				r.Later, e.Request = until, &r
			case e.Question != nil && e.Question.ID == id:
				q := *e.Question
				q.Later, e.Question = until, &q
			default:
				continue
			}
			told = append(told, changed{whale, chat.Event{What: chat.Changed, Entry: *e}})
		}
	}
	w.mu.Unlock()
	if len(told) == 0 {
		return errNotFound
	}
	for _, c := range told {
		w.emit(c.whale, c.Event)
	}
	w.changed()
	return nil
}

func (d desk) Answer(id int64, picked []int, text string) error {
	var refused error
	err := d.touch(func(e *chat.Entry) bool { return e.Question != nil && e.Question.ID == id }, func(e *chat.Entry) {
		q := *e.Question
		if len(picked) > 1 && !q.Multi {
			refused = errors.New("这个问题只能选一个。")
			return
		}
		q.Picked, q.Reply = picked, text
		e.Question = &q
	})
	if cmp.Or(err, refused) == nil {
		d.w.asked(id)
	}
	return cmp.Or(err, refused)
}

// 「需要你的」。

type tray struct{ w *World }

func (w *World) pending() []pending.Item {
	return slices.DeleteFunc(w.undecided(), putOff)
}

// putOff 报告一件是不是推迟了。
func putOff(it pending.Item) bool {
	return it.Request != nil && it.Request.PutOff() || it.Question != nil && it.Question.PutOff() || it.Task != nil && it.Task.PutOff()
}

// undecided 是没定的全部，推迟了的也在。小鲸还在写的新目标卡片不在：还没轮到你。拿着锁叫。
func (w *World) undecided() []pending.Item {
	var out []pending.Item
	for _, k := range w.whales {
		for i := range w.talks[k.ID] {
			e := &w.talks[k.ID][i]
			switch {
			case e.Request != nil && e.Request.Verdict == approvals.Pending && (e.Request.Goal == nil || !e.Request.Goal.Blank):
				out = append(out, pending.Item{ID: e.Request.ID, Whale: k.ID, Entry: e.ID, At: e.At, Request: e.Request})
			case e.Question != nil && !e.Question.Answered():
				out = append(out, pending.Item{ID: e.Question.ID, Whale: k.ID, Entry: e.ID, At: e.At, Question: e.Question})
			}
		}
	}
	out = append(out, w.pendingInside()...)
	slices.SortFunc(out, func(a, b pending.Item) int { return a.At.Compare(b.At) })
	return out
}

func (t tray) Items() []pending.Item {
	t.w.mu.Lock()
	defer t.w.mu.Unlock()
	return t.w.pending()
}

func (t tray) Watch(fn func()) func() { return t.w.watch(fn) }

// 小鲸对话底下的卡片：「需要你的」里那些按目标收起来，加上有结果了、还没去看的支线。

type digest struct{ w *World }

func (d digest) Cards() []pending.Card {
	d.w.mu.Lock()
	defer d.w.mu.Unlock()
	return d.w.digest()
}

func (d digest) Watch(fn func()) func() { return d.w.watch(fn) }

// digest 拿着锁叫。
func (w *World) digest() []pending.Card {
	items := w.pending()
	var out []pending.Card
	for _, k := range w.whales {
		if k.Main || k.Archived {
			continue // 小鲸自己的在它的对话里
		}
		c := pending.Card{Whale: k.ID, Name: k.Name}
		for _, it := range items {
			if it.Whale != k.ID {
				continue
			}
			t := pending.Thing{Key: it.Key(), Task: it.In, Entry: it.Entry, At: it.At}
			switch r := it.Request; {
			case r != nil && r.Stuck != nil:
				t.Title = r.Stuck.What
				c.Stuck = append(c.Stuck, t)
			case r != nil && r.Reached != nil:
				t.Title = r.Reached.Summary
				c.Done = append(c.Done, t)
			case r != nil:
				t.Title = r.Title
				c.Waits = append(c.Waits, t)
			case it.Question != nil:
				t.Title = it.Question.Ask
				c.Waits = append(c.Waits, t)
			default:
				t.Title = it.Task.Title
				c.Waits = append(c.Waits, t)
			}
		}
		if k.Unread > 0 || k.State == whales.Done { // 还没去看过，做完了的那几条算新的
			for _, t := range w.tasks {
				if t.Whale == k.ID && (t.Phase == tasks.Verified || t.Phase == tasks.Claimed) {
					c.Done = append(c.Done, pending.Thing{Task: t.ID, Entry: w.cardOf(t.ID, k.ID), Title: t.Title, At: t.Ended})
				}
			}
		}
		if len(c.Waits)+len(c.Done)+len(c.Stuck) > 0 {
			out = append(out, c)
		}
	}
	return out
}

// 记忆。

type book struct{ w *World }

func (b book) Memories(whale int64) []memories.Memory {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	return slices.Clone(b.w.memories[whale])
}

func (b book) Watch(fn func()) func() { return b.w.watch(fn) }

func (b book) edit(id int64, fn func(m *memories.Memory)) error {
	b.w.mu.Lock()
	for _, ms := range b.w.memories {
		for i := range ms {
			if ms[i].ID == id {
				fn(&ms[i])
			}
		}
	}
	b.w.mu.Unlock()
	b.w.changed()
	return nil
}

func (b book) Confirm(id int64) error {
	return b.edit(id, func(m *memories.Memory) { m.Confirmed, m.Resident = true, true })
}

func (b book) SetResident(id int64, on bool) error {
	return b.edit(id, func(m *memories.Memory) { m.Resident = on })
}

func (b book) Forget(id int64) error {
	b.w.mu.Lock()
	for whale, ms := range b.w.memories {
		if i := slices.IndexFunc(ms, func(m memories.Memory) bool { return m.ID == id }); i >= 0 {
			b.w.forgot[id] = forgotten{whale, i, ms[i]}
			b.w.memories[whale] = slices.Delete(slices.Clone(ms), i, i+1)
		}
	}
	b.w.mu.Unlock()
	b.w.changed()
	return nil
}

func (b book) Restore(id int64) error {
	b.w.mu.Lock()
	f, ok := b.w.forgot[id]
	if ok {
		delete(b.w.forgot, id)
		b.w.memories[f.whale] = slices.Insert(slices.Clone(b.w.memories[f.whale]), f.at, f.m)
	}
	b.w.mu.Unlock()
	b.w.changed()
	if !ok {
		return errNotFound
	}
	return nil
}

// 产物。

type shelf struct{ w *World }

func (s shelf) Files(whale int64) []artifacts.File {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	return slices.Clone(s.w.files[whale])
}

func (s shelf) Watch(fn func()) func() { return s.w.watch(fn) }

// 挡在前面的问题。

type monitor struct{ w *World }

func (m monitor) Problem() health.Problem {
	m.w.mu.Lock()
	defer m.w.mu.Unlock()
	return m.w.problem
}

func (m monitor) Watch(fn func()) func() { return m.w.watch(fn) }

func (m monitor) Fix(health.Problem) error {
	m.w.SetProblem(health.None)
	return nil
}
