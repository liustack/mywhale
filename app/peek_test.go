package app_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// shelfOf 造出小鲸的几个产物，除了 missing 说的那个，回它们所在的目录。
func shelfOf(t *testing.T, missing string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "文稿")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"README.en.md", "限流实测.csv", "催问邮件.md"} {
		if name == missing {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("一"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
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
	dir := shelfOf(t, "催问邮件.md")
	d := open(t, setup{history: 40})
	seen := d.watchPeeks()
	if err := d.Focus("打开 限流实测.csv"); err != nil {
		t.Fatal(err)
	}
	d.press(0, ui.KeySpace)
	if len(*seen) != 1 {
		t.Fatalf("按空格看了 %d 次", len(*seen))
	}
	got := (*seen)[0]
	// 不在了的那个跳过，左右键能翻到剩下的。
	if want := []string{filepath.Join(dir, "README.en.md"), filepath.Join(dir, "限流实测.csv")}; !slices.Equal(got.paths, want) || got.at != 1 {
		t.Fatalf("看的是 %q 的第 %d 个，期望 %q 的第 1 个", got.paths, got.at, want)
	}
	for i, name := range []string{"打开 README.en.md", "打开 限流实测.csv"} {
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
	shelfOf(t, "")
	d := open(t, setup{history: 40})
	seen := d.watchPeeks()
	d.press(ui.Cmd, ui.KeyY)
	if len(*seen) != 1 || (*seen)[0].at != 0 || len((*seen)[0].paths) != 3 {
		t.Fatalf("Cmd+Y 看的是 %+v", *seen)
	}
}

func TestMissingArtifactSaysSo(t *testing.T) {
	shelfOf(t, "限流实测.csv")
	d := open(t, setup{history: 40})
	seen := d.watchPeeks()
	if err := d.Focus("打开 限流实测.csv"); err != nil {
		t.Fatal(err)
	}
	d.press(0, ui.KeySpace)
	if len(*seen) != 0 || !d.HasText("找不到「限流实测.csv」") {
		t.Errorf("文件不在了，看了 %d 次，画面上是 %q", len(*seen), d.Texts())
	}
}

func TestArtifactsDragOut(t *testing.T) {
	dir := shelfOf(t, "催问邮件.md")
	d := open(t, setup{history: 40})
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
	if got := drag("打开 限流实测.csv"); !slices.Equal(got, []string{filepath.Join(dir, "限流实测.csv")}) {
		t.Errorf("拖出去的是 %q", got)
	}
	if got := drag("打开 催问邮件.md"); len(got) != 0 {
		t.Errorf("不在了的文件拖出去了 %q", got)
	}
	if !strings.Contains(strings.Join(d.Texts(), "\n"), "找不到「催问邮件.md」") {
		t.Error("没说文件不在了")
	}
}
