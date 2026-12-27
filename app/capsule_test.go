package app_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/theme"
)

// inTalk 报告对话那一块里此刻看不看得到写着 words 的东西。左右两栏和工具栏里的不算。
func (d *desk) inTalk(words string) bool {
	for _, a := range d.AccessAll() {
		b := a.Bounds
		if strings.Contains(a.Name, words) && b.W > 0 && b.H > 0 && b.Y > theme.BarHeight && b.Y < theme.WindowHeight &&
			b.X >= theme.SidebarWidth && b.X+b.W <= theme.WindowWidth-theme.InspectorWidth {
			return true
		}
	}
	return false
}

// onPage 报告这句话在推进来的那一页上看得见：从左栏右边到窗口右边。
func (d *desk) onPage(words string) bool {
	for _, a := range d.AccessAll() {
		b := a.Bounds
		if strings.Contains(a.Name, words) && b.W > 0 && b.H > 0 && b.Y > theme.BarHeight && b.Y < theme.WindowHeight && b.X >= theme.SidebarWidth {
			return true
		}
	}
	return false
}

// scrollAway 让鲸鱼在后面又说了很多话，要看的东西就翻到上面去了。
func (d *desk) scrollAway(whale int64) {
	d.world.Reply(whale, strings.Repeat("先记一笔，回头一起看。\n\n", 60))
	d.step(600)
	d.Advance(settle)
}

func (d *desk) clickCapsule(t *testing.T) {
	t.Helper()
	d.ClickAt(d.capsule(t).Center())
	d.Advance(settle)
	d.Advance(settle)
}

// 胶囊里写着的那件事，点它就到眼前：批准和提问都算，任务里的推进来任务那一页。
func TestClickingTheCapsuleGoesToWhatWaits(t *testing.T) {
	var asked, inside bool
	seen := map[int64]bool{}
	for _, it := range fake.New(func() time.Time { return noon }, 0).Services().Pending.Items() {
		if seen[it.Whale] {
			continue // 胶囊写的是等得最久的那一件
		}
		seen[it.Whale] = true
		asked, inside = asked || it.Question != nil, inside || it.In != 0
		d := open(t, setup{history: 40, saved: app.Saved{Whale: it.Whale}})
		words := waitingWords(it)
		d.scrollAway(it.Whale)
		if d.inTalk(words) {
			t.Fatalf("翻走以后 %q 还在眼前，试不出来", words)
		}
		d.clickCapsule(t)
		if it.In != 0 { // 任务里的事在任务那一页的经过里定
			k, _ := d.world.Services().Tasks.Task(it.In)
			if head, _ := d.workHead(); head.Name != k.Title || !d.onPage(words) {
				t.Errorf("鲸鱼 %d：点了胶囊，没推进来「%s」那一页，或者 %q 不在眼前", it.Whale, k.Title, words)
			}
		} else if !d.inTalk(words) {
			t.Errorf("鲸鱼 %d：点了胶囊，%q 没到眼前（在后台任务里 %v）", it.Whale, words, it.In != 0)
		}
		d.Close()
	}
	if !asked || !inside {
		t.Fatalf("假数据里没试到提问（%v）或者后台任务里的事（%v）", asked, inside)
	}
}

func waitingWords(it pending.Item) string {
	if it.Question != nil {
		return it.Question.Ask
	}
	return it.Request.Title
}

// 没有等你的事，胶囊不是按钮，点了什么都不动。
func TestClickingAQuietCapsuleDoesNothing(t *testing.T) {
	w := fake.New(func() time.Time { return noon }, 0)
	items := w.Services().Pending.Items()
	quiet := int64(0)
	for _, k := range w.Services().Whales.Whales() {
		if !k.Archived && !slices.ContainsFunc(items, func(it pending.Item) bool { return it.Whale == k.ID }) {
			quiet = k.ID
			break
		}
	}
	d := open(t, setup{history: 40, saved: app.Saved{Whale: quiet}})
	d.scrollAway(quiet)
	before := d.Texts()
	at := d.capsule(t).Center()
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && a.Bounds.W > 0 && a.Bounds.Y+a.Bounds.H <= theme.BarHeight && at.X > a.Bounds.X && at.X < a.Bounds.X+a.Bounds.W && at.Y > a.Bounds.Y && at.Y < a.Bounds.Y+a.Bounds.H {
			t.Errorf("没有等你的事，胶囊上却有一颗按钮 %q", a.Name)
		}
	}
	d.clickCapsule(t)
	if got := d.Texts(); !slices.Equal(got, before) {
		t.Errorf("点了以后画面变了：%q，原来是 %q", got, before)
	}
}
