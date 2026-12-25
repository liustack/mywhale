package app_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/fake"
)

// owned 是一份自己的假数据，文件不和别的测试共用，missing 那几个从盘上删掉。回它的产物所在的目录。
func owned(t *testing.T, missing ...string) (*fake.World, string) {
	t.Helper()
	root := t.TempDir()
	w, dir := fake.NewIn(root, func() time.Time { return noon }, 40), filepath.Join(root, "文稿")
	for _, name := range missing {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	return w, dir
}

// in 是一个目录里的这几个文件。
func in(dir string, names ...string) (out []string) {
	for _, n := range names {
		out = append(out, filepath.Join(dir, n))
	}
	return out
}

type peeked struct {
	paths []string
	at    int
	from  func(int) (ui.Rect, bool)
}

func (d *desk) watchPeeks() *[]peeked {
	var seen []peeked
	d.win.Peek.Show = func(paths []string, at int, from func(int) (ui.Rect, bool)) error {
		seen = append(seen, peeked{paths, at, from})
		return nil
	}
	return &seen
}

func TestSpacePreviewsAnArtifact(t *testing.T) {
	world, dir := owned(t, "催问邮件.md", "接口说明-精简版.md")
	d := open(t, setup{world: world})
	seen := d.watchPeeks()
	if err := d.Focus("快速查看 限流实测.csv"); err != nil {
		t.Fatal(err)
	}
	d.press(0, ui.KeySpace)
	if len(*seen) != 1 {
		t.Fatalf("按空格看了 %d 次", len(*seen))
	}
	got := (*seen)[0]
	// 不在了的跳过，左右键能翻到剩下的。
	if want := in(dir, "README.en.md", "限流实测.csv", "预算对照表 Budget vs Actual 2026 Q4 最终版 v3（含税）.csv", "会议记录-1215.md"); !slices.Equal(got.paths, want) || got.at != 1 {
		t.Fatalf("看的是 %q 的第 %d 个，期望 %q 的第 1 个", got.paths, got.at, want)
	}
	for i, name := range []string{"快速查看 README.en.md", "快速查看 限流实测.csv"} {
		row, _ := d.AccessNamed(name)
		if r, ok := got.from(i); !ok || r.W == 0 || i == 1 && r != row.Bounds {
			t.Errorf("%s 从 %v 长出来", name, r)
		}
	}
	d.press(ui.Cmd, ui.KeyY) // 键盘还停在这一行上，还是看它
	if len(*seen) != 2 || (*seen)[1].at != 1 {
		t.Errorf("Cmd+Y 看的不是停着的那个：%+v", *seen)
	}
}

func TestPreviewShortcutShowsTheLatest(t *testing.T) {
	world, _ := owned(t)
	d := open(t, setup{world: world})
	seen := d.watchPeeks()
	d.press(ui.Cmd, ui.KeyY)
	if len(*seen) != 1 || (*seen)[0].at != 0 || len((*seen)[0].paths) != 6 {
		t.Fatalf("Cmd+Y 看的是 %+v", *seen)
	}
}

func TestMissingArtifactSaysSo(t *testing.T) {
	world, _ := owned(t, "限流实测.csv")
	d := open(t, setup{world: world})
	seen := d.watchPeeks()
	if err := d.Focus("限流实测.csv，不在了"); err != nil {
		t.Fatal(err)
	}
	d.press(0, ui.KeySpace)
	if len(*seen) != 0 || !d.HasText("找不到「限流实测.csv」") {
		t.Errorf("文件不在了，看了 %d 次，画面上是 %q", len(*seen), d.Texts())
	}
}

func TestArtifactsDragOut(t *testing.T) {
	world, dir := owned(t, "催问邮件.md", "接口说明-精简版.md")
	d := open(t, setup{world: world})
	drag := func(name string) []string {
		row, ok := d.AccessNamed(name)
		if !ok {
			t.Fatalf("没有 %s", name)
		}
		from := ui.Point{X: row.Bounds.X + 40, Y: row.Bounds.Y + row.Bounds.H/2}
		d.Press(from, 0)
		d.MoveTo(ui.Point{X: from.X - 30, Y: from.Y})
		out := d.DataDrag()
		if out == nil {
			return nil
		}
		files, _ := out.Data.Files()
		d.FinishDataDrag(transfer.Result{})
		d.Release(ui.Point{X: from.X - 30, Y: from.Y})
		return files
	}
	if got := drag("快速查看 限流实测.csv"); !slices.Equal(got, []string{filepath.Join(dir, "限流实测.csv")}) {
		t.Errorf("拖出去的是 %q", got)
	}
	if got := drag("催问邮件.md，不在了"); len(got) != 0 {
		t.Errorf("不在了的文件拖出去了 %q", got)
	}
	if !strings.Contains(strings.Join(d.Texts(), "\n"), "找不到「催问邮件.md」") {
		t.Error("没说文件不在了")
	}
}
