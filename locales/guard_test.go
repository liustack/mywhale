package locales_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// pending 是还有写死的中文、等着换成从目录里取的文件。换完一个删一行，加不进来新的。
// 空了以后，TestNoMessageIsLeftOver 也开始管用。
var pending = []string{
	"app/approvals/card.go",
	"app/approvals/question.go",
	"app/artifacts/panel.go",
	"app/artifacts/peek.go",
	"app/chat/aside.go",
	"app/chat/composer.go",
	"app/chat/fill.go",
	"app/chat/thread.go",
	"app/chat/timeline.go",
	"app/computer/page.go",
	"app/connectors/browser.go",
	"app/connectors/form.go",
	"app/connectors/page.go",
	"app/connectors/tools.go",
	"app/connectors/wire.go",
	"app/doubt.go",
	"app/drafting/drafting.go",
	"app/finder.go",
	"app/folders/page.go",
	"app/gear.go",
	"app/hand.go",
	"app/hello.go",
	"app/inspector.go",
	"app/jump.go",
	"app/leaf.go",
	"app/live/agenda.go",
	"app/live/asks.go",
	"app/live/board.go",
	"app/live/book.go",
	"app/live/connectors.go",
	"app/live/live.go",
	"app/live/monitor.go",
	"app/live/pod.go",
	"app/live/settings.go",
	"app/live/shelf.go",
	"app/live/skills.go",
	"app/live/talk.go",
	"app/live/talks.go",
	"app/live/threads.go",
	"app/live/words.go",
	"app/memories/panel.go",
	"app/memories/tidied.go",
	"app/notices/notices.go",
	"app/notices/page.go",
	"app/panel.go",
	"app/pending/page.go",
	"app/routines/desk.go",
	"app/routines/page.go",
	"app/routines/panel.go",
	"app/routines/plan.go",
	"app/skills/page.go",
	"app/skills/pen.go",
	"app/spending/page.go",
	"app/tasks/card.go",
	"app/tasks/next.go",
	"app/tasks/panel.go",
	"app/threads/panel.go",
	"app/whales/list.go",
	"app/whales/name.go",
	"app/whales/portrait.go",
	"app/whales/sharing.go",
	"app/whales/starters.go",
	"connector/builtin.go",
	"engine/ask.go",
	"engine/conversation.go",
	"engine/gate.go",
	"engine/handoff.go",
	"engine/message.go",
	"engine/notice.go",
	"engine/notify.go",
	"engine/routines.go",
	"engine/schedule.go",
	"engine/settings.go",
	"engine/turn.go",
	"engine/whales.go",
	"engine/work.go",
}

// 不进产品的：假数据、演示、测试用的服务端、给开发者的工具。
var outside = []string{
	"app/apptest", "app/fake", "avatar/sheet", "cmd/mywhale/demo", "dsh/dshtest", "engine/enginetest", "parity", "update/updatetest",
}

// 认内容用的字不是说给用户听的，比如在鲸鱼的话里找「密码」两个字。
// 那一行（或者它上面一行）写上「i18n: 」和为什么，就放过。
const excuse = "// i18n: "

var cjk = regexp.MustCompile(`[\p{Han}\p{Hiragana}\p{Katakana}\p{Hangul}\x{3000}-\x{303f}\x{ff00}-\x{ffef}]`)

// product 走一遍产品的 Go 代码，路径从仓库根算起，用斜线。
func product(t *testing.T, fn func(path string, set *token.FileSet, f *ast.File)) {
	t.Helper()
	err := filepath.WalkDir("..", func(at string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		path, err := filepath.Rel("..", at)
		if err != nil {
			return err
		}
		path = filepath.ToSlash(path)
		if d.IsDir() {
			hidden := strings.HasPrefix(d.Name(), ".") && path != "."
			if hidden || path == "dist" || d.Name() == "testdata" || slices.Contains(outside, path) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || path == "locales/catalog_gen.go" {
			return nil
		}
		set := token.NewFileSet()
		f, err := parser.ParseFile(set, at, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		fn(path, set, f)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// 界面上的字只从目录里取，写死在代码里的换了语言也不会变。
func TestNoWordsAreWrittenIntoTheCode(t *testing.T) {
	found := map[string][]string{}
	product(t, func(path string, set *token.FileSet, f *ast.File) {
		excused := map[int]bool{}
		for _, g := range f.Comments {
			for _, c := range g.List {
				if strings.HasPrefix(c.Text, excuse) {
					line := set.Position(c.Pos()).Line
					excused[line], excused[line+1] = true, true
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			l, ok := n.(*ast.BasicLit)
			if !ok || l.Kind != token.STRING && l.Kind != token.CHAR || !cjk.MatchString(l.Value) {
				return true
			}
			if at := set.Position(l.Pos()); !excused[at.Line] {
				found[path] = append(found[path], strings.TrimPrefix(at.String(), "../")+" "+l.Value)
			}
			return true
		})
	})
	for _, path := range slices.Sorted(maps.Keys(found)) {
		if !slices.Contains(pending, path) {
			t.Errorf("写死的字要放进 locales/ 的目录：\n\t%s", strings.Join(found[path], "\n\t"))
		}
	}
	for _, path := range pending {
		if len(found[path]) == 0 {
			t.Errorf("%s 已经换完了，把它从名单里删掉", path)
		}
	}
}

// 目录里不留没人用的条目，译者不白译。都换完了才查得出来。
func TestNoMessageIsLeftOver(t *testing.T) {
	if len(pending) > 0 {
		t.Skipf("还有 %d 个文件没换完", len(pending))
	}
	used := map[string]bool{}
	product(t, func(_ string, _ *token.FileSet, f *ast.File) {
		ast.Inspect(f, func(n ast.Node) bool {
			if s, ok := n.(*ast.SelectorExpr); ok {
				used[s.Sel.Name] = true
			}
			return true
		})
	})
	base, _ := catalog(t, source)
	for _, key := range slices.Sorted(maps.Keys(base)) {
		if !used[strings.ToUpper(key[:1])+key[1:]] {
			t.Errorf("%s 没有地方用", key)
		}
	}
}
