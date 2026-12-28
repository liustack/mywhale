package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	_ "github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/cmd/mywhale/demo"
	"github.com/liustack/mywhale/computer"
	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/theme"
	"github.com/liustack/mywhale/update"
	"github.com/liustack/mywhale/update/updatetest"
)

// 这里的测试用真的时钟、真的本机端口和真的数据库，不联网，不碰用户的数据。

// helps 说小帮手该管哪个文件夹：更新器把测试程序自己当小帮手起。
const helps = "MYWHALE_TEST_UPDATES"

func TestMain(m *testing.M) {
	if mode := os.Getenv(stages); mode != "" {
		os.Exit(onStage(mode))
	}
	conf := update.Config{Dir: os.Getenv(helps), SameSigner: updatetest.Untouched, Open: func(string) error { return nil }}
	if ran, err := conf.RunHelper(os.Args[1:], func(context.Context, string) error { return nil }); ran {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("等不到：%s", what)
}

func planned(t *testing.T, data folder, dsh engine.Harness) plan {
	return plan{
		data: data, harness: func(folder, *computer.Helper) engine.Harness { return dsh }, secrets: &enginetest.Keys{}, launch: &update.Launch{}, now: time.Now,
		log:  func(err error) { t.Logf("引擎说：%v", err) },
		open: func(url string) error { t.Errorf("打开了 %s", url); return nil },
	}
}

// moved 开起来，像窗口已经出来了那样，等到能说话。
func moved(t *testing.T, p plan) (*house, app.Services) {
	t.Helper()
	h, err := open(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	h.settled()
	return h, h.live.Services()
}

// whaleOf 是头一次打开就有的那头。
func whaleOf(t *testing.T, sv app.Services) whales.Whale {
	t.Helper()
	all := sv.Whales.Whales()
	if len(all) != 1 || all[0].Name != "小鲸" || !all[0].Main {
		t.Fatalf("头一次打开，列表里是 %+v", all)
	}
	return all[0]
}

// says 发一句。引擎刚起来那一小会儿不收，等它收。
func says(t *testing.T, sv app.Services, whale int64, text string) {
	t.Helper()
	until(t, "引擎收下"+text, func() bool { return sv.Conversations.Send(whale, chat.Draft{Text: text}) == nil })
}

func texts(sv app.Services, whale int64) string {
	var out []string
	for _, e := range sv.Conversations.Entries(whale, 0, 100) {
		out = append(out, e.Text)
	}
	return strings.Join(out, "\n")
}

// 演示：说一句，批准一件事，关掉再开，都还在。
func TestDemoTalksAsksAndIsKept(t *testing.T) {
	data := folder(filepath.Join(t.TempDir(), "data"))
	h, sv := moved(t, planned(t, data, demo.New()))
	k := whaleOf(t, sv)
	says(t, sv, k.ID, "你好")
	until(t, "请你批准", func() bool { return len(sv.Pending.Items()) == 1 })
	it := sv.Pending.Items()[0]
	if it.Request == nil || it.Request.Title != "写 计划.md" {
		t.Fatalf("请你批准的是 %+v", it)
	}
	if err := sv.Desk.Approve(it.Request.ID); err != nil {
		t.Fatal(err)
	}
	until(t, "说完", func() bool { return strings.Contains(texts(sv, k.ID), "傍晚对一遍") })
	if err := h.close(); err != nil {
		t.Fatalf("没关干净：%v", err)
	}

	h, sv = moved(t, planned(t, data, demo.New()))
	defer h.close()
	if got := texts(sv, k.ID); !strings.Contains(got, "你好") || !strings.Contains(got, "傍晚对一遍") {
		t.Errorf("重开以后只有 %q", got)
	}
}

// 演示：说到「文件」就每一种交一个，画廊每一种都有得看，后台任务也拿两个作证。
func TestDemoHandsOverEveryKindOfFile(t *testing.T) {
	h, sv := moved(t, planned(t, folder(filepath.Join(t.TempDir(), "data")), demo.New()))
	defer h.close()
	k := whaleOf(t, sv)
	says(t, sv, k.ID, "给我看看文件")
	until(t, "交完", func() bool {
		return len(sv.Artifacts.Files(k.ID)) >= 11 && strings.Contains(texts(sv, k.ID), "要花多少")
	})
	seen := map[string]bool{}
	for _, f := range sv.Artifacts.Files(k.ID) {
		seen[filepath.Ext(f.Name)] = true
	}
	for _, ext := range []string{".png", ".heic", ".pdf", ".docx", ".pptx", ".xlsx", ".md", ".txt", ".csv", ".mp4", ".html"} {
		if !seen[ext] {
			t.Errorf("没有交 %s：%v", ext, seen)
		}
	}
	until(t, "后台任务做完", func() bool {
		all := sv.Tasks.Tasks(k.ID)
		return len(all) == 1 && len(all[0].Files()) == 2 && all[0].Evidence[0].Verified
	})
}

// 窗口还没出来就退出，什么都没起，也关得掉。
func TestQuitBeforeTheWindow(t *testing.T) {
	h, err := open(t.Context(), planned(t, folder(t.TempDir()), demo.New()))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.close(); err != nil {
		t.Fatal(err)
	}
}

// 升级数据库之前留一份备份。更新的版本动过的数据库不碰，原样说出来。
func TestDatabaseOfAnotherVersion(t *testing.T) {
	seed := func(t *testing.T, ms []db.Migration) folder {
		data := folder(t.TempDir())
		d, err := db.Open(t.Context(), data.db(), ms...)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.Close(); err != nil {
			t.Fatal(err)
		}
		return data
	}
	backups := func(data folder) int {
		all, _ := os.ReadDir(data.backups())
		return len(all)
	}

	old := seed(t, engine.Migrations[:len(engine.Migrations)-1])
	h, err := open(t.Context(), planned(t, old, demo.New()))
	if err != nil {
		t.Fatal(err)
	}
	h.close()
	if n := backups(old); n != 1 {
		t.Errorf("升级前留了 %d 份备份，应当 1 份", n)
	}

	later := db.Migration{ID: "zz-later/001", Stmts: []string{"CREATE TABLE later (x)"}}
	fresh := seed(t, append(slices.Clone(engine.Migrations), later))
	if _, err := open(t.Context(), planned(t, fresh, demo.New())); !errors.Is(err, db.ErrNewer) {
		t.Errorf("新版的数据库：%v，应当是 ErrNewer", err)
	}
}

// 从菜单里点检查更新，到下载、等鲸鱼说完、退出换包，一路走窗口。
func TestUpdateWaitsForTheWhale(t *testing.T) {
	root := t.TempDir()
	srv := updatetest.NewServer(t)
	srv.Publish(t, "1.1.0", updatetest.Zip(t, updatetest.App(t, filepath.Join(t.TempDir(), "mywhale.app"), updatetest.AppID, "1.1.0", "/usr/bin/true")))
	data := folder(filepath.Join(root, "data"))
	t.Setenv(helps, data.updates())
	conf := update.Config{
		Dir: data.updates(), App: updatetest.App(t, filepath.Join(root, "mywhale.app"), updatetest.AppID, "1.0.0", "/usr/bin/true"),
		Build: update.Build{Version: "1.0.0", Feed: srv.URL + "/feed.json", Keys: srv.Keys()}, SameSigner: updatetest.Untouched,
	}
	dsh := enginetest.NewHarness(t, enginetest.NewDisk(), nil)
	p := planned(t, data, dsh)
	var err error
	if p.launch, err = conf.Begin(); err != nil {
		t.Fatal(err)
	}
	var quits atomic.Int32
	p.updates = &update.Options{Config: conf, Client: srv.Client(), Now: time.Now, OS: "15.2", Quit: func() { quits.Add(1) }}
	h, sv := moved(t, p)
	k := whaleOf(t, sv)
	finish := make(chan struct{})
	dsh.Play(k.ID, func(t *enginetest.Turn) {
		t.Say("说到一半")
		<-finish
	})
	says(t, sv, k.ID, "说很久")

	win := app.NewWindow(sv, app.Saved{})
	w := ui.NewTesterWith(win.View, theme.WindowWidth, theme.WindowHeight, ui.TesterOptions{Now: time.Now()})
	defer w.Close()
	shows := func(what string) {
		t.Helper()
		until(t, "窗口里出现"+what, func() bool { w.Advance(50 * time.Millisecond); return w.HasText(what) })
	}
	press := func(name string) {
		t.Helper()
		var at *ui.Rect
		for _, a := range w.AccessAll() {
			if a.Role == ui.RoleButton && a.Name == name {
				at = &a.Bounds
			}
		}
		if at == nil {
			t.Fatalf("没有「%s」这个按钮：%q", name, w.Texts())
		}
		w.ClickAt(ui.Point{X: at.X + at.W/2, Y: at.Y + at.H/2})
		w.Advance(time.Second)
	}
	shows("说到一半")
	for _, g := range win.Commands() {
		for _, c := range g.Commands {
			if c.ID == "update" {
				c.Do()
			}
		}
	}
	shows("下载好了，重启 MyWhale 就换上")
	shows("1.1.0 的说明")
	shows("现在用的是 1.0.0")
	press("重启更新")
	shows("小鲸正在回话，完了就重启")
	if quits.Load() != 0 {
		t.Fatal("它还在说，应用就要退出了")
	}

	close(finish)
	until(t, "它说完", func() bool { return !sv.Whales.Whales()[0].State.Busy() })
	h.updater.Tick(t.Context())
	if quits.Load() != 1 {
		t.Fatalf("说完了也没重启：%+v", h.updater.Status())
	}
	if err := sv.Conversations.Send(k.ID, chat.Draft{Text: "再说一句"}); err == nil {
		t.Error("正要退出，又收了一句话")
	}
	if err := h.close(); err != nil {
		t.Errorf("没关干净：%v", err)
	}
}

// words 拆开一行参数，%20 是参数里的空格。
func words(line string) []string {
	out := strings.Fields(line)
	for i := range out {
		out[i] = strings.ReplaceAll(out[i], "%20", " ")
	}
	return out
}

func TestParse(t *testing.T) {
	home := folder("/Users/x/Library/Application Support/mywhale")
	for _, c := range []struct {
		args string
		data folder
		says string // 不答应时说的话里有它
	}{
		{"", home, ""},
		{"-harness dsh -data /tmp/a", "/tmp/a", ""},
		{"-data /Users/x/Library/../Library/Application%20Support/mywhale", home, ""},
		{"-harness fake", "", "-data"},
		{"-harness fake -data /tmp/a", "/tmp/a", ""},
		{"-harness other", "", "dsh or fake"},
		{"-fake", home + "-fake", ""},
		{"-fake -data /tmp/a", "/tmp/a", ""},
		{"-fake=busy -data /tmp/a", "/tmp/a", ""},
		{"-fake=loud", "", "busy"},
		{"-fake -theme pink", "", "-theme"},
		{"-fake what", "", "what"},
		{"-fake -gallery", home + "-fake", ""},
		{"-gallery", home, ""},
		{"-gallery -harness fake -data /tmp/a", "/tmp/a", ""},
		{"-gallery=false", home, ""},
		{"-gallery=false -harness fake -data /tmp/a", "/tmp/a", ""},
	} {
		o, err := parse(words(c.args), home)
		switch {
		case c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)):
			t.Errorf("%q：%v，应当说到 %s", c.args, err, c.says)
		case c.says == "" && err != nil:
			t.Errorf("%q：%v", c.args, err)
		case c.says == "" && o.data != c.data:
			t.Errorf("%q 的数据在 %s，应当在 %s", c.args, o.data, c.data)
		case c.says == "" && (o.shared != "") != (c.data == home):
			t.Errorf("%q 的鲸鱼在 %q 下面干活，只有用户真的数据才该挪到外面", c.args, o.shared)
		case c.says == "" && o.gallery == strings.Contains(c.args, "-gallery=false"):
			t.Errorf("%q 用画廊是 %v，只有说了不用才不用", c.args, o.gallery)
		}
	}
}

// 平常的一天里没有那套每种一个的文件，要看得说出来。
func TestTheDemoShowsEveryKindOfFileWhenTold(t *testing.T) {
	for args, want := range map[string]bool{"-fake": false, "-fake=busy": false, "-fake -gallery": true, "-gallery -fake=busy": true, "-fake -gallery=false": false, "-gallery": false, "": false} {
		if o, err := parse(words(args), folder("/Users/x/mywhale")); err != nil || o.exhibit != want {
			t.Errorf("%q 摆出每种文件是 %v，应当是 %v，%v", args, o.exhibit, want, err)
		}
	}
}

// 光写 -fake 演的是平常的一天，要看各种状态得说出来。
func TestTheDemoIsAnOrdinaryDay(t *testing.T) {
	for args, want := range map[string]stage{"": "", "-fake": calm, "-fake=calm": calm, "-fake=busy": busy, "-fake=false": ""} {
		if o, err := parse(words(args), folder("/Users/x/mywhale")); err != nil || o.fake != want {
			t.Errorf("%q 演的是 %q，应当是 %q，%v", args, o.fake, want, err)
		}
	}
}

// 引擎没起来，也要能关干净：数据库合上，协程都回来。
// 密钥按数据库里的行号存。别处的数据用了同一个名字，就会盖掉用户真的那几把。
func TestOnlyTheRealDataHasTheRealKeys(t *testing.T) {
	home := folder("/Users/x/Library/Application Support/mywhale")
	if got := home.keychain(home).Service; got != "mywhale" {
		t.Errorf("真数据的密钥在 %q", got)
	}
	a, b := folder("/tmp/a").keychain(home).Service, folder("/tmp/b").keychain(home).Service
	if a == "mywhale" || a == b {
		t.Errorf("别处的在 %q 和 %q", a, b)
	}
}

func TestAHouseWhoseEngineDidNotStartIsClosed(t *testing.T) {
	p := planned(t, folder(filepath.Join(t.TempDir(), "data")), demo.New())
	h, err := open(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(`DROP TABLE task`); err != nil {
		t.Fatal(err)
	}
	h.settled()
	h.work.Wait()
	done := make(chan error, 1)
	go func() { done <- h.close() }()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("关不掉")
	}
	if _, err := h.engine.Whales(t.Context(), true); err == nil {
		t.Error("数据库还开着")
	}
	if err := h.engine.Start(t.Context()); !errors.Is(err, engine.ErrClosed) {
		t.Errorf("引擎没关：%v", err)
	}
}

// 带来的小程序不在，或者是坏的，别的照常，操作电脑和日历那两页说暂时用不了。
func TestWithoutTheProgramsMacOSAsksAbout(t *testing.T) {
	broken := filepath.Join(t.TempDir(), computer.Bundle)
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{"", broken} {
		data := folder(filepath.Join(t.TempDir(), "data"))
		p := planned(t, data, demo.New())
		p.operator, p.diary = at, at
		h, sv := moved(t, p)
		says(t, sv, whaleOf(t, sv).ID, "你好")
		if u := sv.Computer.Computer(); u.Usable || u.On {
			t.Errorf("小程序在 %q，页上是 %+v", at, u)
		}
		if u := sv.Diaries.Diary(connectors.Calendar); u.Usable || u.On {
			t.Errorf("小程序在 %q，日历那页是 %+v", at, u)
		}
		if err := h.close(); err != nil {
			t.Error(err)
		}
	}
}
