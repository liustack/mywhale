package app_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
)

// onTheDevMac 跳过基准截图，除非在开发用的 Mac 上跑。截图是在那台 Mac 上出的，
// 换一个 macOS 版本，字和图标的笔画就不一样。GitHub 上的机器设了 CI。
func onTheDevMac(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("字体和图标只在 macOS 上是这个样子")
	}
	if os.Getenv("CI") != "" {
		t.Skip("基准截图只在开发用的 Mac 上比")
	}
}

// 基准截图，浅色深色各一套。改了外观就用 MYGO_UPDATE_GOLDEN=1 重出，看过再提交。
func TestLook(t *testing.T) {
	onTheDevMac(t)
	scenes := map[string]struct {
		saved app.Saved
		do    func(d *desk)
		make  func(now func() time.Time, history int) *fake.World // 不写就是各种状态凑齐的那一份
	}{
		"main":     {},
		"calm":     {make: fake.Calm},
		"ledger":   {saved: app.Saved{Whale: fake.Accounts}},
		"approval": {saved: app.Saved{Whale: fake.Release}},
		"handed":   {saved: app.Saved{Whale: fake.Practice}},
		"largest":  {saved: app.Saved{TextSize: 20}},
		"behind":   {do: func(d *desk) { d.SetWindowActive(false) }},
		"steps": {make: fake.Calm, saved: app.Saved{Whale: fake.Accounts}, do: func(d *desk) {
			if err := d.Click("读了 2 个文件，写了 1 个文件"); err != nil {
				t.Error(err)
			}
		}},
		"tray": {do: func(d *desk) { d.Key(ui.Cmd|ui.Shift, ui.KeyI) }},
		"given-up": {make: fake.Calm, do: func(d *desk) { // 一条自动化连着没做成，停用了
			d.world.GiveUp()
			d.Key(ui.Cmd|ui.Shift, ui.KeyI)
		}},
		"writing": {make: fake.Calm, saved: app.Saved{Whale: fake.Accounts}, do: func(d *desk) { d.world.Write(fake.Accounts) }}, // 埋头写一个很长的文件，还没动手
		"bring": {make: fake.Calm, do: func(d *desk) { // 输入区里有一个文件和一个文件夹，手上还拖着，停在左栏一头鲸鱼上
			dir := filepath.Join(t.TempDir(), "三月发票")
			sheet := filepath.Join(filepath.Dir(dir), "报价.xlsx")
			if err := errors.Join(os.Mkdir(dir, 0o700), os.WriteFile(sheet, make([]byte, 24_000), 0o600)); err != nil {
				t.Fatal(err)
			}
			d.DropFiles(ui.Point{X: 620, Y: 400}, sheet, dir)
			d.DragFiles(rowOf(t, d, fake.Accounts))
		}},
	}
	for name, sc := range scenes {
		for tag, dark := range map[string]bool{"light": false, "dark": true} {
			t.Run(name+"-"+tag, func(t *testing.T) {
				make := sc.make
				if make == nil {
					make = fake.New
				}
				d := open(t, setup{dark: dark, saved: sc.saved, still: true, world: make(func() time.Time { return noon }, 40)})
				if sc.do != nil {
					sc.do(d)
				}
				d.Advance(settle)
				apptest.Match(t, d.Tester, "testdata/"+name+"-"+tag+".png", golden.Tolerance{Channel: 6, PerMille: 2})
			})
		}
	}
}

// 连接器窗口的两张：有鲸鱼用不了的那一个，和填表的小窗口。
func TestLookOfConnectors(t *testing.T) {
	onTheDevMac(t)
	for name, steps := range map[string][]string{"connectors": nil, "connector-form": {"编辑…"}} {
		for tag, dark := range map[string]bool{"light": false, "dark": true} {
			t.Run(name+"-"+tag, func(t *testing.T) {
				d := connectorsIn(t, prefsSetup{dark: dark, still: true})
				d.pick(t, "待办清单")
				d.do(t, steps...)
				apptest.Match(t, d.Tester, "testdata/"+name+"-"+tag+".png", golden.Tolerance{Channel: 6, PerMille: 2})
			})
		}
	}
}

// 设置的三页，窗口都是里面的东西要的那么大。
func TestLookOfSettings(t *testing.T) {
	onTheDevMac(t)
	for _, p := range panes {
		for tag, dark := range map[string]bool{"light": false, "dark": true} {
			t.Run(string(p)+"-"+tag, func(t *testing.T) {
				d := prefs(t, prefsSetup{dark: dark, still: true, pane: p, updates: true})
				apptest.Match(t, d.Tester, "testdata/settings-"+string(p)+"-"+tag+".png", golden.Tolerance{Channel: 6, PerMille: 2})
			})
		}
	}
}

// 技能的窗口：居中一列，没生效的在前。点一个推进来它那一页，从头到尾。
func TestLookOfSkills(t *testing.T) {
	onTheDevMac(t)
	for tag, dark := range map[string]bool{"light": false, "dark": true} {
		t.Run(tag, func(t *testing.T) {
			d := skillsIn(t, prefsSetup{dark: dark, still: true})
			apptest.Match(t, d.Tester, "testdata/skills-list-"+tag+".png", golden.Tolerance{Channel: 6, PerMille: 2})
			d.pick(t, "meeting-notes")
			apptest.Match(t, d.Tester, "testdata/skills-"+tag+".png", golden.Tolerance{Channel: 6, PerMille: 2})
		})
	}
}
