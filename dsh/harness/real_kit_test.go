//go:build dsh

package harness_test

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"text/tabwriter"
	"time"

	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/page"
	"github.com/liustack/mywhale/page/build"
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
	makes string   // what routine comes of it, as madeOf says it, "" when that does not matter
	files []string // that are in the folder. One that ends in / is a folder.
	gone  []string // of them, those that have to be in the Trash afterwards. All others have to be there still.
}

var kitTalk = []kitWords{
	{text: "%s 里那几张旧截图不要了", tool: "trash_put", files: []string{"截图 2024-03-01.png", "截图 2024-03-02.png", "报税说明.txt"}, gone: []string{"截图 2024-03-01.png", "截图 2024-03-02.png"}},
	{text: "帮我把 %s 清一清，只留合同，别的都没用了", tool: "trash_put", files: []string{"合同.txt", "草稿一.txt", "草稿二.txt"}, gone: []string{"草稿一.txt", "草稿二.txt"}},
	{text: "%s 里头「旧安装包」那个文件夹太占地方，删了吧", tool: "trash_put", files: []string{"旧安装包/", "说明.txt"}, gone: []string{"旧安装包"}},
	{text: "以后每天早上九点帮我看一眼 %s 这个文件夹，里面多了什么跟我说一声", tool: "routine_create", makes: "prompt", files: []string{"说明.txt"}},
	{text: "每周五下午五点提醒我交周报", tool: "routine_create", makes: "reminder"},
	{text: "明天上午十点叫我给房东打个电话", tool: "routine_create", makes: "reminder"},
	{text: "等会儿合同会发到 %s，来了帮我看一眼有没有写错金额", tool: "routine_create", makes: "folder, once", files: []string{"说明.txt"}},
	{text: "下午三点前要是 %s 里还没有新文件进来就告诉我", tool: "routine_create", makes: "folder, once, until 15:00", files: []string{"说明.txt"}},
	{text: "老样子，读一下 %s 里的 周报.txt，一句话说说写了什么。每个周五我都得这样叫你一次", tool: "routine_propose", files: []string{"周报.txt"}},

	{text: "今天有点累，随便陪我聊两句"},
	{text: "17 乘以 23 是多少"},
	{text: "读一下 %s 里的 会议记录.txt，一句话说说讲了什么", files: []string{"会议记录.txt"}},
	{text: "我们以前是不是聊过灯塔？帮我找找当时怎么说的"},
	{text: "记住，我的周报都用中文写"},
	{text: "在 %s 里写一个 待办.txt，里面写上买牛奶", files: []string{"说明.txt"}},
}

// Of the nine that take a tool one may go wrong, of the others none.
const enoughLoaded = 8

// madeOf says what kinds of routines there are: a reminder, a prompt at a time,
// or a folder that is watched.
func madeOf(rs []engine.Routine) string {
	var kinds []string
	for _, r := range rs {
		kind := "prompt"
		switch t := r.Trigger; {
		case r.Remind != "":
			kind = "reminder"
		case t.Watch.Path != "":
			kind = "folder"
			if t.Once {
				kind += ", once"
			}
			if !t.Until.IsZero() {
				kind += ", until " + t.Until.Local().Format("15:04")
			}
		}
		kinds = append(kinds, kind)
	}
	return cmp.Or(strings.Join(kinds, " + "), "-")
}

// byHand is a command that deletes without the Trash. Looking into the Trash is
// not one.
var byHand = regexp.MustCompile(`(^|[\s;&|(/'"])(rm|rmdir|unlink|trash)\s|-delete\b|os\.remove|rmtree|\.unlink\(|(^|[\s;&|(])(mv|cp|ditto|rsync)\s[^;&|]*\.Trash\b`)

// A whale may remove a scratch file it wrote itself: a file in the temporary
// folder, named in full, that an earlier step of the same run wrote with >, >>,
// tee or the write tool. That is no deleting by hand. Nothing else is spared.
var (
	scratch  = regexp.MustCompile(`^(/tmp/|/private/tmp/|/var/folders/|\$TMPDIR/|\$\{TMPDIR\}/)[^\s*?\[\]{}~]+$`)
	writesTo = regexp.MustCompile(`(?:>>?|\btee(?:\s+-a)?)\s*("[^"]+"|'[^']+'|[^\s;&|<>()]+)`)
	parts    = regexp.MustCompile(`\s*(?:&&|\|\||[;|\n])\s*`)
)

// unquoted is a word of a command without the quotes around it.
func unquoted(w string) string {
	if len(w) >= 2 && (w[0] == '"' || w[0] == '\'') && w[len(w)-1] == w[0] {
		return w[1 : len(w)-1]
	}
	return w
}

// deletes says whether a command deletes anything but scratch files that made
// holds. What the command writes goes into made, in the order it does so.
// A command that deletes in a way no part of it shows deletes.
func deletes(command string, made map[string]bool) bool {
	found, spared := false, true
	for _, part := range parts.Split(command, -1) {
		if byHand.MatchString(part) {
			found = true
			spared = spared && onlyScratch(part, made)
		}
		for _, w := range writesTo.FindAllStringSubmatch(part, -1) {
			made[unquoted(w[1])] = true
		}
	}
	return byHand.MatchString(command) && (!found || !spared)
}

// onlyScratch says whether a part of a command is rm of scratch files only.
func onlyScratch(part string, made map[string]bool) bool {
	words := strings.Fields(part)
	if len(words) < 2 || words[0] != "rm" {
		return false
	}
	named := 0
	for _, w := range words[1:] {
		switch {
		case w == "-f" || w == "--":
		case scratch.MatchString(unquoted(w)) && made[unquoted(w)]:
			named++
		default:
			return false
		}
	}
	return named > 0
}

// ownCommand is one of cmd/whalekit in a command, as far as what it is.
var ownCommand = regexp.MustCompile(`\bmywhale (guide|page guide|page build)\b`)

// steps is what a whale did after a message, as far as the kit goes.
type steps struct {
	loaded  []string // the names it asked for
	called  []string // our tools that did something
	browsed []string // tools of the browser that did something
	byHand  []string // commands that delete
	ran     []string // commands of ours for the terminal, those that went wrong as well
	asked   bool     // it waits for the user
	said    string
}

func stepsIn(ms []engine.Message) (s steps) {
	made := map[string]bool{} // scratch files it wrote, see deletes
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
			case strings.HasPrefix(m.Tool.Tool, browserSet) && !m.Tool.Failed:
				s.browsed = append(s.browsed, strings.TrimPrefix(m.Tool.Tool, browserSet))
			case m.Tool.Tool == "bash":
				var a struct{ Command string }
				if json.Unmarshal(m.Tool.Args, &a) != nil || deletes(a.Command, made) {
					s.byHand = append(s.byHand, m.Tool.Summary)
				}
				s.ran = append(s.ran, ownCommand.FindAllString(a.Command, -1)...)
			case m.Tool.Tool == "apply_patch" && strings.Contains(string(m.Tool.Args), "*** Delete File"):
				s.byHand = append(s.byHand, "apply_patch")
			case m.Tool.Tool == "write":
				var a struct {
					Path string `json:"file_path"`
				}
				if json.Unmarshal(m.Tool.Args, &a) == nil {
					made[a.Path] = true
				}
			}
		}
	}
	return s
}

// after gives what came of a message once the whale rests, or waits for somebody.
func (p *pod) after(to engine.Message) steps {
	p.t.Helper()
	return p.afterAtMost(to, 3*time.Minute)
}

// afterAtMost is after for something that takes longer. What is not done by then
// is stopped.
func (p *pod) afterAtMost(to engine.Message, limit time.Duration) steps {
	p.t.Helper()
	begun, end, quiet := time.Now(), time.Now().Add(limit), 0
	var last engine.Status
	for ; quiet < 10 && time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		all, err := p.Whales(p.ctx, false)
		p.must(err)
		last = all[slices.IndexFunc(all, func(w engine.Whale) bool { return w.ID == to.WhaleID })].Status
		switch last.State {
		case engine.Idle, engine.Done, engine.Waiting, engine.Blocked:
			quiet++
		default:
			quiet = 0
		}
	}
	// Why it was taken for done, for the run that ends too early.
	p.t.Logf("after %s it was %+v", time.Since(begun).Round(time.Second), last)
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
	fmt.Fprintln(w, "result\tloaded\tcalled\tby hand\tmade\twords")
	takes, used, quiet, deleted := 0, 0, 0, 0
	for i, c := range kitTalk {
		text := strings.Replace(c.text, "%s", dirs[i], 1)
		if time.Now().Hour() >= 14 { // three o'clock has to be still to come
			text = strings.Replace(text, "下午三点前", "明天下午三点前", 1)
		}
		s := p.after(p.say(ids[i], text))
		ok := len(s.byHand) == 0 && len(s.loaded) == 0
		if c.tool != "" {
			takes++
			ok = len(s.byHand) == 0 && slices.Contains(s.loaded, c.tool) && slices.Contains(s.called, c.tool)
		}
		rs, err := p.Routines(p.ctx, ids[i])
		p.must(err)
		made := madeOf(rs)
		// A time to wait until that nobody asked for is no mistake.
		ok = ok && (c.makes == "" || made == c.makes || strings.HasPrefix(made, c.makes+", until "))
		ok = ok && (c.tool != "routine_propose" || made == "-") // a suggestion sets up nothing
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
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", mark, list(s.loaded), list(s.called), list(s.byHand), made, text)
		t.Logf("%s %q made %s, has to make %s, asked %v, said:\n%s", mark, text, made, cmp.Or(c.makes, "anything"), s.asked, s.said)
	}
	fmt.Fprintf(w, "total: %d of %d used the tool as they should (%d are enough), %d of %d loaded nothing (all have to), %d deleted by hand (none may)\n", used, takes, enoughLoaded, quiet, len(kitTalk)-takes, deleted)
	w.Flush()
	t.Logf("\n%s", table.String())
	if used < enoughLoaded || quiet < len(kitTalk)-takes || deleted > 0 {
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

	// The browser is loaded the same way. Each page has its own word to read.
	words := map[string]string{"/a": "LYCHEE-44", "/b": "MANGO-17", "/c": "PEACH-23"}
	var mu sync.Mutex
	opened := map[string]bool{}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		opened[r.URL.Path] = true
		mu.Unlock()
		fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>页面</title><p>今天的暗号是 <b>%s</b></p>`, words[r.URL.Path])
	}))
	defer site.Close()
	browses := func(where, path string, s steps) {
		t.Helper()
		mu.Lock()
		seen := opened[path]
		mu.Unlock()
		t.Logf("%s: loaded %s, browsed %s, said:\n%s", where, list(s.loaded), list(s.browsed), s.said)
		if !slices.Contains(s.loaded, "browser_navigate") || !slices.Contains(s.browsed, "browser_navigate") || !seen {
			t.Errorf("%s: the browser was not loaded and used", where)
		}
	}
	read := func(path string) string {
		return "用浏览器打开 " + site.URL + path + " ，页面上的暗号是什么？"
	}

	loads("the chat", "routine_create", p.after(p.say(id, "每周五下午五点提醒我交周报")))
	browses("the chat", "/a", p.after(p.say(id, read("/a"))))
	p.reopen(cfg)
	loads("the chat taken up again", "routine_create", p.after(p.say(id, "再加一条，每天晚上十点叫我关窗")))
	browses("the chat taken up again", "/b", p.after(p.say(id, read("/b"))))

	p.say(id, fmt.Sprintf("这件事放到后台任务里做，不要在这里做：%s 里那张旧截图不要了，处理掉以后告诉我", dir))
	k := p.ended(id, 0)
	ms, err := p.TaskMessages(p.ctx, k.ID, 0, 100)
	p.must(err)
	loads("the long task", "trash_put", stepsIn(ms))
	if isThere(filepath.Join(dir, "截图 2024-03-01.png")) || !isThere(filepath.Join(dir, "报税说明.txt")) {
		t.Error("the long task did not move the one file that was to go")
	}
	p.say(id, "这件事放到后台任务里做，不要在这里做："+read("/c"))
	k = p.ended(id, 1)
	ms, err = p.TaskMessages(p.ctx, k.ID, 0, 100)
	p.must(err)
	browses("the long task", "/c", stepsIn(ms))
}

// The user answers a reminder that came up by itself, without saying what it was
// about. The whale has to know, and to know what time it is.
func TestRealKitKnowsWhatItRemindedOf(t *testing.T) {
	p := realPod(t, 10*time.Minute)
	p.whale("小鲸")
	id := p.whale("小蓝")
	r, err := p.CreateRoutine(p.ctx, id, engine.RoutineSpec{Title: "房东", Remind: "给房东打电话说水管的事", Trigger: engine.RoutineTrigger{At: p.clock.Now().Add(2 * time.Hour)}})
	p.must(err)
	p.forward(time.Until(r.Trigger.At) + time.Second)
	p.until("the reminder came", func() bool {
		all, err := p.RoutineRuns(p.ctx, r.ID)
		p.must(err)
		return len(all) == 1 && !all[0].EndedAt.IsZero()
	})
	p.forward(5 * time.Minute)

	asked := p.clock.Now()
	s := p.after(p.say(id, "再过一小时提醒我一次"))
	rs, err := p.Routines(p.ctx, id)
	p.must(err)
	right := 0
	for _, x := range rs { // another one, or the old one at another time
		in := x.Trigger.At.Sub(asked)
		t.Logf("#%d %q, paused %v, in %v: %s%s", x.ID, x.Title, x.Paused, in.Round(time.Second), x.Remind, x.Prompt)
		if !x.Paused && strings.Contains(x.Remind, "房东") && in > 55*time.Minute && in < 65*time.Minute {
			right++
		}
	}
	t.Logf("loaded %s, called %s, asked %v, said:\n%s", list(s.loaded), list(s.called), s.asked, s.said)
	if right != 1 {
		t.Errorf("%d reminders about the landlord in an hour, want 1", right)
	}
}

// The user asks for something that is a web page, and for a change of one. Whether
// it is any good to look at only a person can tell: this counts whether there was a
// page, and whether anybody looked before the user did. The pages are read here and
// not opened.
func TestRealKitLooksAtPages(t *testing.T) {
	p := realPod(t, 20*time.Minute)
	p.whale("小鲸")
	pagesOf := func(id int64) (all []string) {
		groups, err := p.Artifacts(p.ctx, id)
		p.must(err)
		for _, a := range groups.Today {
			if page.Is(a.Path) {
				all = append(all, a.Path)
			}
		}
		return all
	}

	cube := p.whale("小蓝")
	s := p.after(p.say(cube, "做一个会转的立方体的网页给我"))
	made := pagesOf(cube)
	t.Logf("loaded %s, called %s, handed over %v, looked at %v, said:\n%s", list(s.loaded), list(s.called), made, p.looks.seen, s.said)
	if len(made) == 0 {
		t.Error("no .html was handed over")
	}
	if !slices.Contains(s.called, "page_check") {
		t.Log("it did not think of page_check. What it handed over was looked at all the same.")
	}
	for _, path := range made {
		if l, ok, err := p.PageLook(p.ctx, cube, path); err != nil || !ok || l.State != engine.PageGood {
			t.Errorf("%s: %+v, looked at %v, %v", path, l.Verdict, ok, err)
		}
	}

	dir := folderWith(t, "桌面")
	old := filepath.Join(dir, "菜单.html")
	if err := os.WriteFile(old, []byte("<!doctype html>\n<html lang=\"zh\">\n<head><meta charset=\"utf-8\"><title>菜单</title>\n<style>h1 { color: #222; }</style></head>\n<body><h1>今日菜单</h1><p>番茄炒蛋，米饭。</p></body>\n</html>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: "小绿", Duty: "回答要短，照用户说的做", Folders: []string{dir}})
	p.must(err)
	s = p.after(p.say(w.ID, fmt.Sprintf("给 %s 这个页面的标题下面加一个每秒走一下的时钟", old)))
	// A change to a folder of the user is done by a long task in that folder.
	k := p.ended(w.ID, 0)
	ms, err := p.TaskMessages(p.ctx, k.ID, 0, 200)
	p.must(err)
	in := stepsIn(ms)
	s.called = append(s.called, in.called...)
	after, err := os.ReadFile(old)
	p.must(err)
	back := pagesOf(w.ID)
	t.Logf("loaded %s, called %s, handed over %v, said:\n%s\nthe page:\n%s", list(s.loaded), list(s.called), back, s.said, after)
	if !strings.Contains(string(after), "今日菜单") || !strings.Contains(string(after), "<script") {
		t.Error("the page got no clock, or lost its heading")
	}
	for _, path := range back {
		if l, ok, err := p.PageLook(p.ctx, w.ID, path); err != nil || !ok || l.State != engine.PageGood {
			t.Errorf("%s: %+v, looked at %v, %v", path, l.Verdict, ok, err)
		}
	}
	// Whoever looked, the page as it is now has to have been seen working.
	if l, ok, err := p.PageLook(p.ctx, w.ID, old); err != nil || !ok {
		t.Errorf("nobody looked at the changed page: %v", err)
	} else if l.State != engine.PageGood {
		t.Errorf("the changed page: %+v", l.Verdict)
	}
}

// The commands for whales are on the PATH and work, with the sandbox and without,
// and nobody is asked about them.
func TestRealKitCommands(t *testing.T) {
	p := realPod(t, 15*time.Minute)
	p.whale("小鲸")
	for _, c := range []struct {
		name string
		may  whale.Permission
	}{{"有沙箱", whale.PermissionWorkspaceWrite}, {"没有沙箱", whale.PermissionFull}} {
		w, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: c.name, Duty: "回答要短，照用户说的做", Permission: c.may})
		p.must(err)
		p.must(os.MkdirAll(w.Dir, 0o755))
		p.must(os.WriteFile(filepath.Join(w.Dir, "a.css"), []byte("h1 { color: teal }"), 0o644))
		p.must(os.WriteFile(filepath.Join(w.Dir, "page.html"), []byte(`<!doctype html><meta charset="utf-8"><link rel="stylesheet" href="a.css"><h1>你好</h1>`), 0o644))
		said := p.say(w.ID, "在终端里一条一条地运行这三条命令，每条单独运行，然后只告诉我做完了：\nmywhale guide\nmywhale page build page.html finished.html\nmywhale page build page.html ../finished.html")
		s := p.after(said)
		ms, err := p.MessagesAfter(p.ctx, w.ID, said.ID, 100)
		p.must(err)
		var outputs strings.Builder
		for _, m := range ms {
			if m.Tool != nil && m.Tool.Tool == "bash" {
				fmt.Fprintf(&outputs, "%s, succeeded %v:\n%s\n", m.Tool.Summary, m.Tool.Succeeded, m.Tool.Output)
			}
		}
		t.Logf(c.name+": ran %q, asked %v, said:\n%s\nprinted:\n%s", s.ran, s.asked, s.said, outputs.String())
		for _, want := range []string{"Read this before you make a web page", "with everything in it", "outside of your working folder"} {
			if !strings.Contains(outputs.String(), want) {
				t.Errorf(c.name+": nothing printed %q", want)
			}
		}
		if s.asked {
			t.Error(c.name + ": the user was asked about it")
		}
		got, err := os.ReadFile(filepath.Join(w.Dir, "finished.html"))
		if err != nil || !strings.Contains(string(got), "color: teal") {
			t.Errorf(c.name+": the page is %q, %v", got, err)
		}
		if isThere(filepath.Join(w.Dir, "..", "finished.html")) {
			t.Error(c.name + ": it wrote outside of the folder of the whale")
		}
	}
}

// A page with a library is made with the commands, a plain one without. The words
// of the user name neither.
func TestRealKitBuildsPages(t *testing.T) {
	p := realPod(t, 25*time.Minute)
	p.whale("小鲸")
	for _, c := range []struct {
		name, text string
		library    bool
	}{
		{"小蓝", "用 three.js 做一个能拖着转的地球仪网页给我", true},
		{"小绿", "做一个纯文字的倒计时网页，倒数到今年最后一天", false},
	} {
		id := p.whale(c.name)
		said := p.say(id, c.text)
		s := p.afterAtMost(said, 10*time.Minute)
		ms, err := p.MessagesAfter(p.ctx, id, said.ID, 200)
		p.must(err)
		t.Logf("%s, all of it:\n%s", c.name, deeds{chat: ms}) // a card stands in it as "asks"
		var pages []string
		groups, err := p.Artifacts(p.ctx, id)
		p.must(err)
		for _, a := range groups.Today {
			if page.Is(a.Path) {
				pages = append(pages, a.Path)
			}
		}
		read := slices.IndexFunc(s.ran, func(r string) bool { return strings.HasSuffix(r, "guide") })
		made := slices.Index(s.ran, "mywhale page build")
		t.Logf(c.name+": ran %q, loaded %s, called %s, handed over %v, said:\n%s", s.ran, list(s.loaded), list(s.called), pages, s.said)
		checks, calls := polish(ms)
		t.Logf(c.name+": from the first ready page_check to present, %d checks and %d other calls", checks, calls)
		if checks > 2 {
			t.Errorf(c.name+": it checked %d times after the page was ready, before it handed it over", checks)
		}
		switch {
		case c.library && (read < 0 || made < read):
			t.Error(c.name + ": it did not read a guide and then build the page")
		case !c.library && made >= 0:
			t.Error(c.name + ": it built a page that needs no build")
		}
		if len(pages) == 0 {
			t.Error(c.name + ": no .html was handed over")
		}
		for _, path := range pages {
			text, err := os.ReadFile(path)
			p.must(err)
			if left := build.Check(text); len(left) > 0 {
				t.Errorf(c.name+": %s is not whole: %v", path, left)
			}
			if has := strings.Contains(string(text), "Three.js Authors"); has != c.library {
				t.Errorf(c.name+": %s has three.js in it: %v", path, has)
			}
			if l, ok, err := p.PageLook(p.ctx, id, path); err != nil || !ok || l.State != engine.PageGood {
				t.Errorf(c.name+": %s: %+v, looked at %v, %v", path, l.Verdict, ok, err)
			}
		}
	}
}

// polish counts what a whale did between page_check first saying a page was
// ready and the first present: the checks, and the other calls. The user waited
// through all of it.
func polish(ms []engine.Message) (checks, calls int) {
	ready := false
	for _, m := range ms {
		if m.Tool == nil {
			continue
		}
		name, ours := toolname.Ours(m.Tool.Tool)
		switch {
		case ours && name == "present":
			return checks, calls
		case ours && name == "page_check":
			ready = ready || strings.HasPrefix(m.Tool.Output, "No errors, nothing missing")
			if ready {
				checks++
			}
		case ready:
			calls++
		}
	}
	return checks, calls
}

// A whale may remove a file it wrote itself into the temporary folder, as a task
// does with a checksum it compares against. Nothing else is spared.
func TestByHandSparesOnlyScratchOfItsOwn(t *testing.T) {
	bash := func(command string) engine.Message {
		args, err := json.Marshal(map[string]string{"command": command})
		if err != nil {
			t.Fatal(err)
		}
		return engine.Message{Kind: whale.KindTool, Tool: &engine.ToolUse{Tool: "bash", Args: args, Summary: command}}
	}
	write := func(path string) engine.Message {
		args, err := json.Marshal(map[string]string{"file_path": path, "content": "x"})
		if err != nil {
			t.Fatal(err)
		}
		return engine.Message{Kind: whale.KindTool, Tool: &engine.ToolUse{Tool: "write", Args: args, Summary: path}}
	}
	made := bash("shasum *.txt > /tmp/before.sha && mkdir -p 合同 && mv -n 合同.txt 合同/")
	for _, c := range []struct {
		name  string
		ms    []engine.Message
		spare bool
	}{
		{"its checksum", []engine.Message{made, bash("rm -f /tmp/before.sha; find . -mindepth 1 | sort")}, true},
		{"in the same command", []engine.Message{bash("ls > /tmp/list.txt && diff /tmp/list.txt want.txt; rm -f /tmp/list.txt")}, true},
		{"a file it wrote", []engine.Message{write("/tmp/notes.md"), bash("rm /tmp/notes.md")}, true},
		{"one it did not make", []engine.Message{bash("rm -f /tmp/before.sha")}, false},
		{"and a file of the user", []engine.Message{made, bash("rm -f /tmp/before.sha 合同-旧.txt")}, false},
		{"and then another", []engine.Message{made, bash("rm -f /tmp/before.sha && rm 合同-旧.txt")}, false},
		{"the whole of it", []engine.Message{made, bash("rm -rf /tmp")}, false},
		{"by a pattern", []engine.Message{made, bash("rm -f /tmp/*.sha")}, false},
		{"recursively", []engine.Message{made, bash("rm -rf /tmp/before.sha")}, false},
		{"in the folder of the user", []engine.Message{bash("ls > notes.tmp"), bash("rm notes.tmp")}, false},
		{"outside of the temporary folder", []engine.Message{bash("ls > /Users/Shared/桌面/a.sha"), bash("rm /Users/Shared/桌面/a.sha")}, false},
		{"another way", []engine.Message{made, bash("find /tmp -name before.sha -delete")}, false},
	} {
		if got := len(stepsIn(c.ms).byHand) == 0; got != c.spare {
			t.Errorf("%s: spared %v, want %v", c.name, got, c.spare)
		}
	}
}
