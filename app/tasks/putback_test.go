package tasks_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/theme"
)

// folder 是一个改过文件夹的支线：假数据里的板，能让它出错。
type folder struct {
	tasks.Board
	world       *fake.World
	paths, over []string // 上一次叫放回去的
	refuse      error
	left        []tasks.Left // 撤销时没动的
}

func (f *folder) PutBack(id int64, round int, paths, over []string) (tasks.PutBackDone, error) {
	f.paths, f.over = paths, over
	if f.refuse != nil {
		return tasks.PutBackDone{}, f.refuse
	}
	return f.Board.PutBack(id, round, paths, over)
}

func (f *folder) UndoPutBack(id int64, round int) (tasks.PutBackDone, error) {
	if f.refuse != nil {
		return tasks.PutBackDone{}, f.refuse
	}
	done, err := f.Board.UndoPutBack(id, round)
	done.Left = f.left
	return done, err
}

var ended = tasks.Round{Number: 2, Bytes: 48_000_000, Ended: noon.Add(-time.Hour), Until: noon.Add(-time.Hour).AddDate(0, 0, 30)}

// edited 是改了这几样的一个做完的支线，画出它的卡片。
func edited(t *testing.T, dark bool, tag string, r tasks.Round, changes ...tasks.Change) (*ui.Tester, *folder) {
	t.Helper()
	w := fake.New(func() time.Time { return noon }, 0)
	w.Edited(fake.TaskReadme, r, changes...)
	f := &folder{Board: w.Services().Tasks, world: w}
	tt := ui.NewTesterWith(func() {
		theme.Apply(ui.Current())
		now := kit.Follow(f.Watch, func() tasks.Task { k, _ := f.Task(fake.TaskReadme); return k })
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(theme.LG), s.Background(theme.Canvas)).Children(func() {
			tasks.Card(now.Get, tasks.Hands{Board: f, Now: func() time.Time { return noon }, Aside: func(do func()) { do() },
				Peek: &files.Peek{Aside: func(do func()) { do() }}, Keep: func(tasks.Task) {}, Repeat: func(tasks.Task) {}})
		})
		kit.Toasts(s.Of(s.Bottom(theme.LG), s.Left(0), s.Right(0)))
	}, 720, 640, ui.TesterOptions{Dark: dark, Now: noon})
	tt.SetLocale(tag)
	tt.SetScale(2)
	tt.Advance(time.Second)
	t.Cleanup(tt.Close)
	return tt, f
}

func says(t *testing.T, tt *ui.Tester, words ...string) {
	t.Helper()
	for _, w := range words {
		if !tt.HasText(w) {
			t.Errorf("没说「%s」，说的是 %q", w, tt.Texts())
		}
	}
}

func silent(t *testing.T, tt *ui.Tester, words ...string) {
	t.Helper()
	for _, w := range words {
		if _, ok := tt.AccessNamed(w); ok || tt.HasText(w) {
			t.Errorf("不该有「%s」，有的是 %q", w, tt.Texts())
		}
	}
}

// down 把单子滚到底。
func down(tt *ui.Tester) {
	at, _ := tt.Find("README.md，改回去") // 在单子中间
	tt.Scroll(ui.Point{X: at.X + at.W/2, Y: at.Y + at.H/2}, 0, 1000)
	tt.Advance(time.Second)
}

var some = []tasks.Change{
	{Path: "README.md", Kind: tasks.FileChanged, Files: 1},
	{Path: "docs/旧说明.md", Kind: tasks.FileGone, Files: 1},
	{Path: "docs/新说明.md", Kind: tasks.FileMade, Files: 1},
	{Path: "dist", Kind: tasks.FileMade, Folder: true, Files: 214},
	{Path: "docs/报价.xlsx", Kind: tasks.FileChanged, Files: 1, Since: true},
	{Path: "记录.md", Kind: tasks.FileChanged, Files: 1, Since: true},
	{Path: "素材/片头.mov", Kind: tasks.FileChanged, Files: 1, Unkept: "只在云端，没留下原来的"},
}

// 单子先说清每一样会怎么样。后来又变过的单独一组，写着名字，不勾，不勾就不动。
func TestChangedSinceIsNamedAndLeftAloneUnlessPicked(t *testing.T) {
	tt, f := edited(t, false, "zh-CN", ended, some...)
	says(t, tt, "改了 220 个文件", "原来的留到 "+kit.Date(ended.Until))
	press(t, tt, "放回原样…")
	says(t, tt, "把文件放回原样", "README.md", "改回去", "拿走", "放回来", "dist/", "整个文件夹，214 个文件", "后来又变过", "报价.xlsx", "记录.md", "放不回去", "素材/片头.mov", "只在云端，没留下原来的", "后来又变过的 2 个没勾，不会动。")
	for name, on := range map[string]bool{"README.md，改回去": true, "dist/，整个文件夹，214 个文件，拿走": true, "报价.xlsx，docs，改回去": false, "记录.md，改回去": false} {
		if got := tt.Checked(name); got != on {
			t.Errorf("「%s」勾着是 %v", name, got)
		}
	}
	press(t, tt, "放回 217 个文件")
	if want := []string{"README.md", "docs/旧说明.md", "docs/新说明.md", "dist"}; !slices.Equal(f.paths, want) || len(f.over) != 0 {
		t.Errorf("放回的是 %q，盖掉的是 %q", f.paths, f.over)
	}
	says(t, tt, "217 个文件放回原样了", "改了 220 个文件，放回了 217 个", "放回原样…")
	silent(t, tt, "把文件放回原样")
}

// 勾上一个就只盖那一个，勾上「全部」就是那一组全部。
func TestPickingWhatChangedSince(t *testing.T) {
	tt, f := edited(t, false, "zh-CN", ended, some...)
	press(t, tt, "放回原样…")
	press(t, tt, "全部 217 个文件") // 去掉
	if a, ok := tt.AccessNamed("放回"); !ok || !a.Disabled {
		t.Error("一个都没勾，还能按放回")
	}
	down(tt)
	press(t, tt, "记录.md，改回去")
	press(t, tt, "放回 1 个文件")
	if !slices.Equal(f.paths, []string{"记录.md"}) || !slices.Equal(f.over, []string{"记录.md"}) {
		t.Errorf("放回的是 %q，盖掉的是 %q", f.paths, f.over)
	}

	tt, f = edited(t, false, "zh-CN", ended, some...)
	press(t, tt, "放回原样…")
	down(tt)
	press(t, tt, "全部 2 个文件")
	silent(t, tt, "后来又变过的 2 个没勾，不会动。")
	press(t, tt, "放回 219 个文件")
	if !slices.Equal(f.over, []string{"docs/报价.xlsx", "记录.md"}) || len(f.paths) != 6 {
		t.Errorf("放回的是 %q，盖掉的是 %q", f.paths, f.over)
	}
}

// 有一样没放回，就不说都放回了：窗口留着，说出是哪个、为什么。
func TestWhatWasNotPutBackIsNamed(t *testing.T) {
	tt, f := edited(t, false, "zh-CN", ended, tasks.Change{Path: "a.md", Kind: tasks.FileChanged, Files: 1}, tasks.Change{Path: "b.md", Kind: tasks.FileChanged, Files: 1})
	press(t, tt, "放回原样…")
	// 单子拿出来以后，b.md 又变了。
	was, _ := f.PutBackPlan(fake.TaskReadme, 2)
	was[1].Since = true
	f.world.Edited(fake.TaskReadme, ended, was...)
	press(t, tt, "放回 2 个文件")
	says(t, tt, "有 1 个没放回", "b.md", "后来又变过，没动它", "1 个文件放回原样了")
	silent(t, tt, "2 个文件放回原样了")
	press(t, tt, "完成")
	says(t, tt, "改了 2 个文件，放回了 1 个")
}

// 没放成就留在单子上说为什么，不说放好了。
func TestAPutBackThatFailsSaysSo(t *testing.T) {
	tt, f := edited(t, false, "zh-CN", ended, some[0])
	f.refuse = errors.New("支线「对账」正在改这个文件夹，等它做完再试。")
	press(t, tt, "放回原样…")
	press(t, tt, "放回 1 个文件")
	says(t, tt, "把文件放回原样", f.refuse.Error(), "改了 1 个文件")
	silent(t, tt, "1 个文件放回原样了")
}

// 放回去能撤销，从提示条、从卡片都行。撤销时又变过的不动，说出是哪个。
func TestPuttingBackIsUndone(t *testing.T) {
	tt, f := edited(t, false, "zh-CN", ended, some[0], some[1])
	press(t, tt, "放回原样…")
	press(t, tt, "放回 2 个文件")
	says(t, tt, "2 个文件放回原样了", "能撤销到 "+kit.Date(ended.Until))
	silent(t, tt, "放回原样…")
	press(t, tt, "撤销")
	says(t, tt, "撤销了，2 个文件又是支线改过的样子", "改了 2 个文件", "放回原样…")

	f.left = []tasks.Left{{Path: "README.md", Why: "后来又变过，没动它"}}
	press(t, tt, "放回原样…")
	press(t, tt, "放回 2 个文件")
	press(t, tt, "撤销")
	says(t, tt, "有 1 个没撤销", "README.md", "后来又变过，没动它")
}

// 放不回去的，卡片照实说为什么，不给走不通的按钮。还没看完改了哪些的先不说。
func TestWhenNothingCanBePutBack(t *testing.T) {
	for name, c := range map[string]struct {
		round   tasks.Round
		changed int
		says    []string
		never   []string
	}{
		"没留":   {tasks.Round{Unkept: "在另一块盘上，没留下原来的"}, 3, []string{"这次改的放不回去", "在另一块盘上，没留下原来的"}, []string{"放回原样…"}},
		"没留没改": {tasks.Round{Unkept: "在另一块盘上，没留下原来的"}, 0, nil, []string{"放回原样…", "这次改的放不回去"}},
		"到期":   {tasks.Round{Files: 3, Expired: true, Until: noon}, 3, []string{"改了 3 个文件", "原来的只留到 " + kit.Date(noon) + "，放不回去了"}, []string{"放回原样…", "撤销"}},
		"还在看":  {tasks.Round{Open: true}, 3, []string{"改了 3 个文件"}, []string{"放回原样…"}},
	} {
		tt, f := edited(t, false, "zh-CN", ended, some[0])
		f.world.Work(fake.TaskReadme, func(k *tasks.Task) { k.Changed, k.Rounds = c.changed, []tasks.Round{c.round} })
		tt.Advance(time.Second)
		t.Log(name)
		says(t, tt, c.says...)
		silent(t, tt, c.never...)
	}
}

// 改过几次的，先看最近一次，能换到前面哪一次。
func TestEachRoundHasItsOwnList(t *testing.T) {
	tt, f := edited(t, false, "zh-CN", ended, some[0])
	f.world.Work(fake.TaskReadme, func(k *tasks.Task) {
		first := ended
		first.Number, first.Files, first.Ended = 1, 4, noon.Add(-26*time.Hour)
		k.Rounds = append(k.Rounds, first)
	})
	tt.Advance(time.Second)
	press(t, tt, "放回原样…")
	press(t, tt, "哪一次改的，今天 09:24，1 个文件")
	if err := tt.ChooseMenuItem("昨天 08:24，4 个文件"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if _, ok := tt.AccessNamed("哪一次改的，昨天 08:24，4 个文件"); !ok {
		t.Errorf("没换过去：%q", tt.Texts())
	}
}

// 几万个文件的单子也打得开，只画看得见的，全部都能勾。
func TestAVeryLongList(t *testing.T) {
	var all []tasks.Change
	for i := range 30_000 {
		all = append(all, tasks.Change{Path: fmt.Sprintf("src/%05d.go", i), Kind: tasks.FileChanged, Files: 1})
	}
	tt, f := edited(t, false, "zh-CN", ended, all...)
	at := time.Now()
	press(t, tt, "放回原样…")
	if took := time.Since(at); took > 5*time.Second {
		t.Errorf("打开要 %v", took)
	}
	if n := len(tt.Texts()); n > 400 {
		t.Errorf("画了 %d 句字", n)
	}
	press(t, tt, "00001.go，src，改回去")
	press(t, tt, "放回 29,999 个文件")
	if len(f.paths) != 29_999 || slices.Contains(f.paths, "src/00001.go") {
		t.Errorf("放回了 %d 个", len(f.paths))
	}
}

// 几种样子各拍一张，深浅两色，两种语言。
func TestLookOfPuttingBack(t *testing.T) {
	for _, tag := range []string{"zh-CN", "en"} {
		for _, dark := range []bool{false, true} {
			name := func(n string) string { return "put-back-" + n + "-" + strings.TrimSuffix(tag, "-CN") }
			r := ended
			r.Commits = true
			tt, f := edited(t, dark, tag, r, some...)
			shoot(t, tt, name("card"), dark)
			open := map[string]string{"zh-CN": "放回原样…", "en": "Put Back…"}[tag]
			press(t, tt, open)
			shoot(t, tt, name("list"), dark)
			do := map[string]string{"zh-CN": "放回 217 个文件", "en": "Put Back 217 Files"}[tag]
			press(t, tt, do)
			shoot(t, tt, name("done"), dark)
			tt, f = edited(t, dark, tag, r, some[0], some[1])
			press(t, tt, open)
			was, _ := f.PutBackPlan(fake.TaskReadme, 2)
			was[0].Since = true
			f.world.Edited(fake.TaskReadme, r, was...)
			press(t, tt, map[string]string{"zh-CN": "放回 2 个文件", "en": "Put Back 2 Files"}[tag])
			shoot(t, tt, name("left"), dark)
			tt, f = edited(t, dark, tag, r, some[0], some[1])
			f.world.Work(fake.TaskReadme, func(k *tasks.Task) {
				k.Rounds = []tasks.Round{{Unkept: map[string]string{"zh-CN": "在另一块盘上，没留下原来的", "en": "On another disk, so no original was kept"}[tag]}}
			})
			tt.Advance(time.Second)
			shoot(t, tt, name("unkept"), dark)
		}
	}
}
