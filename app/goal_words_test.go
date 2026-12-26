package app_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/theme"
)

// narrow 是字最大的最小窗口，胶囊里写不下是哪一件。
func narrow() setup {
	largest := theme.TextSizes[len(theme.TextSizes)-1]
	return setup{w: theme.WindowMinWidth, h: theme.WindowMinHeight, saved: app.Saved{TextSize: largest}, still: true, lang: "en"}
}

// 胶囊里写不下是哪一件时，各说各的那件事：说做成了的、卡住的、没守住的都不是在等你批准。
func TestANarrowCapsuleSaysWhatKindOfThingWaits(t *testing.T) {
	for _, c := range []struct {
		name, want string
		whale      int64
		say        func(w *fake.World)
	}{
		{"reached", "Says it’s done", fake.Tokyo, func(w *fake.World) { w.ClaimDone(fake.Tokyo, "都订好了", false) }},
		{"stuck", "Stuck", fake.Tokyo, func(w *fake.World) { w.Stuck(fake.Tokyo, "订酒店要填护照号", "", false, false) }},
		{"missed", "Slipped", fake.Accounts, func(w *fake.World) { w.Stuck(fake.Accounts, "12 月 5 号前没对上账", "", true, false) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			apptest.In(t, "en")
			d := calm(t, narrow(), c.whale)
			c.say(d.world)
			d.Advance(time.Second)
			if !d.HasText(c.want) || d.HasText("Needs approval") {
				t.Errorf("胶囊里应当写「%s」：%q", c.want, d.Texts())
			}
		})
	}
}

// 说做成了的那件，左栏、胶囊和读屏都只说一遍它是什么，前面不再叠一句「等你定」。
func TestASaidDoneIsNamedOnce(t *testing.T) {
	d := calm(t, setup{still: true}, fake.Tokyo)
	d.world.ClaimDone(fake.Tokyo, "都订好了", false)
	d.Advance(time.Second)
	for _, a := range d.AccessAll() {
		if strings.Contains(a.Name, "等你定") {
			t.Errorf("叠了两句：%q", a.Name)
		}
	}
	for _, s := range d.Texts() {
		if strings.Contains(s, "等你定") {
			t.Errorf("叠了两句：%q", s)
		}
	}
}

// 假数据里应用自己写的提醒那几个字也从目录里取，英文界面上不冒中文。
func TestTheDemoReminderIsSaidInTheReadersLanguage(t *testing.T) {
	apptest.In(t, "en")
	ui.NewTester(func() {}, 1, 1).Close() // 上一张界面定过的语言还记着，假数据造的时候要读，先清掉
	d := calm(t, setup{still: true, lang: "en"}, fake.Tokyo)
	for _, s := range d.Texts() {
		if strings.Contains(s, "提醒 ·") {
			t.Errorf("英文界面上写着 %q", s)
		}
	}
	if !d.HasText("Reminder · Today") {
		t.Errorf("提醒底下没写是什么时候的：%q", d.Texts())
	}
	runs := d.world.Services().Routines
	for _, r := range runs.Routines(fake.Tokyo) {
		all, err := runs.Runs(r.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, run := range all {
			if run.Line == "提醒过了" {
				t.Errorf("英文界面的记录里写着 %q", run.Line)
			}
		}
	}
}

// 菜单栏和左栏右键里两项归档一个顺序：先「做成并归档」，再「归档」。
func TestMarkDoneAndArchiveComesFirstInTheMenuBar(t *testing.T) {
	d := calm(t, setup{}, fake.Builds)
	var ids []string
	for _, g := range d.win.Commands() {
		for _, c := range g.Commands {
			if c.ID == "archive" || c.ID == "archive-done" {
				ids = append(ids, c.ID)
			}
		}
	}
	if !slices.Equal(ids, []string{"archive-done", "archive"}) {
		t.Errorf("菜单栏里是 %v", ids)
	}
}

// 右栏的「怎么才算」点开以后，几行字右边和左边一样让开底板的边，紧跟着它的标题。
func TestHowYoullKnowSitsInsideItsPlate(t *testing.T) {
	d := calm(t, setup{still: true}, fake.Release)
	long := "v1.4.0 的 tag 打好，安装包在 GitHub Releases 上，发布说明和公告都放上官网"
	d.world.Counts(fake.Release, whales.Proven, long)
	d.Advance(time.Second)
	var button, line ui.Rect
	for _, a := range d.AccessAll() {
		if a.Name == "怎么才算" && a.Role == ui.RoleButton {
			button = a.Bounds
			d.ClickAt(center(a.Bounds))
		}
	}
	d.Advance(time.Second)
	for _, a := range d.AccessAll() {
		if a.Name == "怎么算成："+long && a.Bounds.X > button.X-theme.MD {
			line = a.Bounds
		}
	}
	if button.W == 0 || line.W == 0 {
		t.Fatalf("没找到那一段：%v %v", button, line)
	}
	// 底板右边离窗口边 PanelInset，字离底板再让 MD。
	if right, most := line.X+line.W, theme.WindowWidth-theme.PanelInset-theme.MD; right > most+0.5 {
		t.Errorf("字的右边到了 %v，最多到 %v", right, most)
	}
	if gap := line.Y - (button.Y + button.H); gap > theme.MD+theme.Lead {
		t.Errorf("标题和字之间空了 %v", gap)
	}
}

// 窄窗口里在对话里就地改目标，「回到最新」不压在那张卡片的「Save」上。
func TestTheWayToTheLatestLeavesTheEditCardAlone(t *testing.T) {
	apptest.In(t, "en")
	d := calm(t, narrow(), fake.Release)
	d.world.Counts(fake.Release, whales.Proven, "v1.4.0 的 tag 打好，安装包在 GitHub Releases 上")
	d.Advance(time.Second)
	d.tap(t, "How you’ll know:")
	save, ok := d.starts("Save")
	if !ok {
		t.Fatalf("没打开那张卡片：%q", d.Texts())
	}
	if latest, ok := d.starts("Go to Latest"); ok && latest.Bounds.Y < save.Bounds.Y+save.Bounds.H && latest.Bounds.X < save.Bounds.X+save.Bounds.W && latest.Bounds.X+latest.Bounds.W > save.Bounds.X {
		t.Errorf("「回到最新」%v 压在「Save」%v 上", latest.Bounds, save.Bounds)
	}
}
