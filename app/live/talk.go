package live

import (
	"bytes"
	"cmp"
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/tools/toolname"
	"github.com/liustack/mywhale/whale"
)

// chunk 是一次向引擎要多少条。
const chunk = 100

// talk 是界面正看着的一条对话，或者一个后台任务里的那段：从某一条起到最新的全部消息，和它们在界面上的样子。
// 样子永远由消息算出来，每次变化都和上一次的样子比，差在哪就说哪。
type talk struct {
	l        *Live
	whale    int64
	task     int64 // 是一个后台任务里的那段，0 就是主对话
	msgs     []engine.Message
	whole    bool // 旧的都取完了
	shown    []chat.Entry
	pace     chat.Pace
	drafting chat.Step                   // 正写着、写完才动手的那一步
	files    map[int64][]chat.Attachment // 每句话带的附件，图片已经读好
	fns      map[int]func(chat.Event)
	next     int
}

func (l *Live) newTalk(whaleID int64) *talk {
	s := l.status[whaleID]
	return &talk{l: l, whale: whaleID, pace: paceOf(s), drafting: drafted(s.Drafting), files: map[int64][]chat.Attachment{}, fns: map[int]func(chat.Event){}}
}

// newInside 是一个后台任务里的那段对话。
func (l *Live) newInside(k tasks.Task) *talk {
	return &talk{l: l, whale: k.Whale, task: k.ID, pace: paceInside(k), drafting: l.draftedIn(k.ID), files: map[int64][]chat.Attachment{}, fns: map[int]func(chat.Event){}}
}

func paceInside(k tasks.Task) chat.Pace {
	switch {
	case k.Stopping && len(k.Left) > 0:
		return chat.Unstopped
	case k.Stopping:
		return chat.Stopping
	case k.Phase.Over():
		return chat.Resting
	case k.Phase != tasks.Running, k.Behind != "":
		return chat.Waiting
	}
	return chat.Busy
}

func paceOf(s engine.Status) chat.Pace {
	switch {
	case s.Stopping:
		return chat.Stopping
	case s.Answering:
		return chat.Busy
	case s.State == engine.Working, s.State == engine.Waiting:
		return chat.Waiting
	}
	return chat.Resting
}

// drafted 把引擎写成「工具: 文件」的那次调用换成界面的一步。
func drafted(call string) chat.Step {
	tool, path, ok := strings.Cut(call, ": ")
	do, known := verbOf(tool)
	if !ok || !known {
		return chat.Step{}
	}
	return chat.Step{Do: do, Object: path}
}

// draftedIn 是一个后台任务正写着的那一步。
func (l *Live) draftedIn(task int64) chat.Step {
	l.mu.Lock()
	defer l.mu.Unlock()
	return drafted(l.works.drafts[task])
}

// hear 让 fn 从这一刻起听着，正写着一步的先告诉它。
func (t *talk) hear(fn func(chat.Event)) (id int) {
	t.next++
	t.fns[t.next] = fn
	if t.drafting.Do != "" {
		fn(chat.Event{What: chat.Drafting, Step: t.drafting})
	}
	return t.next
}

func (t *talk) tell(ev chat.Event) {
	for _, fn := range t.fns {
		fn(ev)
	}
}

func (t *talk) paced() {
	s := t.l.status[t.whale]
	p, step := paceOf(s), drafted(s.Drafting)
	if t.task != 0 {
		k, err := t.l.taskNow(t.task)
		t.l.check("task", err)
		if err != nil {
			return
		}
		p, step = paceInside(k), t.l.draftedIn(t.task)
	}
	if !reflect.DeepEqual(step, t.drafting) {
		t.drafting = step
		t.tell(chat.Event{What: chat.Drafting, Step: step})
	}
	if p != t.pace {
		t.pace = p
		t.tell(chat.Event{What: chat.Paced, Pace: p})
	}
}

// reach 往前取，直到 before 之前有 n 条能显示的，或者取完了。before 是 0 就从最新的算起。
// 最早那条不能是工具动作：它前面可能还连着几步，合起来才是界面上的一条。
func (t *talk) reach(before int64, n int) error {
	for {
		t.shown = t.project()
		if t.whole || len(t.msgs) > 0 && t.msgs[0].Kind != whale.KindTool && t.end(before) >= n {
			return nil
		}
		var first int64
		if len(t.msgs) > 0 {
			first = t.msgs[0].ID
		}
		ms, err := t.before(first)
		if err != nil {
			return reading(locales.ReadChat, err)
		}
		t.whole = len(ms) < chunk
		t.msgs = append(ms, t.msgs...)
	}
}

// before 是 id 之前的一段。
func (t *talk) before(id int64) ([]engine.Message, error) {
	if t.task != 0 {
		return t.l.eng.TaskMessages(t.l.ctx, t.task, id, chunk)
	}
	return t.l.eng.Messages(t.l.ctx, t.whale, id, chunk)
}

// end 是 before 之前有几条。
func (t *talk) end(before int64) int {
	if before == 0 {
		return len(t.shown)
	}
	i, _ := slices.BinarySearchFunc(t.shown, before, func(e chat.Entry, id int64) int { return int(e.ID - id) })
	return i
}

func (t *talk) page(before int64, n int) ([]chat.Entry, error) {
	if err := t.reach(before, n); err != nil {
		return nil, err
	}
	end := t.end(before)
	return slices.Clone(t.shown[max(end-n, 0):end]), nil
}

// reread 把手上这一段从头重读，说出差在哪。
func (t *talk) reread() error {
	var after int64
	if len(t.msgs) > 0 {
		after = t.msgs[0].ID - 1
	}
	var all []engine.Message
	for t.task != 0 { // 后台任务的只能从新往旧取
		var before int64
		if len(all) > 0 {
			before = all[0].ID
		}
		ms, err := t.before(before)
		if err != nil {
			return reading(locales.ReadTaskChat, err)
		}
		more := len(ms) == chunk && ms[0].ID > after
		ms = slices.DeleteFunc(ms, func(m engine.Message) bool { return m.ID <= after })
		if all = append(ms, all...); !more {
			t.msgs = all
			t.change()
			return nil
		}
	}
	for {
		ms, err := t.l.eng.MessagesAfter(t.l.ctx, t.whale, after, chunk)
		if err != nil {
			return reading(locales.ReadChat, err)
		}
		all = append(all, ms...)
		if len(ms) < chunk {
			break
		}
		after = ms[len(ms)-1].ID
	}
	t.msgs = all
	t.change()
	return nil
}

func (t *talk) at(id int64) (int, bool) {
	return slices.BinarySearchFunc(t.msgs, id, func(m engine.Message, id int64) int { return int(m.ID - id) })
}

// put 收下一条消息。刚加进来的那条手上可能已经有了，那手上的更新，不用它。
func (t *talk) put(m engine.Message, added bool) {
	i, there := t.at(m.ID)
	switch {
	case there && added, !there && i == 0 && !t.whole:
		return // 后一种是还没取到那么早
	case there:
		t.msgs[i] = m
	default:
		t.msgs = slices.Insert(t.msgs, i, m)
	}
	t.change()
}

// grow 接上回复新长出来的一截。手上的可能已经有了其中一段，照它从第几个字节起来对。
func (t *talk) grow(ev engine.Event) {
	i, there := t.at(ev.MessageID)
	if !there && i < len(t.msgs) {
		return // 还没取到那么早
	}
	if !there || ev.From > len(t.msgs[i].Text) {
		m, err := t.l.eng.Message(t.l.ctx, ev.MessageID)
		t.l.check("message", reading(locales.ReadChat, err))
		if err == nil {
			t.put(m, false)
		}
		return
	}
	m := &t.msgs[i]
	have := len(m.Text) - ev.From
	if m.State != whale.StateStreaming || have >= len(ev.Text) {
		return
	}
	more := ev.Text[have:]
	m.Text += more
	at := t.end(m.ID)
	t.shown[at].Text += more
	t.tell(chat.Event{What: chat.Grew, Entry: chat.Entry{ID: m.ID}, Text: more})
}

// change 重算样子，把和上一次的差别说出去。
func (t *talk) change() {
	was := t.shown
	t.shown = t.project()
	i, j := 0, 0
	for i < len(was) || j < len(t.shown) {
		switch {
		case j == len(t.shown) || i < len(was) && was[i].ID < t.shown[j].ID:
			t.tell(chat.Event{What: chat.Removed, Entry: chat.Entry{ID: was[i].ID}})
			i++
		case i == len(was) || was[i].ID > t.shown[j].ID:
			t.tell(chat.Event{What: chat.Added, Entry: t.shown[j]})
			j++
		default:
			if !reflect.DeepEqual(was[i], t.shown[j]) {
				t.tell(chat.Event{What: chat.Changed, Entry: t.shown[j]})
			}
			i, j = i+1, j+1
		}
	}
}

// project 把消息排成界面上的条目：改过的话只留新的，连着的工具动作合成一条，
// 要批准的那一步说清批了没有。
func (t *talk) project() []chat.Entry {
	replaced := map[int64]bool{}
	asked := map[int64]engine.AskStatus{} // 工具动作到它的审批
	for i, m := range t.msgs {
		if m.Amends != 0 {
			replaced[m.Amends] = true
		}
		if m.Kind == whale.KindApproval {
			if id := t.toolOf(i, asked); id != 0 {
				asked[id] = m.Ask.Status
			}
		}
	}
	out := make([]chat.Entry, 0, len(t.msgs))
	run := false               // 上一条消息是工具动作，接着的并进去
	var refused engine.Message // 它要是被挡在自己的文件夹里了，就是它
	for _, m := range t.msgs {
		e := chat.Entry{ID: m.ID, At: m.At}
		was := run
		run = false
		switch m.Kind {
		case whale.KindUser:
			if replaced[m.ID] {
				continue
			}
			e.Kind, e.Text, e.Attachments, e.Delivery = chat.User, m.Text, t.attachments(m), deliveries[m.State]
			e.Points = pointed(m.Spots)
		case whale.KindWhale:
			writing := m.State == whale.StateStreaming
			if m.Text == "" && !writing {
				continue // 还没写出字就停了
			}
			e.Kind, e.Text, e.Writing = chat.Whale, m.Text, writing
		case whale.KindTool:
			if m.Tool.Tool == askTool && m.Tool.Whale == "" {
				continue // 提问自己有一张卡片，问了自己鲸鱼的才是一步
			}
			if toolname.Loads(m.Tool.Tool) || forwards(m.Tool.Tool, m.Tool.Args) {
				run = was // 载入工具是鲸鱼自己的准备，转发自己有一行，前后的动作照样连成一条
				continue
			}
			if note := progress(m); note != "" { // 报的进度自己一行，前后的动作在它这里断开
				e.Kind, e.Text = chat.Progress, note
				break
			}
			run = true
			if !was {
				e.Kind, e.Activity = chat.Tool, &chat.Activity{}
				out = append(out, e)
			}
			a := out[len(out)-1].Activity
			if was && again(refused, m) {
				a.Steps = a.Steps[:len(a.Steps)-1]
			}
			refused = m
			a.Steps = append(a.Steps, t.step(m, asked[m.ID]))
			a.Running = a.Running || m.State == whale.StateStreaming
			continue
		case whale.KindApproval:
			e.Kind, e.Request = chat.Approval, t.l.request(*m.Ask)
		case whale.KindQuestion:
			e.Kind, e.Question = chat.Question, question(*m.Ask)
		case whale.KindSystem:
			notice(&e, *m.Notice)
		case whale.KindTask:
			if m.Outcome != nil {
				outcome(&e, *m.Outcome)
				break
			}
			e.Kind, e.Task = chat.Task, m.Task.ID
		case whale.KindRoutine:
			t.l.ranBy(&e, *m.Run)
		case whale.KindOffer:
			e.Kind, e.Offer = chat.Offer, t.l.offer(*m.Offer)
		case whale.KindWay:
			if m.Way.Status == engine.WayDropped {
				continue // 你自己开口定了，或者换成了更新的一条
			}
			e.Kind, e.Way = chat.Way, wayOffer(*m.Way)
		case whale.KindTrial:
			e.Kind, e.Text, e.Trial = chat.Trial, triedLine(*m.Trial), &chat.Tried{Routine: m.Trial.RoutineID, Now: m.Trial.Status == routine.StatusRunning}
		case whale.KindHandoff:
			e.Kind, e.Handover = chat.Handoff, handover(*m.Handoff)
			e.Handover.Files = t.attachments(m)
			if m.Reply != nil {
				e.Handover.Reply = replied(*m.Reply)
			}
		case whale.KindFile:
			e.Kind, e.Text, e.Files = chat.File, m.Text, t.l.delivered(m)
		default:
			// 以后多出来的种类，先说有这么一条，不装作没有。
			e.Kind, e.Notice, e.Text = chat.Notice, chat.NoticeInfo, cmp.Or(m.Text, locales.ChatUnknown())
		}
		out = append(out, e)
	}
	return out
}

// progress 是一步报进度报的那句话。别的事，没报成的，都是空的。
func progress(m engine.Message) string {
	if do, _ := verbOf(m.Tool.Tool); do != chat.DeedProgress || m.Tool.Failed || m.State == whale.StateStopped {
		return ""
	}
	var a struct{ Note string }
	if json.Unmarshal(m.Tool.Args, &a) != nil {
		return "" // 还没写完的参数
	}
	return strings.TrimSpace(a.Note)
}

// refusal 是 dsh 把一步挡在鲸鱼自己的文件夹里时，写在结果里的话。鲸鱼照它说的，把同一步拿来问你。
const refusal = "[sandbox: escalation available"

// again 报告 m 是不是 was 被挡下以后拿来问你的同一步。被挡的那次什么都没做成，不另算一步。
func again(was, m engine.Message) bool {
	if was.Tool == nil || was.Tool.Tool != m.Tool.Tool || !strings.Contains(was.Tool.Output, refusal) {
		return false
	}
	return bytes.Equal(essence(was.Tool.Args), essence(m.Tool.Args))
}

// essence 是一步的参数去掉不影响做什么的那几样，次序固定。
func essence(raw json.RawMessage) []byte {
	var args map[string]json.RawMessage
	if json.Unmarshal(raw, &args) != nil {
		return raw
	}
	for _, k := range harmless {
		delete(args, k)
	}
	data, err := json.Marshal(args)
	if err != nil {
		return raw
	}
	return data
}

// toolOf 找第 i 条审批问的是前面哪一步工具动作：同一个工具、同样的参数，离得最近的那次。
func (t *talk) toolOf(i int, taken map[int64]engine.AskStatus) int64 {
	a := t.msgs[i].Ask
	for i--; i >= 0 && t.msgs[i].Kind != whale.KindUser; i-- {
		m := t.msgs[i]
		if _, used := taken[m.ID]; used || m.Kind != whale.KindTool || m.Tool.Tool != a.Tool {
			continue
		}
		if a.Unseen || bytes.Equal(compact(m.Tool.Args), compact(a.Args)) {
			return m.ID
		}
	}
	return 0
}

func compact(raw json.RawMessage) []byte {
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil {
		return raw
	}
	return b.Bytes()
}

var deliveries = map[engine.State]chat.Delivery{
	whale.StateSending: chat.Sending, whale.StateSent: chat.Sent, whale.StateFailed: chat.Unsent,
}

// step 是工具的一步。没批准的不能写成做了，停掉的不能写成做完了。
func (t *talk) step(m engine.Message, asked engine.AskStatus) chat.Step {
	do, object := deedOf(m.Tool.Tool, m.Tool.Summary, m.Tool.Args)
	if m.Tool.Whale != "" { // 支线要问的，先问了自己的鲸鱼
		do, object = chat.DeedAskOwn, m.Tool.Whale
	}
	s := chat.Step{Do: do, Object: object, Files: touched(m.Tool.Tool, m.Tool.Args, t.l.dirOf(t.whale)), Output: m.Tool.Output, Failed: m.Tool.Failed, Took: m.Tool.Took}
	if m.State == whale.StateDone && !m.Tool.Succeeded && slices.Contains([]chat.Deed{chat.DeedReady, chat.DeedPageGuide, chat.DeedPageBuild}, do) {
		s.Failed = true // 我们自己的命令说没成，就不能写成做了
	}
	switch {
	case asked == approval.Pending:
		s.Held = chat.HeldWaiting
	case asked == approval.Denied:
		s.Held, s.Output, s.Failed = chat.HeldSkipped, "", false
	case m.State == whale.StateStopped:
		s.Held, s.Failed = chat.HeldCutOff, true
	case do == chat.DeedComputer && m.State == whale.StateStreaming:
		s.Now = t.l.hands(t.whale, t.task)
	}
	return s
}

// boxed 是应用自己往这头鲸鱼的输入框里放了东西，叫开着它的对话重读。
func (t *talk) boxed() { t.tell(chat.Event{What: chat.Boxed}) }
