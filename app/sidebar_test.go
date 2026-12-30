package app_test

import (
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/theme"
)

// 左栏选中的那行一直是灰底，点了也不变蓝，访达的边栏就是这样。键盘走进这一列时那行里画一圈，整列不另画框。
func TestWhaleListSaysWhereTheKeysAre(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Release}})
	floor := func(prefix string) color.RGBA { // 一行左边那点留白，没有字也没有头像
		a, ok := d.starts(prefix)
		if !ok {
			t.Fatalf("左栏没有「%s」", prefix)
		}
		return d.Image().RGBAAt(int(a.Bounds.X+3)*2, int(a.Bounds.Y+a.Bounds.H/2)*2)
	}
	gray := func(c color.RGBA) bool { return c.R == c.G && c.G == c.B }
	bare := floor("每月对账")
	if got := floor("1.4 发版"); !gray(got) || got == bare {
		t.Errorf("键盘在输入框里，选中的那行应当是灰底，是 %v，没选中的是 %v", got, bare)
	}
	edge := func() color.RGBA { // 整列的左边沿，框要是有就画在这里
		a, _ := d.starts("Podcast")
		return d.Image().RGBAAt(int(a.Bounds.X-1)*2, int(a.Bounds.Y+a.Bounds.H+60)*2)
	}
	plain := edge()
	for range 30 {
		if strings.HasPrefix(d.holds(), "1.4 发版") {
			break
		}
		d.press(0, ui.KeyTab)
	}
	d.Advance(time.Second)
	// ring 是选中那行贴着上沿的一点，焦点环画在这里。
	ring := func() color.RGBA {
		a, _ := d.starts("1.4 发版")
		return d.Image().RGBAAt(int(a.Bounds.X+a.Bounds.W/2)*2, int(a.Bounds.Y+1)*2)
	}
	if got := floor("1.4 发版"); !gray(got) {
		t.Errorf("键盘在这一列（%q），选中的那行应当还是灰底，是 %v", d.holds(), got)
	}
	if got := ring(); gray(got) {
		t.Errorf("键盘在这一列（%q），选中的那行里没有焦点环 %v", d.holds(), got)
	}
	if got := edge(); got != plain {
		t.Errorf("整列画了框：%v，本来是 %v", got, plain)
	}
	// 键盘上下换鲸鱼照旧。
	d.press(0, ui.KeyDown)
	if got := d.win.Now().Whale; got != fake.Tokyo {
		t.Errorf("按下箭头应当到东京之行，到了 %v", got)
	}
	d.press(0, ui.KeyUp)
	// 用鼠标点一行，换过去，还是灰底，也不画圈。
	a, _ := d.starts("东京之行")
	d.ClickAt(center(a.Bounds))
	d.Advance(time.Second)
	if got := floor("东京之行"); !gray(got) || got == bare {
		t.Errorf("点过的那行应当是灰底，是 %v", got)
	}
	b, _ := d.starts("东京之行")
	if got := d.Image().RGBAAt(int(b.Bounds.X+b.Bounds.W/2)*2, int(b.Bounds.Y+1)*2); !gray(got) {
		t.Errorf("点过的那行画了焦点环 %v", got)
	}
}

// 连接器窗口的左列和左栏一个做法：选中的那行一直是灰底，点了也不变蓝，字照旧。
// 键盘从 Tab 走进这一列时那行里画一圈，用鼠标点的不画。
func TestShelvesSayWhereTheKeysAre(t *testing.T) {
	for _, c := range []struct {
		name   string
		open   func() *drawer
		chosen string // 换到的那一行
	}{
		{"连接器", func() *drawer { return connectorsIn(t, prefsSetup{still: true}) }, "操作电脑"},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := c.open()
			at := func() ui.AccessInfo {
				for _, a := range d.AccessAll() {
					if a.Role == ui.RoleListItem && a.Selected {
						return a
					}
				}
				t.Fatalf("左列没有选中的：%q", d.Texts())
				return ui.AccessInfo{}
			}
			px := func(x, y float32) color.RGBA { return d.Image().RGBAAt(int(x)*2, int(y)*2) }
			floor := func(a ui.AccessInfo) color.RGBA { return px(a.Bounds.X+3, a.Bounds.Y+a.Bounds.H/2) }
			ring := func(a ui.AccessInfo) color.RGBA { return px(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+1) }
			gray := func(c color.RGBA) bool { return c.R == c.G && c.G == c.B }
			first := at()
			bare := floor(d.row(t, c.chosen))
			if got := floor(first); !gray(got) || got == bare {
				t.Errorf("一打开键盘就在这一列，选中的「%s」应当是灰底，是 %v，没选中的是 %v", first.Name, got, bare)
			}
			if got := ring(first); !gray(got) {
				t.Errorf("还没按过键，选中的那行画了焦点环 %v", got)
			}
			d.pick(t, c.chosen)
			if a := at(); !strings.HasPrefix(a.Name, c.chosen) || !gray(floor(a)) || floor(a) == bare || !gray(ring(a)) {
				t.Errorf("点了「%s」，选中的是「%s」，底是 %v，上沿是 %v，应当是灰底不画圈", c.chosen, a.Name, floor(a), ring(a))
			}
			for range 30 {
				d.press(0, ui.KeyTab)
				if d.holds() == at().Name || slices.ContainsFunc(d.AccessAll(), func(a ui.AccessInfo) bool { return a.Focused && a.Role == ui.RoleList }) {
					break
				}
			}
			a := at()
			if got := floor(a); !gray(got) {
				t.Errorf("键盘在这一列（%q），选中的那行应当还是灰底，是 %v", d.holds(), got)
			}
			if got := ring(a); gray(got) {
				t.Errorf("键盘在这一列（%q），选中的那行里没有焦点环 %v", d.holds(), got)
			}
		})
	}
}

// 小鲸守的是你，不是目标之一：左栏从上到下是搜索框、小鲸、需要你的、新目标，再往下才是小标题「最近」和目标。
// 点小鲸就是去它那里，它那一行和目标的一样能右键编辑。
func TestLittleWhaleSitsOnTopOfTheSidebar(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Release}})
	list, ok := d.AccessByRole(ui.RoleList, "鲸鱼")
	if !ok {
		t.Fatal("没有目标那一列")
	}
	var ys []float32
	for _, name := range []string{"搜索", "小鲸", "需要你的", "新目标"} {
		a, ok := d.starts(name)
		if !ok || a.Bounds.X > theme.SidebarWidth {
			t.Fatalf("左栏没有「%s」", name)
		}
		ys = append(ys, a.Bounds.Y)
	}
	recent := slices.IndexFunc(d.AccessAll(), func(a ui.AccessInfo) bool { return a.Role == ui.RoleHeading && a.Name == "最近" })
	if recent < 0 {
		t.Fatal("没有小标题「最近」")
	}
	ys = append(ys, d.AccessAll()[recent].Bounds.Y, list.Bounds.Y)
	if !slices.IsSorted(ys) {
		t.Errorf("从上到下应当是搜索框、小鲸、需要你的、新目标、最近、目标，在 %v", ys)
	}
	if home, _ := d.starts("小鲸"); home.Bounds.Y+home.Bounds.H > list.Bounds.Y {
		t.Errorf("小鲸 %v 在目标那一列 %v 里", home.Bounds, list.Bounds)
	}
	d.tap(t, "小鲸")
	if got := d.win.Now().Whale; got != fake.Main {
		t.Errorf("点了小鲸，到了 %v", got)
	}
}
