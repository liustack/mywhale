package files_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/theme"
)

// table 是摆着几个文件的一块界面，记下看了什么、打开了什么、在访达里亮出了什么。
type table struct {
	*ui.Tester
	dir  string
	peek *files.Peek
	did  []string
}

// lay 在盘上写好 names，每个画成一颗按钮。名字带 * 的给它可执行的权限。gone 里的画着，盘上没有。
func lay(t *testing.T, names []string, gone ...string) *table {
	t.Helper()
	k := &table{dir: t.TempDir()}
	short := func(paths []string) string {
		var out []string
		for _, p := range paths {
			out = append(out, filepath.Base(p))
		}
		return strings.Join(out, " ")
	}
	k.peek = &files.Peek{Aside: func(f func()) { f() },
		Show: func(paths []string, at int, _ func(int) (ui.Rect, bool)) error {
			k.did = append(k.did, "看 "+filepath.Base(paths[at])+"："+short(paths))
			return nil
		},
		Open:   func(path string) error { k.did = append(k.did, "打开 "+filepath.Base(path)); return nil },
		Reveal: func(path string) error { k.did = append(k.did, "亮出 "+filepath.Base(path)); return nil },
	}
	var all []files.File
	for _, n := range names {
		name, runs := strings.CutSuffix(n, "*")
		mode := os.FileMode(0o600)
		if runs {
			mode = 0o700
		}
		if err := os.WriteFile(filepath.Join(k.dir, name), []byte("一"), mode); err != nil {
			t.Fatal(err)
		}
		all = append(all, files.At(filepath.Join(k.dir, name)))
	}
	for _, n := range gone {
		all = append(all, files.At(filepath.Join(k.dir, n)))
	}
	k.Tester = ui.NewTester(func() {
		theme.Apply(ui.Current())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			for _, f := range all {
				f.Visit = func() { k.did = append(k.did, "去看 "+f.Name) }
				p := k.peek.Spot(f)
				p.Handle(ui.ButtonBase().Style(s.Height(24)), func() []files.File { return all }).Children(func() { ui.Text(f.Name) })
			}
			ui.ButtonBase().OnClick(k.peek.Again).Children(func() { ui.Text("重查") })
		})
		ui.ToastViewportBase(func(ui.Element) {}, func(p ui.ToastParts) { p.Root.Children(func() { ui.Text(p.Title) }) })
	}, 400, 900)
	k.SetLocale("zh-CN")
	k.Advance(time.Second)
	t.Cleanup(k.Close)
	return k
}

func (k *table) want(t *testing.T, how string, want ...string) {
	t.Helper()
	if !slices.Equal(k.did, want) {
		t.Errorf("%s，做的是 %q，期望 %q", how, k.did, want)
	}
	k.did = nil
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// 会跑起来的，点一下、按空格、左右翻，三条路都到不了快速查看：那里有一颗「打开」，点了它就跑了。
func TestWhatRunsIsNeverPreviewed(t *testing.T) {
	risky := []string{"安装.pkg", "RUN.command", "备份.SH", "清理.py", "页面.js", "构建*", "壳.dmg", "帮手.xyz*"}
	k := lay(t, append([]string{"甲.md", "拷来的.pdf*"}, append(risky, "乙.csv")...))
	must(t, k.Click("甲.md"))
	k.want(t, "点一份文稿", "看 甲.md：甲.md 拷来的.pdf 乙.csv")
	for _, n := range risky {
		name := strings.TrimSuffix(n, "*")
		must(t, k.Click(name))
		k.want(t, "点 "+name, "亮出 "+name)
		must(t, k.Focus("在访达中显示 "+name))
		k.Key(0, ui.KeySpace)
		k.want(t, "在 "+name+" 上按空格", "亮出 "+name)
		must(t, k.RightClick(name))
		if got := k.Menu(); slices.Contains(got, "快速查看") || slices.Contains(got, "用默认应用打开") {
			t.Errorf("%s 的右键里有 %q", name, got)
		}
		k.Key(0, ui.KeyEscape)
	}
}

// 替身的名字看着是文稿，指着的是脚本，一样不看。
func TestALinkToWhatRunsIsNotPreviewed(t *testing.T) {
	k := lay(t, []string{"甲.md"}, "说明.txt", "图.png")
	script := filepath.Join(k.dir, "真身.command")
	must(t, os.WriteFile(script, []byte("一"), 0o600))
	must(t, os.Symlink(script, filepath.Join(k.dir, "说明.txt")))
	must(t, k.Click("说明.txt"))
	k.want(t, "点指着脚本的替身", "亮出 说明.txt")
	must(t, k.Click("甲.md"))
	k.want(t, "翻的时候也跳过", "看 甲.md：甲.md")
}

// 画着的时候还在，点之前没了：说出来，不打开一个空的。回到窗口里来，那一行自己变成不在了。
func TestAFileThatGoesWhileShownIsTold(t *testing.T) {
	k := lay(t, []string{"甲.md", "乙.md", "丙.md"})
	must(t, os.Remove(filepath.Join(k.dir, "乙.md")))
	must(t, k.Click("甲.md"))
	k.want(t, "翻的时候跳过不在的", "看 甲.md：甲.md 丙.md")
	must(t, k.Click("乙.md"))
	k.Advance(time.Second)
	k.want(t, "点不在了的")
	if !k.HasText("找不到「乙.md」") {
		t.Errorf("没说找不到，画面上是 %q", k.Texts())
	}
	if _, ok := k.AccessNamed("乙.md，不在了"); !ok {
		t.Error("那一行没变成不在了")
	}
	must(t, os.Remove(filepath.Join(k.dir, "丙.md")))
	must(t, k.Click("重查"))
	k.Advance(time.Second)
	if _, ok := k.AccessNamed("丙.md，不在了"); !ok {
		t.Error("重查以后那一行没变成不在了")
	}
	must(t, k.RightClick("丙.md"))
	if got := k.Menu(); !slices.Equal(got, []string{"去对话里看"}) {
		t.Errorf("不在了的右键里是 %q", got)
	}
}

func TestEverythingInTheMenuWorks(t *testing.T) {
	k := lay(t, []string{"甲.md", "乙.md"})
	pick := func(item string) {
		must(t, k.RightClick("乙.md"))
		must(t, k.ChooseMenuItem(item))
		k.Advance(100 * time.Millisecond)
	}
	must(t, k.RightClick("乙.md"))
	if got, want := k.Menu(), []string{"快速查看", "用默认应用打开", "在访达中显示", "-", "拷贝", "拷贝路径", "-", "去对话里看"}; !slices.Equal(got, want) {
		t.Fatalf("右键里是 %q", got)
	}
	k.Key(0, ui.KeyEscape)
	pick("快速查看")
	k.want(t, "快速查看", "看 乙.md：甲.md 乙.md")
	pick("用默认应用打开")
	k.want(t, "打开", "打开 乙.md")
	pick("在访达中显示")
	k.want(t, "显示", "亮出 乙.md")
	pick("去对话里看")
	k.want(t, "去看", "去看 乙.md")
	path := filepath.Join(k.dir, "乙.md")
	pick("拷贝")
	if got, err := k.ClipboardData().Files(); err != nil || !slices.Equal(got, []string{path}) {
		t.Errorf("拷贝的是 %q %v", got, err)
	}
	pick("拷贝路径")
	if got := k.Clipboard(); got != path {
		t.Errorf("拷贝的路径是 %q", got)
	}
}
