package chat_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// live 是正在进行的一条对话，下一步发生什么由测试说。
type live struct {
	chat.Conversations
	all  []chat.Entry
	pace chat.Pace
	tell func(chat.Event)
}

func (l *live) Watch(_ int64, _ int, fn func(chat.Event)) ([]chat.Entry, chat.Pace, func()) {
	l.tell = fn
	return l.all, l.pace, func() {}
}

func (l *live) Entries(int64, int64, int) []chat.Entry { return nil }

func (l *live) Inside(_ int64, n int, fn func(chat.Event)) ([]chat.Entry, chat.Pace, func()) {
	return l.Watch(0, n, fn)
}

// going 打开一条还在进行的对话，里面已经有 all 这几条。
func going(t *testing.T, pace chat.Pace, all ...chat.Entry) (*talk, *live) {
	t.Helper()
	for i := range all {
		all[i].ID, all[i].At = int64(i+1), noon
	}
	world := fake.New(func() time.Time { return noon }, 0)
	l := &live{Conversations: world.Services().Conversations, all: all, pace: pace}
	return startOn(t, world, l, fake.Newborn), l
}

// does 让几件事接连发生，画面跟上。
func (k *talk) does(l *live, evs ...chat.Event) {
	for _, ev := range evs {
		l.tell(ev)
	}
	k.Frame()
	k.Frame()
}

// alive 是对话里活着的那几行怎么说，从上到下。
func (k *talk) alive() (out []string) {
	for _, a := range k.AccessAll() {
		if a.Role == ui.RoleStatus && a.Bounds.H > 0 {
			out = append(out, a.Name)
		}
	}
	return out
}

func (k *talk) wants(t *testing.T, when string, want ...string) {
	t.Helper()
	if got := k.alive(); !slices.Equal(got, want) {
		t.Errorf("%s：活着的是 %q，应当是 %q", when, got, want)
	}
}

func said(text string) chat.Entry { return chat.Entry{Kind: chat.Whale, Text: text} }

func asked(text string) chat.Entry {
	return chat.Entry{Kind: chat.User, Text: text, Delivery: chat.Sent}
}

func ran(running bool) chat.Entry {
	return chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Running: running, Steps: []chat.Step{{Do: chat.DeedRun, Object: "ls"}}}}
}

const mulling = "在想"

// 这一轮还在跑，对话末尾就有一行活的。已经有的不再说一遍，等你的时候不说它在想。
func TestTheEndOfATurnUnderWayIsAlive(t *testing.T) {
	writing := said("")
	writing.Writing = true
	ask := chat.Entry{Kind: chat.Approval, Request: &approvals.Request{ID: 9, Title: "删掉旧的", Commands: []string{"rm a"}, Verdict: approvals.Pending}}
	question := chat.Entry{Kind: chat.Question, Question: &approvals.Question{ID: 7, Ask: "留多久？", Options: []approvals.Option{{Title: "一个月"}, {Title: "半年"}}}}
	note := chat.Entry{Kind: chat.Progress, Text: "在找酒店"}
	for name, c := range map[string]struct {
		pace chat.Pace
		all  []chat.Entry
		want int
	}{
		"做完一步，在写很长的下一步": {chat.Busy, []chat.Entry{asked("写一个"), said("好"), ran(false)}, 1},
		"听到了，还没开口":      {chat.Busy, []chat.Entry{asked("写一个")}, 1},
		"说完一段，还没完":      {chat.Busy, []chat.Entry{asked("写一个"), said("先看看")}, 1},
		"报过进度又做了一步":     {chat.Busy, []chat.Entry{note, ran(false)}, 1},
		"正在停":           {chat.Stopping, []chat.Entry{asked("写一个"), ran(false)}, 0},
		"还没出字的回复自己说了":   {chat.Busy, []chat.Entry{asked("写一个"), writing}, 1},
		"工具自己转着":        {chat.Busy, []chat.Entry{asked("写一个"), ran(true)}, 0},
		"等你批准":          {chat.Busy, []chat.Entry{asked("写一个"), ask}, 0},
		"等你回答":          {chat.Busy, []chat.Entry{asked("写一个"), question}, 0},
		"最近的进度自己转着":     {chat.Busy, []chat.Entry{ran(false), note}, 0},
		"等的是支线，不是它":     {chat.Waiting, []chat.Entry{asked("写一个"), ran(false)}, 0},
		"完了":            {chat.Resting, []chat.Entry{asked("写一个"), ran(false)}, 0},
		"停不掉，卡片上说":      {chat.Unstopped, []chat.Entry{note, ran(false)}, 0},
	} {
		k, _ := going(t, c.pace, c.all...)
		if got := count(k, mulling); got != c.want {
			t.Errorf("%s：写了 %d 行「%s」，应当是 %d：%q", name, got, mulling, c.want, k.Texts())
		}
		if got := count(k, "正在停"); got != 0 != (c.pace == chat.Stopping) {
			t.Errorf("%s：写了 %d 行「正在停」", name, got)
		}
	}
}

func count(k *talk, text string) (n int) {
	for _, s := range k.Texts() {
		if s == text {
			n++
		}
	}
	return n
}

// 支线那一页是同一个控件。
func TestTheEndOfAThreadUnderWayIsAlive(t *testing.T) {
	world := fake.New(func() time.Time { return noon }, 0)
	l := &live{Conversations: world.Services().Conversations, pace: chat.Busy, all: []chat.Entry{{ID: 1, Kind: chat.Progress, At: noon, Text: "在找酒店"}, {ID: 2, Kind: chat.Tool, At: noon, Activity: ran(false).Activity}}}
	k := startOn(t, world, chat.Inside{Conversations: l, Task: 3}, fake.Newborn)
	k.wants(t, "做完一步", "在找酒店", mulling)
}

// 一步刚完、下一样马上就到，不闪一下。等久了才说，回复一出字、下一步一开始就收走。
func TestTheLastLineComesLateAndGoesAtOnce(t *testing.T) {
	k, l := going(t, chat.Busy, asked("写一个"), ran(true))
	done := ran(false)
	done.ID, done.At = 2, noon
	again := ran(true)
	again.ID, again.At = 2, noon
	again.Activity.Steps = append(slices.Clone(again.Activity.Steps), chat.Step{Do: chat.DeedRun, Object: "pwd"})

	k.does(l, chat.Event{What: chat.Changed, Entry: done})
	k.Advance(theme.TurnQuiet / 2)
	k.wants(t, "刚做完一步")
	k.does(l, chat.Event{What: chat.Changed, Entry: again})
	k.Advance(2 * theme.TurnQuiet)
	k.wants(t, "下一步马上就到")
	k.does(l, chat.Event{What: chat.Changed, Entry: done})
	k.Advance(2 * theme.TurnQuiet)
	k.wants(t, "很久没有动静", mulling)

	k.does(l, chat.Event{What: chat.Changed, Entry: again})
	k.Advance(time.Second)
	k.wants(t, "又动手了")
	k.does(l, chat.Event{What: chat.Changed, Entry: done})
	k.Advance(2 * theme.TurnQuiet)
	k.does(l, chat.Event{What: chat.Added, Entry: chat.Entry{ID: 3, Kind: chat.Whale, At: noon, Text: "写", Writing: true}})
	k.Advance(theme.TurnQuiet / 2)
	k.wants(t, "开始说话了")
	for range 6 {
		k.does(l, chat.Event{What: chat.Grew, Entry: chat.Entry{ID: 3}, Text: "好"})
		k.Advance(theme.TurnQuiet / 2)
		k.wants(t, "字还在出")
	}
	k.Advance(theme.TurnQuiet)
	k.wants(t, "话说到一半没了动静", mulling)
	k.does(l, chat.Event{What: chat.Paced, Pace: chat.Stopping})
	k.wants(t, "按了停", "正在停")
	k.does(l, chat.Event{What: chat.Paced, Pace: chat.Resting})
	k.Advance(time.Second)
	k.wants(t, "停下了")
}

// 它出现以后，走也好，换成回复也好，上面的话都不往下掉。
func TestTheLastLineNeverLetsTheTextFall(t *testing.T) {
	var all []chat.Entry
	for range 30 {
		all = append(all, asked("再找一家"), said("找到了"))
	}
	all = append(all, asked("量这一行"), ran(false))
	k, l := going(t, chat.Busy, all...)
	at := func() float32 {
		for _, a := range k.AccessAll() {
			if a.Role == ui.RoleListItem && strings.Contains(a.Name, "量这一行") {
				return a.Bounds.Y
			}
		}
		t.Fatalf("看不到那一行：%q", k.Texts())
		return 0
	}
	k.wants(t, "没有动静", mulling)
	was := at()
	again, done := ran(true), ran(false)
	again.ID, again.At, done.ID, done.At = int64(len(all)), noon, int64(len(all)), noon
	for _, e := range []chat.Entry{again, done} {
		k.does(l, chat.Event{What: chat.Changed, Entry: e})
		for range 60 {
			k.Advance(20 * time.Millisecond)
			if now := at(); now != was {
				t.Fatalf("它走和回来的时候，上面的话从 %v 到了 %v", was, now)
			}
		}
	}
	k.does(l, chat.Event{What: chat.Added, Entry: chat.Entry{ID: 99, Kind: chat.Whale, At: noon, Text: "写", Writing: true}})
	k.Advance(time.Second)
	if now := at(); now > was {
		t.Errorf("换成回复的时候，上面的话从 %v 掉到了 %v", was, now)
	}
	was = at()
	k.does(l, chat.Event{What: chat.Paced, Pace: chat.Resting})
	k.Advance(time.Second)
	if now := at(); now != was {
		t.Errorf("这一轮完了，上面的话从 %v 到了 %v", was, now)
	}
}

// 知道它在写哪个文件就说哪个。上面是一步刚做完的动作，就接在那一行上说，不另起一行。
func TestTheFileBeingWrittenIsNamed(t *testing.T) {
	for tag, want := range map[string][2]string{"zh-CN": {"正在写 鹈鹕.html", mulling}, "en": {"Writing 鹈鹕.html", "Thinking"}} {
		t.Run(tag, func(t *testing.T) {
			apptest.In(t, tag)
			making := chat.Event{What: chat.Drafting, Step: chat.Step{Do: chat.DeedWrite, Object: "/a/鹈鹕.html"}}
			k, l := going(t, chat.Busy, asked("画一只"))
			k.SetLocale(tag)
			k.Frame()
			k.wants(t, "还不知道写什么", want[1])
			k.does(l, making)
			k.wants(t, "知道了", want[0])
			k.does(l, chat.Event{What: chat.Drafting})
			k.wants(t, "这次没写成，重来", want[1])

			k, l = going(t, chat.Busy, asked("画一只"), ran(false))
			k.SetLocale(tag)
			k.does(l, making)
			if count(k, want[0]) != 1 || count(k, want[1]) != 0 {
				t.Errorf("应当只在动作那一行说 %q：%q", want[0], k.Texts())
			}
			k.does(l, chat.Event{What: chat.Drafting})
			if count(k, want[0]) != 0 {
				t.Errorf("不写了还说在写：%q", k.Texts())
			}
		})
	}
}
