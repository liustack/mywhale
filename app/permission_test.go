package app_test

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/folders"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

const (
	mayChange = "能改你的哪些文件夹，"
	invoices  = "2026 年第四季度 流水与发票 Q4 statements" // 假数据里加给「每月对账」的
)

// tall 是高一点的窗口，右栏最底下的也露得出来。
var tall = setup{saved: app.Saved{Whale: fake.Accounts}, still: true, w: theme.WindowWidth, h: 1000}

// permit 在右栏的「高级」里点开「能改你的哪些文件夹」，挑一档。
func (d *desk) permit(t *testing.T, name string) {
	t.Helper()
	if _, ok := d.starts(mayChange); !ok {
		d.tap(t, "高级")
	}
	d.drops(t, mayChange, name)
}

// 平常收在「高级」里。挑完那一格马上写着新的一档，不问，不弹。只改眼前这头，再来时摊开着。
func TestPickingWhichFoldersAWhaleMayChange(t *testing.T) {
	d := open(t, tall)
	d.shows(t, mayChange, false)
	d.tap(t, "高级")
	d.tap(t, mayChange+"指定的文件夹")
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
	}{{"全部", whales.Anywhere}, {"都不能改", whales.ReadOnly}, {"指定的文件夹", whales.OwnFolders}} {
		d.permit(t, c.name)
		if got := d.whale(fake.Accounts).Permission; got != c.want {
			t.Errorf("挑了「%s」，存的是 %s", c.name, got)
		}
		d.shows(t, mayChange+c.name, true)
		// 只有指定的那一档才列出是哪几个
		listed := c.want == whales.OwnFolders
		d.shows(t, "移除 "+invoices, listed)
		d.shows(t, "添加文件夹…", listed)
	}
	d.permit(t, "全部")
	if i := slices.IndexFunc(d.pod(), func(k whales.Whale) bool { return k.ID != fake.Accounts && k.Permission != whales.OwnFolders }); i >= 0 {
		t.Errorf("「%s」跟着变了", d.pod()[i].Name)
	}
	d.win.Go(fake.Main)
	d.Advance(settle)
	d.shows(t, mayChange, false)
	d.win.Go(fake.Accounts)
	d.Advance(settle)
	d.shows(t, mayChange+"全部", true)
	d.tidy(t)
}

// 列的是加给这头鲸鱼的那几个，和设置里、加号菜单里的是同一份。拿掉只从它这里拿走，能撤销，别的鲸鱼照旧挂着。
func TestTheFoldersOfOneWhale(t *testing.T) {
	d := open(t, tall)
	cab := d.world.Services().Folders
	mine := func() (out []string) {
		for _, f := range cab.Folders() {
			if slices.Contains(f.Whales, fake.Accounts) {
				out = append(out, filepath.Base(f.Path))
			}
		}
		return out
	}
	d.tap(t, "高级")
	d.shows(t, "移除 航海图", false) // 加给别的鲸鱼的
	d.tap(t, "添加文件夹…")
	for i := 0; i < 50 && len(mine()) < 2; i++ { // 选文件夹的窗口在旁边的协程里开
		time.Sleep(time.Millisecond)
		d.Advance(settle)
	}
	d.shows(t, "移除 发票", true)
	if got := mine(); !slices.Equal(got, []string{invoices, "发票"}) {
		t.Errorf("加完挂着 %q", got)
	}
	d.Advance(20 * time.Second) // 刚才那条提示走了，不然有两颗「撤销」
	if err := cab.Add(fake.Tokyo, "/Users/me/文稿/发票"); err != nil {
		t.Fatal(err)
	}
	d.tap(t, "移除 发票")
	d.shows(t, "移除 发票", false)
	if got := mine(); !slices.Equal(got, []string{invoices}) {
		t.Errorf("拿掉以后还挂着 %q", got)
	}
	if !slices.ContainsFunc(cab.Folders(), func(f folders.Folder) bool {
		return slices.Equal(f.Whales, []int64{fake.Tokyo}) && filepath.Base(f.Path) == "发票"
	}) {
		t.Errorf("别的鲸鱼那里也没了：%+v", cab.Folders())
	}
	d.tap(t, "撤销")
	d.shows(t, "移除 发票", true)
}

type stuckPod struct{ whales.Pod }

func (stuckPod) SetPermission(int64, whales.Permission) error { return errors.New("存不进去") }

// 没改成就说，那一行还是原来的一档。
func TestAPermissionThatDidNotTake(t *testing.T) {
	d := open(t, tall)
	d.win.Roster.Pod = stuckPod{d.win.Roster.Pod}
	d.permit(t, "全部")
	if _, ok := d.starts(mayChange + "指定的文件夹"); !ok {
		t.Error("没改成，那一行却不是原来的了")
	}
	if !slices.ContainsFunc(d.Texts(), func(s string) bool { return strings.Contains(s, "存不进去") }) {
		t.Errorf("没说为什么没改成：%q", d.Texts())
	}
}

// 给人看的：右栏的「高级」里那一格、底下列着的文件夹，和点开的菜单。菜单由窗口自己画，真的是系统的菜单。
func TestPermissionLooks(t *testing.T) {
	for tag, o := range map[string]setup{"zh-light": {}, "zh-dark": {dark: true}, "en-light": {lang: "en"}, "en-dark": {lang: "en", dark: true}} {
		t.Run(tag, func(t *testing.T) {
			if o.lang != "" {
				apptest.In(t, o.lang)
			}
			o.saved, o.still, o.w, o.h = tall.saved, true, tall.w, tall.h
			d := open(t, o)
			d.tap(t, locales.HandAdvanced())
			if !d.HasText(locales.PermissionSome()) {
				t.Errorf("没写全是哪一档：%q", d.Texts())
			}
			d.shoot(t, "folders-"+tag)
			d.SetSystemMenus(false)
			d.tap(t, locales.PermissionTitle())
			d.shoot(t, "folders-menu-"+tag)
			d.press(0, ui.KeyEscape)
			d.SetSystemMenus(true)
			d.drops(t, locales.PermissionTitle(), locales.PermissionNone())
			d.shoot(t, "folders-none-"+tag)
		})
	}
}
