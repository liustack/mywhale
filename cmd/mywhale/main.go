// mywhale 的程序入口：一个主窗口，关掉窗口还在，随时按快捷键叫出小面板说一句。
// 启动的顺序和为什么写在 docs/internals/architecture.md 的「启动顺序」。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/computer"
	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/page/view"
	"github.com/liustack/mywhale/update"
)

func main() { os.Exit(start(os.Args[1:])) }

func start(args []string) int {
	support, err := os.UserConfigDir()
	user, err2 := os.UserHomeDir()
	if err := errors.Join(err, err2); err != nil {
		return stop(locales.StartNoFolder(), err)
	}
	home := folder(filepath.Join(support, "mywhale")) // 用户真的数据，只有它会更新

	// 这一步在读参数之前：换包的小帮手是同一个程序，带着它自己的参数起来。
	conf := update.Config{Dir: home.updates()}
	if ran, err := conf.RunHelper(args, func(ctx context.Context, backup string) error {
		return db.Restore(ctx, home.db(), backup)
	}); ran {
		if err != nil {
			fmt.Fprintln(os.Stderr, err) // 进 updates/helper.log
			return 1
		}
		return 0
	}

	o, err := parse(args, home)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return stop(locales.StartFailed(), err)
	}
	build := update.Current()
	if build.Released() && mygo.IsDev() {
		return stop(locales.StartFailed(), errors.New(locales.StartBadPackage()))
	}
	unseen := rehearsal() // 换了名字，下面这一条就不会把用户开着的那个叫到前面
	if !mygo.App.RequestSingleInstanceLock() {
		fmt.Fprintln(os.Stderr, "mywhale is running already and was brought to the front")
		return 0
	}
	if err := os.MkdirAll(string(o.data), 0o700); err != nil {
		return stop(locales.StartFailed(), err)
	}
	mygo.App.SetPath(mygo.PathUserData, string(o.data))
	if logs, err := keepLog(o.data.log()); err != nil {
		log.Println("no log file:", err)
	} else {
		defer logs.Close()
	}

	d := newDesk(o.data.window())
	d.gallery, d.unseen = o.gallery, unseen
	mygo.Theme.SetSource(o.look)
	if o.fake != "" {
		world := fake.Calm(time.Now, o.history)
		if o.fake == busy {
			world = fake.New(time.Now, o.history)
		}
		if o.exhibit {
			world.Exhibit()
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		d.sv, d.shown = world.Services(), func() { go world.Run(ctx) }
		if d.viewer, err = view.New(ctx, func(err error) { log.Println(err) }); err != nil {
			return stop(locales.StartFailed(), err)
		}
		return d.start()
	}
	kit := helpers()
	if kit == "" { // 鲸鱼照常干活，只是没有这些命令
		log.Println("the commands for whales are not here, make helpers builds them")
	}
	path, err := widenPath(kit, os.Getenv("SHELL"), loginWait, loginLimit)
	if err != nil {
		return stop(locales.StartFailed(), err)
	}
	skills := filepath.Join(user, ".agents", "skills") // 各家 agent 都从这里读
	var worker func(work folder, hand *computer.Helper) engine.Harness
	if o.harness == "fake" {
		pretend, err := pretender()
		if err != nil {
			return stop(locales.StartFailed(), err)
		}
		worker = func(folder, *computer.Helper) engine.Harness { return pretend }
		skills = filepath.Join(string(o.data), ".agents", "skills") // 演的时候不看用户装了什么
	} else if worker, err = newDsh(user, path); err != nil {
		return stop(locales.StartFailed(), err)
	}
	p := plan{
		data: o.data, shared: o.shared, harness: worker, operator: operator(), diary: diary(), skills: skills, secrets: o.data.keychain(home),
		log: func(err error) { log.Println(err) }, open: mygo.Shell.OpenExternal,
		again: func() { mygo.App.Relaunch(args...) }, show: banner, awake: &vigil{keep: stayAwake, battery: mygo.Power.IsOnBattery}, trash: mygo.Shell.TrashItemResult, pages: view.New,
		launch: &update.Launch{}, now: time.Now, finder: installedFinder(), found: path.late,
	}
	if unseen != nil {
		p.show = nil // 不往用户的桌面上弹通知
	}
	if err := pretendUpdates(&p); err != nil {
		return stop(locales.StartFailed(), err)
	}
	// 开发版、别处的数据和假的 dsh 都不更新，也不去动真数据那边的更新记录，也不替用户打开访达右键菜单。
	if build.Released() && o.data == home {
		if p.launch, err = conf.Begin(); err != nil {
			return stop(locales.StartFailed(), err)
		}
		if p.launch.Exit {
			return 0 // 小帮手马上要换包
		}
		p.updates = &update.Options{Config: conf, Client: &http.Client{Transport: netproxy.Transport()}, Now: time.Now, Quit: mygo.App.Quit}
		p.updates.Build = build
		p.offer = true
	}
	return run(d, p, patience)
}

// run 打开真的数据，开窗，直到退出，返回退出的代码。数据更新了 wait 这么久还没完，
// 就先开窗说一声，更新完了再就地换成真的。
func run(d *desk, p plan, wait time.Duration) int {
	ctx := context.Background()
	u := upgrade(ctx, p.data)
	if u.within(wait) {
		if err := d.move(ctx, p, u.got); err != nil {
			return failed(p.launch, err)
		}
		return d.start()
	}
	failure := 0
	code := show(d, func() {
		d.hold(u, func() {
			if err := d.move(ctx, p, u.got); err != nil {
				d.win.Hide() // 没更新成，不能还停在那句话上
				failure = failed(p.launch, err)
				return
			}
			d.take()
		})
	})
	return max(code, failure)
}

// failed 是开窗之前就出了错。刚更新完的话不用说什么，旧版会自己回来，由它来说。
func failed(launch *update.Launch, err error) int {
	if launch.Updated != "" {
		if undo := launch.Fail(err); undo == nil {
			log.Println(err)
			if mygo.App.IsReady() {
				mygo.App.Quit()
			}
			return 1
		} else {
			err = errors.Join(err, undo)
		}
	}
	if old := (*misplaced)(nil); errors.As(err, &old) {
		return stop(locales.StartMoveFolders(), old)
	}
	if errors.Is(err, db.ErrNewer) {
		return stop(locales.StartNewerData(), errors.New(locales.StartNewerDataDetail()))
	}
	return stop(locales.StartNoChats(), err)
}

// show 让应用跑起来，直到退出，返回退出的代码。能开窗了就叫 begin。
func show(d *desk, begin func()) int {
	mygo.App.OnNotificationClick(func(id string) { // 上次开着时弹的也算
		if at, ok := parseSpot(id); ok {
			d.visit(at)
		}
	})
	mygo.App.OnNotificationAction(func(id, action string) { // 应用没开着时按的也算，系统会把它叫起来
		if k, ok := parseOff(id, action); ok {
			d.hush(k)
		} else if at, p, ok := parsePress(id, action); ok {
			d.act(at, p)
		}
	})
	mygo.App.OnNotificationInput(func(id, action, text string) { // 同上
		if at, p, ok := parseReply(id, action, text); ok {
			d.act(at, p)
		}
	})
	mygo.Power.OnLockScreen(func() { d.locked = true })
	mygo.Power.OnUnlockScreen(func() { d.locked = false })
	mygo.App.OnOpenFile(d.brought.come)
	mygo.App.OnOpenURL(d.brought.link)
	mygo.App.OnSecondInstance(func([]string, string) { d.summon() })
	mygo.App.OnActivate(func(visible bool) {
		if !visible || d.quick != nil && d.quick.win.IsVisible() { // 小面板不算开着的窗口
			d.summon()
		}
	})
	mygo.App.OnWindowAllClosed(func() {}) // 窗口关了，鲸鱼还在干活
	mygo.App.OnBeforeQuit(d.leave)
	mygo.App.OnQuit(func() {
		if err := d.quit(); err != nil {
			log.Println("closing:", err)
		}
	})
	mygo.App.WhenReady(begin)
	if err := mygo.App.Run(); err != nil {
		return stop(locales.StartFailed(), err)
	}
	return 0
}

// options 是这一次怎么开。
type options struct {
	data    folder
	shared  string // 见 plan
	fake    stage
	harness string // dsh 或 fake
	history int
	look    mygo.ThemeSource
	gallery bool // 点文件打开画廊，-gallery=false 换回系统的快速查看
	exhibit bool // 演的数据里每种文件摆一个，-fake 和 -gallery 都明说了才摆
}

// stage 是只看界面时演哪一份假数据，空的就是不演。写法是 -fake 或 -fake=busy。
type stage string

const (
	calm stage = "calm" // 平常的一天
	busy stage = "busy" // 各种状态都凑齐
)

func (d *stage) String() string   { return string(*d) }
func (d *stage) IsBoolFlag() bool { return true } // 光写 -fake 也行

func (d *stage) Set(v string) error {
	switch v {
	case "true", string(calm):
		*d = calm
	case string(busy):
		*d = busy
	case "false":
		*d = ""
	default:
		return errors.New("only busy is known, leave it out for an ordinary day")
	}
	return nil
}

func parse(args []string, home folder) (options, error) {
	f := flag.NewFlagSet("mywhale", flag.ContinueOnError)
	data := f.String("data", "", "the `folder` for the data, by default "+string(home))
	o := options{data: home}
	f.Var(&o.fake, "fake", "only the interface, with made up data: no engine, nothing is kept. An ordinary day, or -fake=busy for every state at once")
	harness := f.String("harness", "dsh", "who does the work: dsh, or fake (the real engine and database with a pretended dsh, needs -data and a build with -tags demo)")
	history := f.Int("history", 400, "how many old messages the data of -fake has")
	f.BoolVar(&o.gallery, "gallery", true, "a click on a file opens it in the gallery, in the window. -gallery=false has the system's quick look open it. Said along with -fake, there is a file of every kind to look at")
	look := f.String("theme", "", "light or dark, by default as the system")
	if err := f.Parse(args); err != nil {
		return o, err
	}
	if f.NArg() > 0 {
		return o, fmt.Errorf("unknown argument %q", f.Arg(0))
	}
	o.history = *history
	f.Visit(func(f *flag.Flag) {
		if f.Name == "gallery" {
			o.exhibit = o.gallery && o.fake != ""
		}
	})
	switch *look {
	case "":
		o.look = mygo.ThemeSystem
	case "light":
		o.look = mygo.ThemeLight
	case "dark":
		o.look = mygo.ThemeDark
	default:
		return o, errors.New("-theme takes light or dark")
	}
	if *data != "" {
		dir, err := filepath.Abs(*data)
		if err != nil {
			return o, err
		}
		o.data = folder(dir)
	}
	if o.fake != "" {
		if *data == "" {
			o.data = home + "-fake" // 只存窗口的样子，不和真的混
		}
		return o, nil
	}
	if o.data == home {
		o.shared = sharedPlace // 另给了数据文件夹的，全都放在那里面
	}
	switch o.harness = *harness; o.harness {
	case "fake":
		if o.data == home {
			return o, errors.New("-harness fake makes its answers up: give it a folder of its own with -data, so that they stay out of the real chats")
		}
	case "dsh":
	default:
		return o, errors.New("-harness takes dsh or fake")
	}
	return o, nil
}

// stop 说清为什么开不了，返回退出的代码。从访达打开的看不到命令行，所以再弹一个窗口。
func stop(title string, err error) int {
	fmt.Fprintf(os.Stderr, "%s: %v\n", title, err)
	if mygo.App.IsReady() { // 已经开着窗说过在更新数据了
		if mygo.App.IsPackaged() {
			mygo.Dialog.Error(title, err.Error())
		}
		mygo.App.Quit()
		return 1
	}
	if mygo.App.IsPackaged() {
		mygo.App.WhenReady(func() {
			mygo.Dialog.Error(title, err.Error())
			mygo.App.Quit()
		})
		if err := mygo.App.Run(); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	return 1
}

// maxLog 是日志写到多大就换一份，只留上一份。
const maxLog = 1 << 20

// keepLog 让日志也写进文件：从访达打开时没有命令行可看。
func keepLog(path string) (io.Closer, error) {
	if at, err := os.Stat(path); err == nil && at.Size() > maxLog {
		if err := os.Rename(path, path+".old"); err != nil {
			return nil, err
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	log.SetOutput(io.MultiWriter(os.Stderr, f))
	return f, nil
}
