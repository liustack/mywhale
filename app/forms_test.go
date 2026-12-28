package app_test

import (
	"image"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/app/updates"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
	"github.com/liustack/mywhale/update"
)

// sheet 是开着的那张表单，和里面能滚的那一块。
func (d *drawer) sheet(t testing.TB) (panel, fields ui.AccessInfo) {
	t.Helper()
	for _, a := range d.AccessAll() {
		switch {
		case a.Role == ui.RoleDialog:
			panel = a
		case a.Role == ui.RoleScroll && panel.Name != "" && a.Name == panel.Name:
			fields = a
		}
	}
	if panel.Name == "" || fields.Name == "" {
		t.Fatalf("没有开着的表单：%q", d.Texts())
	}
	return panel, fields
}

func (d *drawer) asked() bool {
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleDialog || a.Role == ui.RoleAlertDialog {
			return true
		}
	}
	return false
}

// bar 是一块能滚的地方右边那一道里，和底色不一样的最长一段有多少像素。没有滚动条就是 0。
func (d *drawer) bar(fields ui.AccessInfo) (most int) {
	img, at := d.Image(), fields.Bounds
	right := int((at.X + at.W) * 2)
	ground := img.RGBAAt(right+2, int(at.Y*2))
	for x := right - int(theme.MD*2) + 2; x < right; x++ { // 最左那一点是格子聚焦时的边
		run := 0
		for y := int(at.Y * 2); y < int((at.Y+at.H)*2); y++ {
			if img.RGBAAt(x, y) != ground {
				run++
				most = max(most, run)
			} else {
				run = 0
			}
		}
	}
	return most
}

// inked 是能滚的那一块底边往上 from 到 to 点之间，有没有画着看得清的东西。右边滚动条那一道不算。
func (d *drawer) inked(fields ui.AccessInfo, from, to float32) bool {
	img, at := d.Image(), fields.Bounds
	ground := img.RGBAAt(int((at.X+at.W)*2)+2, int(at.Y*2))
	far := func(a, b uint8) bool { return max(a, b)-min(a, b) > 3 }
	area := image.Rect(int(at.X*2), int((at.Y+at.H-to)*2), int((at.X+at.W-theme.MD)*2), int((at.Y+at.H-from)*2))
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			if c := img.RGBAAt(x, y); far(c.R, ground.R) || far(c.G, ground.G) || far(c.B, ground.B) {
				return true
			}
		}
	}
	return false
}

// mac 是系统平常的样子：滚动条盖在内容上，滚的时候才出来。always 是「系统设置」里选了始终显示。
func (d *drawer) mac(always bool) {
	d.SetPreferences(ui.Preferences{OverlayScrollbars: !always, AlwaysShowScrollbars: always, ReduceMotion: true})
	d.Advance(settle)
}

// 技能和连接器的窗口平常那么大，新建的表单装得下：不能滚，系统设成一直显示滚动条也没有滚动条。
// 它比窗口小，上下看得见窗口。
func TestANewFormFitsItsWindow(t *testing.T) {
	for _, lang := range []string{"zh-Hans", "en"} {
		for name, made := range map[string]func(t *testing.T) (*drawer, string){
			"skill": func(t *testing.T) (*drawer, string) {
				return skillsIn(t, prefsSetup{still: true, lang: lang}), locales.SkillsNew()
			},
			"connector": func(t *testing.T) (*drawer, string) {
				return connectorsIn(t, prefsSetup{still: true, lang: lang}), locales.ConnectorsNew()
			},
		} {
			t.Run(name+"-"+lang, func(t *testing.T) {
				apptest.In(t, lang)
				d, add := made(t)
				d.do(t, add)
				d.mac(true)
				panel, fields := d.sheet(t)
				if at := panel.Bounds; at.Y < theme.XL || at.Y+at.H > theme.LibraryHeight-theme.XL {
					t.Errorf("表单从 %v 到 %v，窗口才 %v 高", at.Y, at.Y+at.H, theme.LibraryHeight)
				}
				var last ui.AccessInfo
				for _, a := range d.AccessAll() {
					if a.Role == ui.RoleButton && a.Name == locales.CommonMore() {
						last = a
					}
				}
				if end := last.UnclippedBounds.Y + last.UnclippedBounds.H; end > fields.Bounds.Y+fields.Bounds.H {
					t.Errorf("「%s」到 %v，能看见的只到 %v", last.Name, end, fields.Bounds.Y+fields.Bounds.H)
				}
				if n := d.bar(fields); n > 0 {
					t.Errorf("装得下，却有一条 %d 像素的滚动条", n)
				}
			})
		}
	}
}

// 真装不下的时候和系统一样：刚打开滚动条亮一下，自己淡掉，滚的时候再出来，系统设成一直显示就一直在。
// 没有滚动条时，底下还没露出来的格子靠边上淡出去，滚到底不再淡。
func TestAFormWithMoreBelowScrollsLikeTheSystem(t *testing.T) {
	skill := func(dark bool) func(t *testing.T) (*drawer, func()) {
		return func(t *testing.T) (*drawer, func()) {
			d := skillsIn(t, prefsSetup{still: true, dark: dark, h: theme.LibraryShort})
			return d, func() {
				if err := d.Click("新建技能…"); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	whale := func(t *testing.T) (*drawer, func()) {
		apptest.In(t, "en")
		d := calm(t, narrow(), fake.Release)
		d.world.Counts(fake.Release, whales.Proven, "v1.4.0 的 tag 打好")
		d.Advance(time.Second)
		return &drawer{desk: *d}, func() { d.command(t, "rename") }
	}
	for name, made := range map[string]func(t *testing.T) (*drawer, func()){"skill": skill(false), "skill-dark": skill(true), "whale": whale} {
		t.Run(name, func(t *testing.T) {
			d, open := made(t)
			d.mac(false)
			open()
			d.Advance(400 * time.Millisecond) // 小窗口落定了，滚动条还没淡
			_, fields := d.sheet(t)
			if n := d.bar(fields); n < 40 {
				t.Errorf("刚打开，底下还有，滚动条只有 %d 像素", n)
			}
			d.Advance(5 * time.Second)
			if n := d.bar(fields); n > 0 {
				t.Errorf("没在滚，却有一条 %d 像素的滚动条", n)
			}
			if d.inked(fields, 0, 1) {
				t.Error("底下还有，边上没有淡出去")
			}
			d.Scroll(center(fields.Bounds), 0, 20)
			d.Advance(100 * time.Millisecond)
			if n := d.bar(fields); n < 40 {
				t.Errorf("正在滚，滚动条只有 %d 像素", n)
			}
			d.Advance(5 * time.Second)
			if n := d.bar(fields); n > 0 {
				t.Errorf("停下来了，滚动条还有 %d 像素", n)
			}
			d.mac(true)
			if n := d.bar(fields); n < 40 {
				t.Errorf("系统设成一直显示，滚动条只有 %d 像素", n)
			}
			d.mac(false)
			d.Scroll(center(fields.Bounds), 0, 2000)
			d.Advance(5 * time.Second)
			if !d.inked(fields, theme.XS, theme.XS+theme.MD) {
				t.Error("滚到底了，最后一格还淡着")
			}
		})
	}
}

// 摊开「更多」，新露出来的那几格自己滚到看得见的地方，不用你去找。
func TestMoreShowsWhatItOpens(t *testing.T) {
	d := skillsIn(t, prefsSetup{lang: "en"})
	apptest.In(t, "en")
	d.do(t, locales.SkillsNew())
	d.more(t)
	d.Advance(time.Second)
	a, ok := d.AccessByRole(ui.RoleTextField, locales.CommonFieldShortName())
	if _, fields := d.sheet(t); !ok || a.Bounds.H < a.UnclippedBounds.H || a.Bounds.Y+a.Bounds.H > fields.Bounds.Y+fields.Bounds.H-theme.EdgeFade {
		t.Errorf("短名那一格在 %v，看得见的是 %v，能滚的那块是 %v", a.UnclippedBounds, a.Bounds, fields.Bounds)
	}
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

// 窗口最小、字最大，小窗口还在窗口里面，按钮都看得见。更新说明和放回原样的单子再长也是在里面滚。
func TestSheetsStayInTheSmallestWindow(t *testing.T) {
	small := func(t *testing.T, lang string, whale int64) *desk {
		o := narrow()
		o.lang, o.saved.Whale = lang, whale
		return open(t, o)
	}
	for name, show := range map[string]func(t *testing.T, lang string) *desk{
		"update": func(t *testing.T, lang string) *desk {
			u := &updater{}
			u.set(func(s *update.Status) {
				s.Phase, s.Version = update.Ready, "1.1.0"
				s.Notes = map[string]string{"en": strings.Repeat("- Whales remember better\n", 30)}
			})
			d := updatingIn(t, lang, u, updates.News{})
			d.click(t, locales.UpdateRestart())
			d.Resize(theme.WindowMinWidth, theme.WindowMinHeight)
			return d
		},
		"undone": func(t *testing.T, lang string) *desk {
			d := updatingIn(t, lang, &updater{}, updates.News{Undone: &update.Undone{Version: "1.1.0", Reason: "exit status 2"}})
			d.Resize(theme.WindowMinWidth, theme.WindowMinHeight)
			return d
		},
		"put-back": func(t *testing.T, lang string) *desk {
			d := open(t, setup{lang: lang, still: true, saved: app.Saved{Whale: fake.Main}})
			k, _ := d.world.Services().Tasks.Task(fake.TaskReadme)
			d.opens(t, k)
			d.tap(t, locales.PutBackOpen())
			d.Resize(theme.WindowMinWidth, theme.WindowMinHeight)
			return d
		},
		"delete": func(t *testing.T, lang string) *desk {
			d := small(t, lang, fake.Accounts)
			d.command(t, "delete")
			return d
		},
		"rename": func(t *testing.T, lang string) *desk {
			d := small(t, lang, fake.Release)
			d.command(t, "rename")
			return d
		},
		"routine": func(t *testing.T, lang string) *desk {
			d := small(t, lang, fake.Release)
			d.command(t, "routine")
			return d
		},
		"learn": func(t *testing.T, lang string) *desk { d := small(t, lang, fake.Main); d.command(t, "learn"); return d },
		"tidied": func(t *testing.T, lang string) *desk {
			d := small(t, lang, fake.Main)
			d.command(t, "tidies")
			return d
		},
	} {
		for _, lang := range apptest.Languages {
			t.Run(name+"-"+lang, func(t *testing.T) {
				apptest.In(t, lang)
				d := show(t, lang)
				d.win.Text.Set(theme.TextSizes[len(theme.TextSizes)-1])
				d.Advance(settle)
				d.shoot(t, "small-"+name+"-"+lang)
				d.sizedAt(t, d.win.Text.Peek())
				if name == "put-back" { // 看不见要动哪些，就不该按得下去
					all := d.AccessAll()
					i := slices.IndexFunc(all, func(a ui.AccessInfo) bool {
						return a.Role == ui.RoleCheckBox && strings.HasPrefix(a.Name, "README.en.md")
					})
					if i < 0 || all[i].Bounds.H < min(all[i].UnclippedBounds.H, theme.Row) {
						t.Errorf("看不见单子里的头一个：%q", d.Texts())
					}
				}
			})
		}
	}
}

// TestTourForms 把共用 kit.Fields 的每一张表单都拍一张，平常的窗口和最小的窗口都有，给人看，不比对。
func TestTourForms(t *testing.T) {
	if os.Getenv("MYWHALE_SHOTS") == "" {
		t.Skip("要看图才跑")
	}
	for _, lang := range []string{"zh-Hans", "en"} {
		for _, dark := range []bool{false, true} {
			for _, small := range []bool{false, true} {
				tag := "-" + lang + map[bool]string{false: "-light", true: "-dark"}[dark] + map[bool]string{false: "", true: "-short"}[small]
				t.Run(tag[1:], func(t *testing.T) {
					apptest.In(t, lang)
					kept := prefsSetup{still: true, dark: dark, lang: lang}
					main := setup{still: true, dark: dark, lang: lang}
					if small {
						kept.h, main.w, main.h = theme.LibraryShort, theme.WindowMinWidth, theme.WindowMinHeight
					}
					shot := func(d *desk, name string) {
						d.Advance(5 * time.Second)
						d.shoot(t, "form-"+name+tag)
					}
					k := skillsIn(t, kept)
					k.do(t, locales.SkillsNew())
					shot(&k.desk, "skill")
					if !small { // 最小的窗口里「更多」在底下，要先滚过去
						k.more(t)
						shot(&k.desk, "skill-more")
					}
					p := connectorsIn(t, kept)
					p.do(t, locales.ConnectorsNew())
					shot(&p.desk, "connector")
					if !small {
						p.more(t)
						shot(&p.desk, "connector-more")
					}
					for name, id := range map[string]string{"routine": "routine", "whale": "rename", "learn": "learn", "tidied": "tidies"} {
						main.saved = app.Saved{Whale: fake.Release}
						if id == "learn" || id == "tidies" {
							main.saved.Whale = fake.Main
						}
						d := open(t, main)
						d.command(t, id)
						shot(d, name)
						if id == "learn" { // 写好了再改
							d.tap(t, locales.DraftWrite())
							d.step(80)
							d.Advance(time.Second)
							d.tap(t, locales.CommonEdit())
							shot(d, "draft")
						}
					}
				})
			}
		}
	}
}
