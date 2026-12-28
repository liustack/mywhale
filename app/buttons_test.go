package app_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/kit/kittest"
	"github.com/liustack/mywhale/app/updates"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
	"github.com/liustack/mywhale/update"
)

// seen 找叫这个名字、看得见的那颗按钮。
func (d *desk) seen(t *testing.T, name string) ui.Rect {
	t.Helper()
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == name && a.Bounds.H > 0 {
			return a.Bounds
		}
	}
	t.Fatalf("没有「%s」这颗按钮，写着的是 %q", name, d.Texts())
	return ui.Rect{}
}

// 同一排的按钮同一档：对话、设置和右栏里的都是常规，小窗口底下那一排是大号，一条记忆底下顺手的几颗是小号。
func TestButtonsInOneRowAreOneSize(t *testing.T) {
	talk := func(whale int64, do func(t *testing.T, d *desk)) func(t *testing.T) *desk {
		return func(t *testing.T) *desk {
			d := open(t, setup{w: theme.WindowWidth, h: 1000, still: true, saved: app.Saved{Whale: whale}})
			if do != nil {
				do(t, d)
			}
			return d
		}
	}
	in := func(open func(t testing.TB, o prefsSetup) *drawer, change func(*fake.World), pick string, steps ...string) func(t *testing.T) *desk {
		return func(t *testing.T) *desk {
			w := fake.New(func() time.Time { return noon }, 0)
			if change != nil {
				change(w)
			}
			d := open(t, prefsSetup{still: true, world: w, h: 1000})
			if pick != "" {
				d.pick(t, pick)
			}
			d.do(t, steps...)
			return &d.desk
		}
	}
	for name, c := range map[string]struct {
		show   func(t *testing.T) *desk
		row    []string
		height float32
		corner float32 // 0 是没有底，量不出角
	}{
		"审批卡": {talk(fake.Main, nil), []string{"拒绝", "批准"}, theme.HeightRegular, theme.RadiusControl},
		"技能草稿": {talk(fake.Main, func(t *testing.T, d *desk) {
			from := d.world.Services().Conversations.Entries(fake.Main, 0, 1)[0].ID
			d.world.OldDraft(fake.Main, from, from, "", 0)
			d.step(80)
			d.Advance(time.Second)
		}), []string{"不要", "收下"}, theme.HeightRegular, theme.RadiusControl},
		"查找条": {talk(fake.Main, func(t *testing.T, d *desk) {
			d.command(t, "find")
			d.Advance(time.Second)
			d.Type("周报")
			d.Advance(time.Second)
		}), []string{"上一处", "下一处", "完成"}, theme.HeightRegular, 0},
		"对话里就地改鲸鱼": {func(t *testing.T) *desk {
			d, _ := taken(t, setup{still: true})
			d.tap(t, "已命名为「学做面包」")
			return d
		}, []string{"取消", "存储"}, theme.HeightRegular, theme.RadiusControl},
		"技能窗口顶上":  {in(skillsIn, nil, "发布前检查"), []string{"编辑"}, theme.HeightRegular, theme.RadiusControl},
		"原地改一个技能": {in(skillsIn, nil, "发布前检查", "编辑"), []string{"取消", "存储"}, theme.HeightRegular, theme.RadiusControl},
		"窗口的一行里":  {in(connectorsIn, (*fake.World).LoseChrome, ""), []string{"再试一次", "去下载"}, theme.HeightRegular, theme.RadiusControl},
		"一条记忆底下": {talk(fake.Main, func(t *testing.T, d *desk) {
			d.tap(t, "记忆")
			d.tap(t, "预算上限 ¥12,000，超出要重新批")
		}), []string{"没错", "忘掉"}, theme.HeightSmall, theme.RadiusSmall},
		"删鲸鱼":   {talk(fake.Accounts, func(t *testing.T, d *desk) { d.command(t, "delete") }), []string{"取消", "删掉"}, theme.HeightLarge, theme.HeightLarge / 2},
		"编辑鲸鱼":  {talk(fake.Release, func(t *testing.T, d *desk) { d.command(t, "rename") }), []string{"归档", "取消", "存储"}, theme.HeightLarge, theme.HeightLarge / 2},
		"新建连接器": {in(connectorsIn, nil, "", "新建连接器…"), []string{"取消", "创建并连接"}, theme.HeightLarge, theme.HeightLarge / 2},
		"有新版": {func(t *testing.T) *desk {
			u := &updater{}
			u.set(func(s *update.Status) {
				s.Phase, s.Version, s.Notes = update.Ready, "1.1.0", map[string]string{"zh-Hans": "修了三处小毛病。"}
			})
			d := updating(t, u, updates.News{})
			d.click(t, locales.UpdateRestart())
			return d
		}, []string{"跳过这一版", "稍后", "重启更新"}, theme.HeightLarge, theme.HeightLarge / 2},
	} {
		t.Run(name, func(t *testing.T) {
			d := c.show(t)
			d.Advance(time.Second)
			var row []ui.Rect
			for _, b := range c.row {
				at := d.seen(t, b)
				if abs(at.H-c.height) > 0.01 {
					t.Errorf("「%s」高 %v，应当是 %v", b, at.H, c.height)
				}
				row = append(row, at)
			}
			if c.corner == 0 {
				return
			}
			for i, got := range kittest.Corners(d.Tester, row...) {
				if abs(got-c.corner) > 0.6 {
					t.Errorf("「%s」的圆角是 %.1f，应当是 %v", c.row[i], got, c.corner)
				}
			}
		})
	}
}

// sized 查小窗口底下那一排：都是大号，没有不带底的文字按钮，两边不出留白。整张比窗口小，上下看得见窗口。
func (d *desk) sized(t *testing.T) { t.Helper(); d.sizedAt(t, theme.SizeBody) }

// sizedAt 是 sized，正文的字是 body 那么大。
func (d *desk) sizedAt(t *testing.T, body float32) {
	t.Helper()
	tall := theme.HeightLarge * body / theme.SizeBody
	all := d.AccessAll()
	for _, box := range all {
		if box.Role != ui.RoleDialog && box.Role != ui.RoleAlertDialog {
			continue
		}
		foot := box.Bounds.Y + box.Bounds.H - theme.LG
		for _, b := range all {
			mid := b.Bounds.Y + b.Bounds.H/2
			if b.Role != ui.RoleButton || b.Bounds.X < box.Bounds.X || b.Bounds.X > box.Bounds.X+box.Bounds.W || abs(mid-(foot-tall/2)) > 2 {
				continue
			}
			if abs(b.Bounds.H-tall) > 0.01 {
				t.Errorf("小窗口「%s」底下的「%s」高 %v，应当是 %v", box.Name, b.Name, b.Bounds.H, tall)
			}
			if at, in := b.UnclippedBounds, box.UnclippedBounds; at.X < in.X+theme.LG-0.5 || at.X+at.W > in.X+in.W-theme.LG+0.5 {
				t.Errorf("小窗口「%s」从 %v 到 %v，底下的「%s」却从 %v 到 %v", box.Name, in.X, in.X+in.W, b.Name, at.X, at.X+at.W)
			}
			if in, high := box.UnclippedBounds, d.tall(); in.Y < theme.XL-0.5 || in.Y+in.H > high-theme.XL+0.5 {
				t.Errorf("小窗口「%s」从 %v 到 %v，窗口才 %v 高", box.Name, in.Y, in.Y+in.H, high)
			}
		}
	}
}
