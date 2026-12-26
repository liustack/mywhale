package app_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
)

// permit 在右栏点开「改文件」，挑一档。
func (d *desk) permit(t *testing.T, name string) {
	t.Helper()
	d.tap(t, "改文件，")
	if err := d.ChooseMenuItem(name); err != nil {
		t.Fatal(err)
	}
	d.Advance(settle)
}

// 挑完那一行马上写着新的一档，不问，不弹。只改眼前这头。
func TestPickingWhereAWhaleMayWrite(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Accounts}, still: true})
	before := len(d.Texts())
	d.tap(t, "改文件，自己的文件夹")
	menu := d.SystemMenu()
	if menu == nil || len(menu.Items) != 3 {
		t.Fatalf("菜单是 %q", d.Menu())
	}
	for i, it := range menu.Items {
		if it.Subtitle == "" || it.Checked != (i == 1) {
			t.Errorf("第 %d 项是 %q，说明 %q，勾着 %v", i+1, it.Label, it.Subtitle, it.Checked)
		}
	}
	d.CloseMenu()
	for _, c := range []struct {
		name string
		want whales.Permission
	}{{"哪里都能改", whales.Anywhere}, {"只看不改", whales.ReadOnly}, {"自己的文件夹", whales.OwnFolders}} {
		d.permit(t, c.name)
		if got := d.whale(fake.Accounts).Permission; got != c.want {
			t.Errorf("挑了「%s」，存的是 %s", c.name, got)
		}
		if _, ok := d.starts("改文件，" + c.name); !ok || !d.HasText(c.name) {
			t.Errorf("挑了「%s」，那一行没写着它", c.name)
		}
		if n := len(d.Texts()); n != before {
			t.Errorf("挑了「%s」，画面上从 %d 句变成 %d 句", c.name, before, n)
		}
	}
	d.permit(t, "哪里都能改")
	if i := slices.IndexFunc(d.pod(), func(k whales.Whale) bool { return k.ID != fake.Accounts && k.Permission != whales.OwnFolders }); i >= 0 {
		t.Errorf("「%s」跟着变了", d.pod()[i].Name)
	}
	d.tidy(t)
}

type stuckPod struct{ whales.Pod }

func (stuckPod) SetPermission(int64, whales.Permission) error { return errors.New("存不进去") }

// 没改成就说，那一行还是原来的一档。
func TestAPermissionThatDidNotTake(t *testing.T) {
	d := open(t, setup{saved: app.Saved{Whale: fake.Accounts}, still: true})
	d.win.Roster.Pod = stuckPod{d.win.Roster.Pod}
	d.permit(t, "哪里都能改")
	if _, ok := d.starts("改文件，自己的文件夹"); !ok {
		t.Error("没改成，那一行却不是原来的了")
	}
	if !slices.ContainsFunc(d.Texts(), func(s string) bool { return strings.Contains(s, "存不进去") }) {
		t.Errorf("没说为什么没改成：%q", d.Texts())
	}
}

// 给人看的：右栏最下面那一行，和点开的菜单。菜单由窗口自己画，真的是系统的菜单。
func TestPermissionLooks(t *testing.T) {
	for tag, o := range map[string]setup{"light": {}, "dark": {dark: true}, "en": {lang: "en"}} {
		t.Run(tag, func(t *testing.T) {
			name := "改文件，"
			if o.lang != "" {
				apptest.In(t, o.lang)
				name = "Changing files, Own folders"
			}
			o.saved, o.still = app.Saved{Whale: fake.Accounts}, true
			d := open(t, o)
			if !d.HasText(locales.PermissionOwn()) {
				t.Errorf("没写全是哪一档：%q", d.Texts())
			}
			d.shoot(t, "permission-"+tag)
			d.SetSystemMenus(false)
			d.tap(t, name)
			d.shoot(t, "permission-menu-"+tag)
			d.press(0, ui.KeyEscape)
		})
	}
}
