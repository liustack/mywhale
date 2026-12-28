package app_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/tasks"
)

const (
	doubts = "已经看完 13 家，有两家拿不准：住客一半说安静，一半说隔壁说话都听得见。我先都留着，看完再下判断。"
	first  = "先收了 20 家：上野的 6 家，浅草和藏前的 14 家。浅草那边安静，也便宜一截，先从那边看起。"
)

// quoting 是开着的一条对话，选得中里面的话。
func quoting(t *testing.T, o setup) *looking {
	t.Helper()
	world, _ := owned(t)
	o.world, o.saved = world, app.Saved{Whale: fake.Tokyo}
	return &looking{viewing: &viewing{desk: open(t, o)}}
}

// 选中鲸鱼回答里的一段，和在文件里一样说得着：引到输入框上面，说出去带着那一段，点它回到那一条。
func TestPointingAtWhatTheWhaleSaid(t *testing.T) {
	for _, dark := range []bool{false, true} {
		l := quoting(t, setup{dark: dark})
		name := map[bool]string{false: "light", true: "dark"}[dark]
		l.choose(t, doubts)
		l.shoot(t, "answer-chosen-"+name)
		l.says(t)
		if _, ok := l.starts("第 1 处，" + doubts); !ok {
			t.Fatalf("输入框上面没有那一段，写着的是 %q", l.Texts())
		}
		l.Type("哪两家？")
		l.shoot(t, "answer-chip-"+name)
		l.press(0, ui.KeyEnter)
		said := l.sent(t)
		if said.Text != "哪两家？" || len(said.Points) != 1 || said.Points[0].Raw != doubts || said.Points[0].Message == 0 || said.Points[0].Path != "" {
			t.Fatalf("进了对话的是 %+v", said)
		}
		l.step(20)
		l.Advance(settle)
		l.shoot(t, "answer-said-"+name)
		if a, ok := l.starts("第 1 处"); !ok {
			t.Errorf("你那句话上面没有那一段，写着的是 %q", l.Texts())
		} else {
			l.ClickAt(center(a.Bounds))
			l.Advance(settle)
		}
		if !l.HasText(doubts) {
			t.Error("点了那一段，没有回到那一条")
		}
		l.tidy(t)
	}
}

// 只有鲸鱼说的话引得了，你自己说的不行。右键菜单里也有。
func TestOnlyTheWhalesWordsAreQuoted(t *testing.T) {
	l := quoting(t, setup{})
	l.choose(t, "行程的封面，做个能转的灯笼。")
	if _, ok := l.AccessNamed("说说这里"); ok {
		t.Error("你自己说的话旁边也有「说说这里」")
	}
	if err := l.RightClick(doubts); err != nil {
		t.Fatal(err)
	}
	if err := l.ChooseMenuItem("说说这里"); err == nil {
		t.Error("没选中鲸鱼的话，右键菜单里也有「说说这里」")
	}
	l.press(0, ui.KeyEscape)
	l.choose(t, doubts)
	if err := l.RightClick(doubts); err != nil {
		t.Fatal(err)
	}
	if err := l.ChooseMenuItem("说说这里"); err != nil {
		t.Fatalf("选中了，右键菜单里没有「说说这里」：%v", err)
	}
	l.Advance(settle)
	if _, ok := l.starts("第 1 处"); !ok {
		t.Errorf("输入框上面没有那一段，写着的是 %q", l.Texts())
	}
}

// 拖到底下的输入框上才松手，回到对话里按钮就出来。
func TestLettingGoOutsideTheChat(t *testing.T) {
	l := quoting(t, setup{})
	field, ok := l.starts("跟东京之行说")
	if !ok {
		t.Fatalf("没有输入框，写着的是 %q", l.Texts())
	}
	for _, a := range l.AccessAll() {
		if a.Name == doubts && a.Role == ui.RoleText {
			l.Drag(ui.Point{X: a.Bounds.X + 4, Y: a.Bounds.Y + 8}, center(field.Bounds))
			l.MoveTo(center(a.Bounds))
			break
		}
	}
	l.Advance(settle)
	l.says(t)
	if _, ok := l.starts("第 1 处"); !ok {
		t.Errorf("输入框上面没有那一段，写着的是 %q", l.Texts())
	}
}

// 支线自己的那一页也一样，话交给这条支线。
func TestPointingAtWhatATaskSaid(t *testing.T) {
	l := quoting(t, setup{})
	l.tap(t, survey+"，在做")
	l.Advance(settle)
	l.choose(t, first)
	l.shoot(t, "thread-chosen")
	l.says(t)
	l.Type("便宜多少？")
	l.shoot(t, "thread-chip")
	l.press(0, ui.KeyEnter)
	l.step(20)
	l.Advance(settle)
	l.shoot(t, "thread-said")
	if a, ok := l.starts("第 1 处"); !ok || !strings.Contains(a.Name, first) || !l.HasText("便宜多少？") {
		t.Errorf("它的经过里是 %q", l.Texts())
	}
	for _, e := range l.world.Services().Conversations.Entries(fake.Tokyo, 0, 200) {
		if e.Kind == chat.User && len(e.Points) > 0 {
			t.Errorf("跟支线说的进了目标的对话：%+v", e)
		}
	}
	l.tidy(t)
}

// 停下的支线不再收话，底下没有输入框，它的话也就引不了。
func TestAStoppedTaskIsNotQuoted(t *testing.T) {
	l := quoting(t, setup{})
	l.tap(t, survey+"，在做")
	l.world.Work(fake.TaskSurvey, func(k *tasks.Task) { k.Phase = tasks.Stopped })
	l.Advance(settle)
	l.choose(t, first)
	if _, ok := l.AccessNamed("说说这里"); ok {
		t.Error("没有输入框，还有「说说这里」")
	}
}
