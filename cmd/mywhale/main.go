// mywhale 的程序入口：一个主窗口，关掉窗口还在，随时按快捷键唤回来。
// 启动的顺序和为什么写在 docs/architecture.md 的「启动顺序」。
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
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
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

	d := &desk{state: o.data.window(), shown: func() {}}
	quit := func() error { return nil }
	var early func() bool // 开窗之前要做的，返回 true 就不开了
	var sv app.Services
	if o.fake != "" {
		world := fake.Calm(time.Now, o.history)
		if o.fake == busy {
			world = fake.New(time.Now, o.history)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		sv = world.Services()
		d.shown = func() { go world.Run(ctx) }
	} else {
		var worker func(work folder) engine.Harness
		if o.harness == "fake" {
			pretend, err := pretender()
			if err != nil {
				return stop(locales.StartFailed(), err)
			}
			worker = func(folder) engine.Harness { return pretend }
		} else {
			if err := os.Setenv("PATH", widerPath(os.Getenv("PATH"))); err != nil {
				return stop(locales.StartFailed(), err)
			}
			if worker, err = newDsh(user); err != nil {
				return stop(locales.StartFailed(), err)
			}
		}
		p := plan{
			data: o.data, shared: o.shared, harness: worker, secrets: o.data.keychain(home),
			log: func(err error) { log.Println(err) }, open: mygo.Shell.OpenExternal, openFile: mygo.Shell.OpenPath, reveal: mygo.Shell.RevealItem,
			again: func() { mygo.App.Relaunch(args...) }, show: banner, awake: &vigil{keep: stayAwake, battery: mygo.Power.IsOnBattery},
			launch: &update.Launch{}, now: time.Now,
		}
		// 开发版、别处的数据和假的 dsh 都不更新，也不去动真数据那边的更新记录。
		if build.Released() && o.data == home {
			if p.launch, err = conf.Begin(); err != nil {
				return stop(locales.StartFailed(), err)
			}
			if p.launch.Exit {
				return 0 // 小帮手马上要换包
			}
			p.updates = &update.Options{Config: conf, Client: &http.Client{Transport: netproxy.Transport()}, Now: time.Now, Quit: mygo.App.Quit}
			p.updates.Build = build
		}
		h, err := open(context.Background(), p)
		if err != nil {
			return failed(p.launch, err)
		}
		sv, quit, d.shown = h.live.Services(), h.close, h.settled
		mygo.Power.OnResume(h.engine.Woke)
		mygo.App.OnLocaleChanged(func(string) { h.reworded() })
		if h.updater != nil {
			early = func() bool { return h.updater.InstallAtLaunch(h.ctx) }
		}
	}

	if err := show(d, sv, o.look, early, quit); err != nil {
		return stop(locales.StartFailed(), err)
	}
	return 0
}

// failed 是开窗之前就出了错。刚更新完的话不用说什么，旧版会自己回来，由它来说。
func failed(launch *update.Launch, err error) int {
	if launch.Updated != "" {
		if undo := launch.Fail(err); undo == nil {
			log.Println(err)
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

// show 开窗，直到退出。quit 在窗口都关了以后叫。
func show(d *desk, sv app.Services, look mygo.ThemeSource, early func() bool, quit func() error) error {
	saved, err := app.Load(d.state)
	if err != nil {
		log.Println("the window's last state cannot be read, starting afresh:", err)
	}
	mygo.Theme.SetSource(look)
	d.sv, d.model = sv, app.NewWindow(sv, saved)
	kit.Region = mygo.App.Region
	mygo.App.SetMenu(d.model.Menu(func(do func()) {
		if d.win != nil {
			d.win.Show()
			d.win.Update(do)
		}
	}))
	mygo.App.OnNotificationClick(func(id string) { // 上次开着时弹的也算
		if at, ok := parseSpot(id); ok {
			d.visit(at)
		}
	})
	mygo.App.OnSecondInstance(func([]string, string) { d.summon() })
	mygo.App.OnActivate(func(visible bool) {
		if !visible {
			d.summon()
		}
	})
	mygo.App.OnWindowAllClosed(func() {}) // 窗口关了，鲸鱼还在干活
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { d.settle(); d.keep() })
	mygo.App.OnQuit(func() {
		if err := quit(); err != nil {
			log.Println("closing:", err)
		}
	})
	mygo.App.WhenReady(func() {
		if early != nil && early() {
			return
		}
		d.open()
	})
	return mygo.App.Run()
}

// options 是这一次怎么开。
type options struct {
	data    folder
	shared  string // 见 plan
	fake    stage
	harness string // dsh 或 fake
	history int
	look    mygo.ThemeSource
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
	look := f.String("theme", "", "light or dark, by default as the system")
	if err := f.Parse(args); err != nil {
		return o, err
	}
	if f.NArg() > 0 {
		return o, fmt.Errorf("unknown argument %q", f.Arg(0))
	}
	o.history = *history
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
