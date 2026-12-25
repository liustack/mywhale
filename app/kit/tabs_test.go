package kit_test

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

func tabbed(t *testing.T, size float32) (*ui.Tester, *ui.Signal[int]) {
	t.Helper()
	var at *ui.Signal[int]
	d := ui.NewTester(func() {
		theme.ApplyAt(ui.Current(), func() float32 { return size })
		at = ui.NewSignal(0)
		kit.Tabs(at, "设置", func() string { return []string{"通用", "文件夹", "花费"}[at.Get()] }, []kit.TabItem{
			{Icon: "gearshape", Name: func() string { return "通用" }}, {Icon: "folder", Name: func() string { return "文件夹" }}, {Icon: "chart.bar", Name: func() string { return "花费" }},
		})
	}, 480, 300)
	t.Cleanup(d.Close)
	d.Advance(time.Second)
	return d, at
}

func tabs(d *ui.Tester) (out []ui.AccessInfo) {
	return slices.DeleteFunc(d.AccessAll(), func(a ui.AccessInfo) bool { return a.Role != ui.RoleTab })
}

// 标签一排的尺寸照系统设置窗口的：整条高 88，一颗最窄 56、高 48，从 31.5 起，几颗挨着，整排居中。
func TestTabsAreAsTallAsTheSystems(t *testing.T) {
	d, _ := tabbed(t, theme.SizeBody)
	all := tabs(d)
	if len(all) != 3 {
		t.Fatalf("有 %d 颗标签", len(all))
	}
	for i, a := range all {
		if a.Bounds.W != 56 || a.Bounds.H != 48 || a.Bounds.Y != 31.5 {
			t.Errorf("「%s」在 %v", a.Name, a.Bounds)
		}
		if i > 0 && a.Bounds.X != all[i-1].Bounds.X+all[i-1].Bounds.W {
			t.Errorf("「%s」和前一颗没挨着：%v", a.Name, a.Bounds)
		}
	}
	if mid := all[1].Bounds.X + all[1].Bounds.W/2; mid != 240 {
		t.Errorf("整排的正中在 %v", mid)
	}
}

// Tab 只停一站，左右键换页，焦点跟着走，读屏念得出哪颗选中了。
func TestTabsByKeyboard(t *testing.T) {
	d, at := tabbed(t, theme.SizeBody)
	d.Key(0, ui.KeyTab)
	for _, want := range []int{1, 2, 0} { // 到头绕回来
		d.Key(0, ui.KeyRight)
		d.Advance(time.Second)
		if at.Peek() != want {
			t.Fatalf("按了右键，停在第 %d 颗，应当是 %d", at.Peek(), want)
		}
		for i, a := range tabs(d) {
			if a.Focused != (i == want) || (a.Selected || a.Checked) != (i == want) {
				t.Errorf("第 %d 颗：%+v", i, a)
			}
		}
	}
	d.Key(0, ui.KeyLeft)
	d.Advance(time.Second)
	if at.Peek() != 2 || !d.HasText("花费") {
		t.Errorf("按了左键，停在第 %d 颗", at.Peek())
	}
}

// 字放到最大，标签里的字也不挤出去。
func TestTabsGrowWithTheText(t *testing.T) {
	d, _ := tabbed(t, 20)
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleText && a.Bounds != a.UnclippedBounds {
			t.Errorf("「%s」只露出 %v，全长 %v", a.Name, a.Bounds, a.UnclippedBounds)
		}
	}
	bar := tabs(d)[0].Bounds
	if bar.H <= 48 || bar.H > 60 {
		t.Errorf("标签在 %v", bar)
	}
}
