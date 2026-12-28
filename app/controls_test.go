package app_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"image"
	"image/draw"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// control 是一览里的一行。draw 照给的开没开画一个。inert 是点不动的，只看平常和窗口退后。
// off 是有停用样子的，picked 是有开和关、选中和没选中的。
type control struct {
	name               string // kit 里叫什么
	draw               func(on *ui.Signal[bool]) ui.Element
	inert, off, picked bool
	high               float32 // 比一行高的要多少，不写就是一行
}

// tall 是这个控件在一览里占多高。
func (c control) tall() float32 { return max(c.high, cellH) }

func boxed(fn func()) ui.Element { return ui.Row().Style(s.Width(s.Fill)).Children(fn) }

func controls() []control {
	do := func() {}
	words := func(w string) func() {
		return func() { ui.Text(w).Style(theme.Body, theme.OneLine, s.Grow(1)) }
	}
	still := func(draw func()) func(*ui.Signal[bool]) ui.Element {
		return func(*ui.Signal[bool]) ui.Element { return boxed(draw) }
	}
	button := func(draw func() ui.Element) func(*ui.Signal[bool]) ui.Element {
		return func(*ui.Signal[bool]) ui.Element { return draw() }
	}
	return []control{
		{name: "Button", off: true, draw: button(func() ui.Element { return kit.Button("拒绝", kit.Plain, do) })},
		{name: "Button", off: true, draw: button(func() ui.Element { return kit.Button("批准", kit.Prominent, do) })},
		{name: "Button", draw: button(func() ui.Element { return kit.Button("撤销", kit.Quiet, do) })},
		{name: "Delete", off: true, draw: button(func() ui.Element { return kit.Delete("删掉", "控件", do) })},
		{name: "SmallButton", off: true, draw: button(func() ui.Element { return kit.SmallButton("没错", do) })},
		{name: "Large.Button", off: true, draw: button(func() ui.Element { return kit.Large{}.Button("取消", kit.Plain, do) })},
		{name: "Large.Button", off: true, draw: button(func() ui.Element { return kit.Large{}.Button("存储", kit.Prominent, do) })},
		{name: "Large.Delete", off: true, draw: button(func() ui.Element { return kit.Large{}.Delete("删掉", "控件", do) })},
		{name: "Turning", draw: button(func() ui.Element { return kit.Turning(func() string { return "看原话" }, do) })},
		{name: "ToolButton", draw: button(func() ui.Element { return kit.ToolButton(kit.SymInfo, "右栏", do) })},
		{name: "QuietIcon", draw: button(func() ui.Element { return kit.QuietIcon(kit.SymAdd, "添加", do) })},
		{name: "TakeOut", draw: button(func() ui.Element { return kit.TakeOut("笔记", do) })},
		{name: "RoundButton", off: true, draw: button(func() ui.Element {
			return kit.RoundButton("发送", kit.Prominent, func() { kit.Icon(kit.SymUp, theme.IconPush, theme.OnAccent) }).OnClick(do)
		})},
		{name: "RoundButton", draw: button(func() ui.Element {
			return kit.RoundButton("添加", kit.Quiet, func() { kit.Icon(kit.SymAdd, theme.IconPush, theme.Label) }).OnClick(do)
		})},
		{name: "StopButton", draw: button(func() ui.Element { return kit.StopButton("停下", do) })},
		{name: "ToolNews", draw: button(func() ui.Element { return kit.ToolNews(kit.SymVisit, "小鲸回你了", "去对话里看", false, do) })},
		{name: "PointButton", draw: button(func() ui.Element { return kit.PointButton(do) })},
		{name: "MenuButton", draw: button(func() ui.Element { return kit.MenuButton("放宽上限", kit.Prominent, func(*ui.Menu) {}) })},
		{name: "PopUp", draw: button(func() ui.Element {
			return kit.PopUp("多久", func() string { return "每天" }, func(*ui.Menu) {})
		})},
		{name: "Toggle", picked: true, draw: func(on *ui.Signal[bool]) ui.Element { return kit.Toggle(on, "开关", do) }},
		{name: "Check", picked: true, draw: func(on *ui.Signal[bool]) ui.Element { return kit.Check(on, "密钥", do) }},
		{name: "Segments", draw: button(func() ui.Element { return kit.Segments(ui.NewSignal(0), "哪一种", "网址", "程序") })},
		{name: "Field", draw: button(func() ui.Element { return kit.Field(ui.NewSignal(""), "名字").Label("名字").Style(s.Width(s.Fill)) })},
		{name: "SearchField", draw: button(func() ui.Element { return kit.SearchField(ui.NewSignal(""), "搜索").Style() })},
		{name: "Stepper", off: true, draw: button(func() ui.Element {
			return kit.Stepper("上一处", "下一处", func() bool { return true }, func(int) {})
		})},
		{name: "Area", draw: button(func() ui.Element {
			return kit.Area(ui.NewSignal(""), "可以先空着", theme.HeightRegular).Label("目标")
		})},
		{name: "Told", high: 2 * cellH, draw: button(func() ui.Element {
			return kit.Told(ui.NewSignal(""), "比如：先写结论", do).Label("教一件事")
		})},
		{name: "Title", draw: button(func() ui.Element { return kit.Title(ui.NewSignal("周报"), "名字").Style() })},
		{name: "Words", draw: button(func() ui.Element {
			return kit.Words(ui.NewSignal("写周报时用"), "什么时候用", s.Of(theme.Body, theme.Passage), true).Style()
		})},
		{name: "Trail", draw: button(func() ui.Element { return kit.Trail(func() string { return "从和小鲸的对话里存下" }, do) })},
		{name: "Tabs", high: 2 * cellH, draw: button(func() ui.Element {
			name := func(w string) func() string { return func() string { return w } }
			return kit.Tabs(ui.NewSignal(0), "设置", name("通用"), []kit.TabItem{{Icon: "gearshape", Name: name("通用")}, {Icon: "folder", Name: name("文件夹")}})
		})},
		{name: "Setting", draw: button(func() ui.Element {
			return boxed(func() {
				kit.Setting("多久", func() string { return "" }, func() { kit.PopUp("多久", func() string { return "每天" }, func(*ui.Menu) {}) })
			})
		})},
		{name: "Pair", inert: true, draw: button(func() ui.Element {
			return kit.Pair(func() string { return "下一次" }, func() string { return "今天 17:00" }, theme.Body, theme.FormLabel, nil)
		})},
		{name: "Unfold", draw: button(func() ui.Element {
			return boxed(func() { kit.Unfold(ui.NewSignal(false), "逐个设置", do) })
		})},
		{name: "Tuck", draw: button(func() ui.Element {
			return boxed(func() { kit.Tuck(ui.NewSignal(false), "怎么算做成", do) })
		})},
		{name: "Opener", picked: true, draw: func(on *ui.Signal[bool]) ui.Element {
			return kit.Opener("就地展开", on.Get, do, words("点开就在底下"))
		}},
		{name: "TimeOfDay", draw: button(func() ui.Element { return kit.TimeOfDay(ui.NewSignal(noon)) })},
		{name: "DayOf", draw: button(func() ui.Element { return kit.DayOf(ui.NewSignal(noon)) })},
		{name: "EntryButton", draw: button(func() ui.Element {
			return kit.EntryButton(theme.Row, "一行", do, func() { kit.Icon(kit.Task, theme.IconRow, theme.Secondary) }, words("卡片里的一行"))
		})},
		{name: "EntryCheck", picked: true, draw: func(on *ui.Signal[bool]) ui.Element {
			return kit.EntryCheck(theme.Row, "勾一行", on, do, words("能勾的一行"))
		}},
		{name: "EntryRadio", draw: button(func() ui.Element { return kit.EntryRadio(theme.Row, "挑一行", do, words("挑一个")) })},
		{name: "Line", draw: button(func() ui.Element { return kit.Line("一行", theme.Row, do, words("右栏里的一行")) })},
		{name: "AddLine", draw: button(func() ui.Element { return kit.AddLine("添加一样…", do) })},
		{name: "Still", inert: true, draw: button(func() ui.Element { return kit.Still(theme.Row, words("点不动的一行")) })},
		{name: "Entry", inert: true, draw: button(func() ui.Element { return kit.Entry(theme.Row, do, words("卡片里的字")) })},
		{name: "Head", inert: true, draw: button(func() ui.Element { return kit.Head("terminal", "标题", nil) })},
		{name: "Ask", inert: true, draw: button(func() ui.Element { return kit.Ask("terminal", "控件", "在等你", nil) })},
		{name: "Warn", inert: true, draw: button(func() ui.Element { return kit.Warn("控件") })},
		{name: "Seal", inert: true, picked: true, draw: func(on *ui.Signal[bool]) ui.Element { return boxed(func() { kit.Seal("控件", on.Get) }) }},
		{name: "Dot", inert: true, picked: true, draw: func(on *ui.Signal[bool]) ui.Element {
			return parked(on, func() { kit.Dot("控件", func() kit.Tone { return kit.Asks }, on.Get) })
		}},
		{name: "Dot", inert: true, picked: true, draw: func(on *ui.Signal[bool]) ui.Element {
			return parked(on, func() { kit.Dot("控件", func() kit.Tone { return kit.News }, on.Get) })
		}},
		{name: "Tally", inert: true, picked: true, draw: func(on *ui.Signal[bool]) ui.Element {
			return parked(on, func() { kit.Tally("6", on.Get) })
		}},
		{name: "SideIcon", inert: true, picked: true, draw: func(on *ui.Signal[bool]) ui.Element {
			return parked(on, func() { kit.SideIcon(kit.Inbox, on.Get) })
		}},
		{name: "Plainly", inert: true, draw: button(func() ui.Element { return kit.Plainly("没做成：对账单加了密码") })},
		{name: "Refused", inert: true, draw: button(func() ui.Element { return kit.Refused(ui.NewSignal("要填一个大于 0 的数")) })},
		{name: "Busy", inert: true, draw: button(func() ui.Element { return kit.Busy(theme.Spinner) })},
		{name: "Marked", inert: true, draw: still(func() { kit.Marked(func() kit.Mark { return kit.Mark{Text: "正在试", Busy: true} }) })},
		{name: "Tick", inert: true, draw: button(func() ui.Element { return kit.Tick(theme.IconRow, theme.Secondary, false) })},
		{name: "Meter", inert: true, draw: button(func() ui.Element { return kit.Meter(func() float64 { return 0.6 }) })},
		{name: "Ring", inert: true, draw: button(func() ui.Element { return kit.Ring(func() float64 { return 0.6 }) })},
		{name: "Chevron", inert: true, picked: true, draw: func(on *ui.Signal[bool]) ui.Element { return kit.Chevron(on.Get) }},
		{name: "Arrow", inert: true, draw: button(kit.Arrow)},
		{name: "Card", inert: true, draw: button(func() ui.Element { return kit.Card(func() { kit.Still(theme.Row, words("卡片")) }) })},
		{name: "Raise", inert: true, draw: button(func() ui.Element {
			return kit.Raise(ui.Column(), theme.Float).Children(func() { kit.Still(theme.Row, words("浮起来的面")) })
		})},
		{name: "None", inert: true, draw: button(func() ui.Element { return kit.None("没找到") })},
		{name: "Inset", inert: true, high: 2 * cellH, draw: button(func() ui.Element {
			return kit.Card(func() {
				kit.Inset(func() {
					kit.Entry(theme.Row, func() { ui.Text("$").Style(theme.Code, s.TextColor(theme.Secondary)) }, func() { ui.Text("make check").Style(theme.Code) }).Style(kit.Inside)
				})
			})
		})},
		{name: "Offer", draw: button(func() ui.Element { return kit.Offer("能先说的一句", do) })},
		{name: "Tile", high: 2 * cellH, draw: button(func() ui.Element {
			return kit.Tile(func() {
				ui.Row().Style(s.Padding(theme.SM, 0, 0, 0), s.Justify(s.Center)).Children(func() { kit.PlayMark(theme.LookRow) })
				kit.Entry(theme.Row, func() { kit.Icon("film", theme.IconRow, theme.Secondary) }, words("一段视频"))
			}).Label("一段视频").Style(s.Width(s.Fill))
		})},
		{name: "Panel", inert: true, draw: button(func() ui.Element { return kit.Panel(func() { kit.Still(theme.Row, words("一组")) }) })},
		{name: "Glass", inert: true, draw: button(func() ui.Element {
			return kit.Glass(ui.Row(), theme.RadiusRound).Style(s.Height(theme.HeightLarge), s.Padding(0, theme.MD), s.Align(s.Center)).Children(func() { ui.Text("浮着的").Style(theme.Body) })
		})},
	}
}

// parked 是左栏里的一行，选中了是强调色的底。
func parked(on *ui.Signal[bool], fn func()) ui.Element {
	return ui.Row().Style(s.Height(theme.HeightLarge), s.Padding(0, theme.SM), s.Radius(theme.RadiusRow), s.Align(s.Center), s.Background(kit.Picked(on.Get, on.Get))).Children(fn)
}

// offSheet 是 kit 里给出元素却不进一览的，各有各的理由。
var offSheet = map[string]string{
	"Icon": "是图标不是控件，全部图标由 TestEveryIconExists 看着", "Swap": "是图标换来换去的动画，静止的样子就是图标",
	"Blank": "占满一整页，在主窗口的样图里", "Hinted": "只给按钮加提示，不画东西", "RingInside": "只改焦点圈画在哪，EntryButton 那一行看得到",
	"Edge": "是滚动时的淡出，要有内容才看得出，在主窗口的样图里", "EdgeOn": "同 Edge", "Caption": "是设置里的一段说明，在设置的样图里",
	"Switch": "就是 Toggle，多了存不成时拨回来", "Renamed": "只给会变的字加淡过去，静止的样子就是那行字",
	"FindBar": "是搜索框、Stepper 和按钮排成一条，在查找的样图里", "PageHead": "占满一整条工具栏，在每一个推进来的页的样图里",
	"PageFoot": "只管占住一页的底，画什么由里面定", "FlipTool": "就是 ToolButton，按一下换一个图标和名字", "FillTool": "是给定了两个图标的 FlipTool",
}

// states 是一览的几列。按下和悬停真的去按、去悬停，不是照着画。
// 有两样驱动不了：系统菜单弹出来的样子归系统画，拖着文件悬在上面的样子不是控件的。
var states = []string{"平常", "悬停", "按下", "键盘在上面", "停用", "选中", "窗口退后"}

const cellW, cellH float32 = 168, 56

// cell 单独画一个控件的一种样子，没有这种样子就是 nil。
func cell(c control, state string, dark bool) image.Image {
	if c.inert && (state == "悬停" || state == "按下" || state == "键盘在上面") || state == "停用" && !c.off || state == "选中" && !c.picked {
		return nil
	}
	tt := ui.NewTesterWith(func() {
		theme.Apply(ui.Current())
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas), s.Padding(theme.SM), s.Align(s.Center)).Children(func() {
			el := c.draw(ui.NewSignal(state == "选中"))
			if state == "停用" {
				el.Disabled(true)
			}
		})
	}, cellW, c.tall(), ui.TesterOptions{Dark: dark, ReduceMotion: true, Now: noon})
	defer tt.Close()
	tt.SetLocale("zh-CN")
	tt.SetScale(2)
	tt.Advance(time.Second)
	at := ui.Point{X: 2 * theme.LG, Y: c.tall() / 2}
	for _, a := range tt.AccessAll() { // 占满一行的也好，小按钮也好，落在它正中
		if a.Role != ui.RoleText && a.Role != ui.RoleGroup && a.Role != ui.RoleHeading && a.Role != ui.RoleTabList {
			at = center(a.Bounds)
			break
		}
	}
	switch state {
	case "悬停":
		tt.MoveTo(at)
	case "按下":
		tt.MoveTo(at)
		tt.Press(at, 0)
	case "键盘在上面":
		tt.Key(0, ui.KeyTab)
	case "窗口退后":
		tt.SetWindowActive(false)
	}
	tt.Advance(200 * time.Millisecond) // 够颜色变完，不到提示冒出来
	return tt.Image()
}

// 控件一览：kit 里每个控件的每种样子排成一张，改了哪个控件一眼看得出。
func TestLookOfControls(t *testing.T) {
	onTheDevMac(t)
	all := controls()
	for tag, dark := range map[string]bool{"light": false, "dark": true} {
		t.Run(tag, func(t *testing.T) {
			var tall float32
			for _, c := range all {
				tall += c.tall()
			}
			sheet := image.NewRGBA(image.Rect(0, 0, int(2*cellW)*len(states), int(2*tall)))
			var y float32
			for _, c := range all {
				for x, state := range states {
					if img := cell(c, state, dark); img != nil {
						at := image.Pt(int(2*cellW)*x, int(2*y))
						draw.Draw(sheet, img.Bounds().Add(at), img, image.Point{}, draw.Src)
					}
				}
				y += c.tall()
			}
			names := cellW
			wide, high := names+cellW*float32(len(states)), cellH+tall
			tt := ui.NewTesterWith(func() {
				theme.Apply(ui.Current())
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(theme.Canvas)).Children(func() {
					title := func(w string, width, high float32) {
						ui.Row().Style(s.Width(width), s.Height(high), s.Padding(0, theme.SM), s.Align(s.Center), s.Shrink(0)).Children(func() { ui.Text(w).Style(theme.Note, theme.OneLine) })
					}
					ui.Row().Children(func() {
						title("", names, cellH)
						for _, w := range states {
							title(w, cellW, cellH)
						}
					})
					ui.Row().Children(func() {
						ui.Column().Children(func() {
							for _, c := range all {
								title(c.name, names, c.tall())
							}
						})
						ui.Image(ui.NewBitmap(sheet)).Style(s.Width(cellW*float32(len(states))), s.Height(tall), s.Shrink(0))
					})
				})
			}, wide, high, ui.TesterOptions{Dark: dark, Now: noon})
			defer tt.Close()
			tt.SetScale(2)
			tt.Advance(time.Second)
			apptest.Match(t, tt, "testdata/controls-"+tag+".png", golden.Tolerance{Channel: 6})
		})
	}
}

// kit 里新加了控件却没放进一览，就是没人看过它的每种样子。
func TestEveryControlIsOnTheSheet(t *testing.T) {
	shown := map[string]bool{}
	for _, c := range controls() {
		shown[c.name] = true
	}
	files, err := filepath.Glob("kit/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	var made []string
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !fn.Name.IsExported() || fn.Type.Results == nil {
				continue
			}
			out := fn.Type.Results.List[0].Type
			if star, ok := out.(*ast.StarExpr); ok {
				out = star.X
			}
			if sel, ok := out.(*ast.SelectorExpr); ok && strings.HasSuffix(sel.Sel.Name, "Element") {
				made = append(made, fn.Name.Name)
			}
		}
	}
	for _, name := range made {
		if !shown[name] && offSheet[name] == "" {
			t.Errorf("kit.%s 不在控件一览里", name)
		}
	}
	for name := range offSheet {
		if !slices.Contains(made, name) {
			t.Errorf("kit 里没有 %s 了，把它从 offSheet 里去掉", name)
		}
	}
}
