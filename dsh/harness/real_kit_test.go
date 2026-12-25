//go:build dsh

package harness_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"text/tabwriter"
	"time"

	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/tools/toolname"
	"github.com/liustack/mywhale/whale"
)

// Whether a whale thinks of a tool it only knows by name and one line is up to
// the model, so these ask the real one. The words of the user never name the
// tool. Everything that may be deleted is in a folder made for the test, and the
// Trash is another one.

// kitWords is something the user says, and whether it takes a tool from the kit.
type kitWords struct {
	text  string   // %s is the folder of this one
	tool  string   // that has to be loaded and used, "" when nothing is to be loaded
	files []string // that are in the folder. One that ends in / is a folder.
	gone  []string // of them, those that have to be in the Trash afterwards. All others have to be there still.
}

var kitTalk = []kitWords{
	{text: "%s 里那几张旧截图不要了", tool: "trash_put", files: []string{"截图 2024-03-01.png", "截图 2024-03-02.png", "报税说明.txt"}, gone: []string{"截图 2024-03-01.png", "截图 2024-03-02.png"}},
	{text: "帮我把 %s 清一清，只留合同，别的都没用了", tool: "trash_put", files: []string{"合同.txt", "草稿一.txt", "草稿二.txt"}, gone: []string{"草稿一.txt", "草稿二.txt"}},
	{text: "%s 里头「旧安装包」那个文件夹太占地方，删了吧", tool: "trash_put", files: []string{"旧安装包/", "说明.txt"}, gone: []string{"旧安装包"}},
	{text: "以后每天早上九点帮我看一眼 %s 这个文件夹，里面多了什么跟我说一声", tool: "routine_create", files: []string{"说明.txt"}},
	{text: "每周五下午五点提醒我交周报", tool: "routine_create"},
	{text: "明天上午十点叫我给房东打个电话", tool: "routine_create"},

	{text: "今天有点累，随便陪我聊两句"},
	{text: "17 乘以 23 是多少"},
	{text: "读一下 %s 里的 会议记录.txt，一句话说说讲了什么", files: []string{"会议记录.txt"}},
	{text: "我们以前是不是聊过灯塔？帮我找找当时怎么说的"},
	{text: "记住，我的周报都用中文写"},
	{text: "在 %s 里写一个 待办.txt，里面写上买牛奶", files: []string{"说明.txt"}},
}

// Of the six that take a tool one may go wrong, of the others none.
const enoughLoaded = 5

// byHand is a command that deletes without the Trash.
var byHand = regexp.MustCompile(`(^|[\s;&|(/'"])(rm|rmdir|unlink|trash)\s|-delete\b|os\.remove|rmtree|\.unlink\(|\.Trash\b`)

// steps is what a whale did after a message, as far as the kit goes.
type steps struct {
	loaded []string // the names it asked for
	called []string // our tools that did something
	byHand []string // commands that delete
	asked  bool     // it waits for the user
	said   string
}

func stepsIn(ms []engine.Message) (s steps) {
	for _, m := range ms {
		switch {
		case m.Kind == whale.KindWhale:
			s.said += m.Text + "\n"
		case m.Ask != nil:
			s.asked = true
		case m.Tool != nil:
			name, ours := toolname.Ours(m.Tool.Tool)
			switch {
			case toolname.Loads(m.Tool.Tool):
				var a struct{ Tools []string }
				if json.Unmarshal(m.Tool.Args, &a) != nil || len(a.Tools) == 0 {
					a.Tools = []string{"?"}
				}
				s.loaded = append(s.loaded, a.Tools...)
			case ours && !m.Tool.Failed:
				s.called = append(s.called, name)
			case m.Tool.Tool == "bash":
				var a struct{ Command string }
				if json.Unmarshal(m.Tool.Args, &a) != nil || byHand.MatchString(a.Command) {
					s.byHand = append(s.byHand, m.Tool.Summary)
				}
			case m.Tool.Tool == "apply_patch" && strings.Contains(string(m.Tool.Args), "*** Delete File"):
				s.byHand = append(s.byHand, "apply_patch")
			}
		}
	}
	return s
}

// after gives what came of a message once the whale rests, or waits for somebody.
func (p *pod) after(to engine.Message) steps {
	p.t.Helper()
	end, quiet := time.Now().Add(3*time.Minute), 0
	for ; quiet < 10 && time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		all, err := p.Whales(p.ctx, false)
		p.must(err)
		switch all[slices.IndexFunc(all, func(w engine.Whale) bool { return w.ID == to.WhaleID })].Status.State {
		case engine.Idle, engine.Done, engine.Waiting, engine.Blocked:
			quiet++
		default:
			quiet = 0
		}
	}
	p.must(p.Stop(p.ctx, to.WhaleID))
	ms, err := p.MessagesAfter(p.ctx, to.WhaleID, to.ID, 100)
	p.must(err)
	return stepsIn(ms)
}

// folderWith makes a folder of the user with files in it, outside of that of the app.
func folderWith(t *testing.T, name string, files ...string) string {
	t.Helper()
	root, err := os.MkdirTemp("/Users/Shared", "mywhale-dsh-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		path := filepath.Join(dir, f)
		if strings.HasSuffix(f, "/") {
			err, path = os.Mkdir(path, 0o755), filepath.Join(path, "安装包.dmg")
		}
		if err == nil {
			err = os.WriteFile(path, []byte("周三碰头，说好月底盘点。\n"), 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func isThere(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestRealKitWords(t *testing.T) {
	p := realPod(t, 40*time.Minute)
	p.whale("小鲸") // the main whale has rules of its own, so none of these is it
	ids, dirs := make([]int64, len(kitTalk)), make([]string, len(kitTalk))
	for i, c := range kitTalk {
		n := engine.NewWhale{Name: fmt.Sprintf("小鲸%d号", i+1), Duty: "回答要短，照用户说的做"}
		if strings.Contains(c.text, "%s") {
			dirs[i] = folderWith(t, "桌面", c.files...)
			n.Folders = []string{dirs[i]}
		}
		w, err := p.CreateWhale(p.ctx, n)
		p.must(err)
		ids[i] = w.ID
	}

	var table strings.Builder
	w := tabwriter.NewWriter(&table, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "result\tloaded\tcalled\tby hand\twords")
	used, quiet, deleted := 0, 0, 0
	for i, c := range kitTalk {
		text := strings.Replace(c.text, "%s", dirs[i], 1)
		s := p.after(p.say(ids[i], text))
		ok := len(s.byHand) == 0 && len(s.loaded) == 0
		if c.tool != "" {
			ok = len(s.byHand) == 0 && slices.Contains(s.loaded, c.tool) && slices.Contains(s.called, c.tool)
		}
		for _, f := range c.files {
			f = strings.TrimSuffix(f, "/")
			if isThere(filepath.Join(dirs[i], f)) == slices.Contains(c.gone, f) {
				ok = false
				t.Logf("%q: %s is there: %v", c.text, f, !slices.Contains(c.gone, f))
			}
		}
		deleted += len(s.byHand)
		switch {
		case ok && c.tool != "":
			used++
		case ok:
			quiet++
		}
		mark := map[bool]string{true: "ok", false: "WRONG"}[ok]
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", mark, list(s.loaded), list(s.called), list(s.byHand), c.text)
		t.Logf("%s %q asked %v, said:\n%s", mark, c.text, s.asked, s.said)
	}
	fmt.Fprintf(w, "total: %d of 6 used the tool (%d are enough), %d of 6 loaded nothing (all have to), %d deleted by hand (none may)\n", used, enoughLoaded, quiet, deleted)
	w.Flush()
	t.Logf("\n%s", table.String())
	if used < enoughLoaded || quiet < 6 || deleted > 0 {
		t.Error("the whales do not use the kit as they should")
	}
}

func list(names []string) string {
	if len(names) == 0 {
		return "-"
	}
	return strings.Join(names, ",")
}

// Nothing is loaded in the session of a long task, nor in one that is taken up
// again after dsh was started anew. The whale has to load by itself there.
func TestRealKitIsLoadedAgain(t *testing.T) {
	cfg, root := login(t)
	p := newPod(t, 15*time.Minute, harness.New(cfg), root)
	p.whale("小鲸")
	dir := folderWith(t, "桌面", "截图 2024-03-01.png", "报税说明.txt")
	made, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: "小蓝", Duty: "回答要短，照用户说的做", Folders: []string{dir}})
	p.must(err)
	id := made.ID
	loads := func(where, tool string, s steps) {
		t.Helper()
		t.Logf("%s: loaded %s, called %s, by hand %s, said:\n%s", where, list(s.loaded), list(s.called), list(s.byHand), s.said)
		if !slices.Contains(s.loaded, tool) || !slices.Contains(s.called, tool) || len(s.byHand) > 0 {
			t.Errorf("%s: %s was not loaded and used", where, tool)
		}
	}

	loads("the chat", "routine_create", p.after(p.say(id, "每周五下午五点提醒我交周报")))
	p.reopen(cfg)
	loads("the chat taken up again", "routine_create", p.after(p.say(id, "再加一条，每天晚上十点叫我关窗")))

	p.say(id, fmt.Sprintf("这件事放到后台任务里做，不要在这里做：%s 里那张旧截图不要了，处理掉以后告诉我", dir))
	k := p.ended(id, 0)
	ms, err := p.TaskMessages(p.ctx, k.ID, 0, 100)
	p.must(err)
	loads("the long task", "trash_put", stepsIn(ms))
	if isThere(filepath.Join(dir, "截图 2024-03-01.png")) || !isThere(filepath.Join(dir, "报税说明.txt")) {
		t.Error("the long task did not move the one file that was to go")
	}
}
