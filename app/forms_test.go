package app_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/app/updates"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
	"github.com/liustack/mywhale/update"
)

func (d *drawer) asked() bool {
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleDialog || a.Role == ui.RoleAlertDialog {
			return true
		}
	}
	return false
}

// 表单跟着窗口走：开着表单把窗口关了，下次打开只有窗口，不会又弹出一张。写过字的给一句能接着写。
func TestAFormGoesWithItsWindow(t *testing.T) {
	again := func(t *testing.T, d *drawer, w interface {
		View()
		Closed()
	}) *drawer {
		t.Helper()
		d.Close()
		w.Closed()
		n := &drawer{desk: d.desk, skills: d.skills, plugs: d.plugs}
		n.mount(t, prefsSetup{still: true}, w.View, theme.LibraryWidth, theme.LibraryHeight)
		return n
	}
	t.Run("skill", func(t *testing.T) {
		d := skillsIn(t, prefsSetup{still: true})
		d.do(t, "新建技能…")
		d = again(t, d, d.skills)
		if d.asked() || d.HasText("接着写") {
			t.Fatalf("什么都没写，再打开却是 %q", d.Texts())
		}
		d.do(t, "新建技能…")
		d.write(t, "名字", "月报")
		d.skills.Show(skills.At{ID: 1001})
		d = again(t, d, d.skills)
		if d.asked() {
			t.Error("再打开又弹出了表单")
		}
		if !d.row(t, "周报").Selected {
			t.Error("没停在点的那一个上")
		}
		d.do(t, "接着写")
		if a, ok := d.AccessByRole(ui.RoleTextField, "名字"); !ok || a.Value != "月报" {
			t.Errorf("接着写，名字里是「%s」", a.Value)
		}
		d.do(t, "取消")
		d = again(t, d, d.skills)
		if d.HasText("接着写") {
			t.Error("取消的时候问过了，再打开又问一遍")
		}
	})
	t.Run("connector", func(t *testing.T) {
		d := connectorsIn(t, prefsSetup{still: true})
		d = again(t, d, d.plugs)
		if d.HasText("接着填") {
			t.Fatal("没填过，却说没存")
		}
		d.do(t, "新建连接器…")
		d = again(t, d, d.plugs)
		if d.asked() || d.HasText("接着填") {
			t.Fatalf("什么都没填，再打开却是 %q", d.Texts())
		}
		d.do(t, "新建连接器…")
		d.write(t, "网址", "https://issues.example.com")
		d = again(t, d, d.plugs)
		if d.asked() {
			t.Error("再打开又弹出了表单")
		}
		d.do(t, "接着填")
		if a, ok := d.AccessByRole(ui.RoleTextField, "网址"); !ok || a.Value != "https://issues.example.com" {
			t.Errorf("接着填，网址里是「%s」", a.Value)
		}
	})
	t.Run("delete", func(t *testing.T) {
		d := connectorsIn(t, prefsSetup{still: true, h: 900})
		d.pick(t, "待办清单")
		d.do(t, "删掉连接器…")
		if !d.asked() {
			t.Fatalf("没问要不要删：%q", d.Texts())
		}
		d = again(t, d, d.plugs)
		if d.asked() {
			t.Error("再打开又问要不要删")
		}
	})
}

// 换语言时画面整个重画，开着的小窗口还在，写到一半的字也在，更新没成的那句话也没被收走。
func TestASheetStaysAsTheLanguageChanges(t *testing.T) {
	d := skillsIn(t, prefsSetup{still: true})
	d.do(t, "新建技能…")
	d.write(t, "名字", "月报")
	d.SetLocale("en")
	d.Advance(settle)
	if a, ok := d.AccessByRole(ui.RoleTextField, "Name"); !ok || a.Value != "月报" {
		t.Errorf("换了语言，名字那一格是「%s」", a.Value)
	}
	u := updatingIn(t, "zh-CN", &updater{}, updates.News{Undone: &update.Undone{Version: "1.1.0", Reason: "exit status 2"}})
	u.SetLocale("en")
	u.Advance(settle)
	if !u.HasText(locales.UpdateGotIt()) {
		t.Errorf("更新没成的那句话没了：%q", u.Texts())
	}
}
