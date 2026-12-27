package app_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// ⌘Return 在每张表的每一格里都是交。先停在名字那一格，再停在一颗按钮上，两回都要存下、关掉。
func TestCommandReturnHandsInEveryForm(t *testing.T) {
	type form struct {
		open  func()
		field string
		title string
		*ui.Tester
	}
	for name, start := range map[string]func() form{
		"鲸鱼": func() form {
			d := open(t, setup{still: true, h: 1600, w: theme.WindowWidth, saved: app.Saved{Whale: fake.Release}})
			return form{func() { d.command(t, "rename") }, "名字", "编辑「1.4 发版」", d.Tester}
		},
		"技能": func() form {
			d := skillsIn(t, prefsSetup{still: true, h: 900})
			d.pick(t, "周报")
			return form{func() { d.do(t, "编辑…") }, "名字", "编辑「周报」", d.Tester}
		},
		"连接器": func() form {
			d := connectorsIn(t, prefsSetup{still: true, h: 900})
			d.pick(t, "待办清单")
			return form{func() { d.do(t, "编辑…") }, "名字", "编辑「待办清单」", d.Tester}
		},
	} {
		for _, at := range []string{"名字", "取消"} {
			f := start()
			f.open()
			f.Advance(settle)
			if !f.HasText(f.title) {
				t.Errorf("%s：没打开「%s」，屏幕上是 %q", name, f.title, f.Texts())
				continue
			}
			role := ui.RoleTextField
			if at == "取消" {
				role = ui.RoleButton
			}
			for range 30 {
				if a, ok := f.AccessByRole(role, at); ok && a.Focused {
					break
				}
				f.Key(0, ui.KeyTab)
				f.Frame()
			}
			f.Key(ui.Cmd, ui.KeyEnter)
			f.Advance(settle)
			if f.HasText(f.title) {
				t.Errorf("%s：停在「%s」上按 ⌘Return，窗口还开着", name, at)
			}
		}
	}
}

// 一进来就是找东西的地方，光标已经在搜索框里，直接打字就开始找。
func TestSearchIsReadyWhereYouComeToFind(t *testing.T) {
	d := open(t, setup{still: true, h: 1600, w: theme.WindowWidth, saved: app.Saved{Whale: fake.Main}})
	d.tap(t, "记忆")
	if got := d.holds(); got != locales.MemorySearch() {
		t.Errorf("进了记忆，焦点在 %q", got)
	}
	s := skillsIn(t, prefsSetup{still: true, h: 900})
	if got := s.holds(); got != locales.SkillsSearch() {
		t.Errorf("打开技能窗口，焦点在 %q", got)
	}
}
