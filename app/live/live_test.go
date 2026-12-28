package live_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liustack/mywhale/app"
	_ "github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/live"
	"github.com/liustack/mywhale/app/updates"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// rig 是一台真引擎和接在上面的适配，底下是假的 dsh。
type rig struct {
	*enginetest.World
	live   *live.Live
	sv     app.Services
	opened []string

	mu     sync.Mutex
	faults []string
}

func run(t *testing.T, f func(r *rig), config ...func(*engine.Config)) {
	t.Helper()
	enginetest.Run(t, func(w *enginetest.World) {
		r := &rig{World: w}
		r.attach()
		func() {
			defer func() { r.live.Close() }() // 半路失败也要收干净，不然看不到是哪里失败
			f(r)
			r.Settle()
		}()
		if len(r.faults) > 0 {
			t.Errorf("没料到的错：%q", r.faults)
		}
	}, config...)
}

func (r *rig) attach() {
	r.T.Helper()
	l, err := live.New(live.Config{Engine: r.Engine, Now: time.Now, Updates: updates.None(), Relaunch: func() { r.opened = append(r.opened, "relaunch") }, Open: func(url string) error { r.opened = append(r.opened, url); return nil }})
	if err != nil {
		r.T.Fatal(err)
	}
	r.live, r.sv = l, l.Services()
	r.sv.Faults(func(err error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.faults = append(r.faults, err.Error())
	})
}

// again 关掉重开，用同一个数据库。
func (r *rig) again(how func()) {
	r.T.Helper()
	r.live.Close()
	how()
	r.attach()
}

// Settle 等到都不动。数据库忙时会等一小会儿再试，那一会儿也看着像都不动，
// 所以让时间走过它。
func (r *rig) Settle() { r.Sleep(50 * time.Millisecond) }

// must 失败就停，成了就等到都不动。
func (r *rig) must(err error) {
	r.T.Helper()
	if err != nil {
		r.T.Fatal(err)
	}
	r.Settle()
}

func (r *rig) send(whale int64, text string) {
	r.T.Helper()
	r.must(r.sv.Conversations.Send(whale, chat.Draft{Text: text}))
}

// view 是界面手里的一条对话：照着给它的事件一步步改出来的。
type view struct {
	t       *testing.T
	mu      sync.Mutex
	entries []chat.Entry
	pace    chat.Pace
	paces   []chat.Pace
	grew    []string
	stop    func()
	step    atomic.Pointer[chat.Step] // 正写着的那一步，看的那一刻就可能有
}

func (r *rig) watch(whale int64, n int) *view {
	v := &view{t: r.T}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.entries, v.pace, v.stop = r.sv.Conversations.Watch(whale, n, v.take)
	return v
}

func (v *view) take(ev chat.Event) {
	if ev.What == chat.Drafting {
		v.step.Store(&ev.Step)
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	id := ev.Entry.ID
	if ev.What == chat.Paced {
		v.pace, v.paces = ev.Pace, append(v.paces, ev.Pace)
		return
	}
	at := -1
	for i, e := range v.entries {
		if e.ID == id {
			at = i
		}
	}
	switch ev.What {
	case chat.Added:
		if at >= 0 {
			v.t.Errorf("第 %d 条加了两次", id)
		}
		if n := len(v.entries); n > 0 && v.entries[n-1].ID > id {
			v.t.Errorf("第 %d 条加在了第 %d 条后面", id, v.entries[n-1].ID)
		}
		v.entries = append(v.entries, ev.Entry)
		return
	}
	if at < 0 {
		v.t.Errorf("没有第 %d 条，却说它变了：%+v", id, ev)
		return
	}
	switch ev.What {
	case chat.Changed:
		v.entries[at] = ev.Entry
	case chat.Grew:
		v.entries[at].Text += ev.Text
		v.grew = append(v.grew, ev.Text)
	case chat.Removed:
		v.entries = append(v.entries[:at:at], v.entries[at+1:]...)
	}
}

// lines 把一条对话写成一行一条，好比对。
func lines(es []chat.Entry) []string {
	out := []string{}
	for _, e := range es {
		out = append(out, line(e))
	}
	return out
}

func line(e chat.Entry) string {
	switch e.Kind {
	case chat.User:
		return fmt.Sprintf("你 %s: %s", e.Delivery, e.Text)
	case chat.Whale:
		if e.Writing {
			return "它在写: " + e.Text
		}
		return "它: " + e.Text
	case chat.Tool:
		var steps []string
		for _, s := range e.Activity.Steps {
			verb, object := s.Said()
			w := verb + " " + object
			if s.Failed {
				w += "（没成）"
			}
			steps = append(steps, w)
		}
		head := "做了"
		if e.Activity.Running {
			head = "在做"
		}
		return head + ": " + strings.Join(steps, "，")
	case chat.Approval:
		return fmt.Sprintf("审批 %s: %s", e.Request.Verdict, e.Request.Title)
	case chat.Question:
		return fmt.Sprintf("提问 %v %q 作废=%v: %s", e.Question.Picked, e.Question.Reply, e.Question.Lapsed, e.Question.Ask)
	case chat.Notice:
		s := fmt.Sprintf("提示 %s: %s", e.Notice, e.Text)
		if e.Detail != "" {
			s += "｜" + e.Detail
		}
		if e.Undo {
			s += "［能撤销］"
		}
		return s
	case chat.Progress:
		return "进度: " + e.Text
	case chat.Task:
		return strings.TrimSpace(fmt.Sprintf("支线 %d %s", e.Task, e.Text))
	case chat.Handoff:
		h := e.Handover
		if h.Back {
			return fmt.Sprintf("回话 %s→%s %s: %s", h.FromName, h.ToName, h.Status, h.What+h.Reason)
		}
		if h.Forward {
			return fmt.Sprintf("转发 %s→%s %s: %s", h.FromName, h.ToName, h.Status, h.What)
		}
		return fmt.Sprintf("交接 %s→%s %s: %s", h.FromName, h.ToName, h.Status, h.What)
	case chat.File:
		var names []string
		for _, f := range e.Files {
			names = append(names, fmt.Sprintf("%s#%d", f.Name, f.ID))
		}
		return "文件 " + strings.Join(names, " ") + " " + e.Text
	}
	return fmt.Sprintf("%s?", e.Kind)
}

func (v *view) lines() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return lines(v.entries)
}

func (v *view) want(want ...string) {
	v.t.Helper()
	if got := v.lines(); !slices.Equal(got, want) {
		v.t.Errorf("对话是\n  %s\n期望\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// same 核对：照事件改出来的，和现在重新读一遍的，一模一样。
func (v *view) same(r *rig, whale int64) {
	v.t.Helper()
	v.mu.Lock()
	defer v.mu.Unlock()
	fresh := r.sv.Conversations.Entries(whale, 0, len(v.entries)+100)
	if !reflect.DeepEqual(v.entries, fresh) {
		v.t.Errorf("照事件改出来的是\n  %s\n重新读的是\n  %s", strings.Join(lines(v.entries), "\n  "), strings.Join(lines(fresh), "\n  "))
	}
}

// state 是这一刻的一份抄件，看的时候事件还在来。
func (v *view) state() (entries []chat.Entry, pace chat.Pace) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.entries), v.pace
}

// drafts 是这一刻正写着哪一步。
func (v *view) drafts() string {
	if st := v.step.Load(); st != nil && st.Do != "" {
		return string(st.Do) + " " + st.Object
	}
	return ""
}

func (v *view) all() []chat.Entry { es, _ := v.state(); return es }

// walked 是忙不忙一路变过来的样子，pieces 是回复一截截长出来的。
func (v *view) walked() []chat.Pace {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.paces)
}

func (v *view) pieces() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.grew)
}
