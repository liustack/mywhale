package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/live"
	"github.com/liustack/mywhale/app/updates"
	"github.com/liustack/mywhale/calendar"
	"github.com/liustack/mywhale/computer"
	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/connector/chrome"
	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/page/view"
	"github.com/liustack/mywhale/release/notes"
	"github.com/liustack/mywhale/update"
)

// folder 是放数据的文件夹，或者鲸鱼干活的文件夹，里面有什么写在 docs/internals/architecture.md。
type folder string

func (f folder) db() string      { return filepath.Join(string(f), "mywhale.db") }
func (f folder) dsh() string     { return filepath.Join(string(f), "dsh") }
func (f folder) backups() string { return filepath.Join(string(f), "backups") }
func (f folder) updates() string { return filepath.Join(string(f), "updates") }

// computer 是操作电脑的那个小程序放的地方。系统的授权跟着它，所以它不跟着应用包换来换去。
func (f folder) computer() string { return filepath.Join(string(f), "computer") }

// calendar 是读写日历的那个小程序放的地方，理由同上。
func (f folder) calendar() string { return filepath.Join(string(f), "calendar") }
func (f folder) window() string   { return filepath.Join(string(f), "window.json") }
func (f folder) log() string      { return filepath.Join(string(f), "mywhale.log") }

// keychain 是这个文件夹的密钥在钥匙串里的名字。密钥按数据库里的行号存，
// 别处的数据用同一个名字就会盖掉用户真的那几把。
func (f folder) keychain(home folder) connector.Keychain {
	if f == home {
		return connector.Keychain{Service: "mywhale"}
	}
	return connector.Keychain{Service: "mywhale " + string(f)}
}

// plan 是搭起一整套要的东西。
type plan struct {
	data   folder
	shared string // 鲸鱼干活的文件夹建在它下面，空的就放在 data 里
	// harness 做出底下干活的那个，它的东西放在 work 里。hand 是操作电脑的那个小程序，没有就是 nil。
	harness func(work folder, hand *computer.Helper) engine.Harness
	// operator 是带来的那个小程序在哪，空的就是没有，操作电脑就用不了。
	operator string
	// diary 是读写日历和提醒事项的那一个，空的就是没有。
	diary string
	// skills 是这台电脑上装着的技能在哪，只读。空的就是不看。
	skills  string
	secrets connector.Secrets // 连接器的密钥放哪
	log     func(error)
	open    func(url string) error
	again   func() // 关掉应用再打开
	// show 弹一条系统通知，awake 不让电脑闲着睡过去。没有就是 nil。
	show  func(ctx context.Context, n mygo.NotificationOptions) error
	awake engine.Awake
	trash func(path string) (landed string, err error) // 移到系统的废纸篓
	// pages 做出打开网页看一眼的那个，quit 一结束它就放手。没有就是 nil，网页都算没看成。
	pages  func(quit context.Context, log func(error)) (*view.Viewer, error)
	launch *update.Launch
	// found 收到一样东西，就是 dsh 找过、起过以后才问到用户的 PATH，见 userPath。没有就是 nil。
	found <-chan struct{}
	// finder 是访达右键菜单里那一项，没打包的应用没有，就是 nil。offer 是头一次打开时替用户打开它。
	finder *finderMenu
	offer  bool
	// updates 是更新器要的，Hold 由这里填。不更新的时候是 nil。
	updates *update.Options
	now     func() time.Time
}

// house 是开着的数据库、引擎、接在上面的界面服务和更新器。
type house struct {
	plan
	db      *sql.DB
	engine  *engine.Engine
	live    *live.Live
	surf    *chrome.Browser // 鲸鱼的浏览器，dsh 重启时留着，关应用时才关
	viewer  *view.Viewer    // 没有 plan.pages 时是 nil
	updater *update.Updater // 不更新时是 nil

	once   sync.Once
	up     chan struct{} // 引擎起完了就关上，起没起来都关
	ctx    context.Context
	cancel context.CancelFunc
	work   sync.WaitGroup
}

// open 搭到能开窗为止：数据库升级好了，现状读进来了，引擎还没动。
func open(ctx context.Context, p plan) (*house, error) {
	u := upgrade(ctx, p.data)
	<-u.done
	return furnish(ctx, p, u.got)
}

// furnish 在打开了的数据库上搭起其余的。没搭成就把数据库也合上。
func furnish(ctx context.Context, p plan, on opened) (*house, error) {
	if on.err != nil {
		return nil, on.err
	}
	h := &house{plan: p, db: on.db, up: make(chan struct{})}
	h.ctx, h.cancel = context.WithCancel(ctx)
	if err := h.build(on.up); err != nil {
		h.cancel()
		return nil, errors.Join(err, h.tear())
	}
	return h, nil
}

// survey is files.Survey in the numbers the engine keeps.
func survey(ctx context.Context, path string) (width, height int, shows bool) {
	shape, shows := files.Survey(ctx, path)
	return int(shape.W), int(shape.H), shows
}

func (h *house) build(up db.Upgrade) error {
	if err := h.launch.KeepBackup(up.Backup); err != nil {
		return err
	}
	work, err := place(h.ctx, h.db, h.data, h.shared)
	if err != nil {
		return err
	}
	hand := h.hand()
	conf := engine.Config{DB: h.db, Harness: h.harness(work, hand), Dir: string(work), Records: string(h.data), Log: h.log, Awake: h.awake, Trash: h.trash, Secrets: h.secrets, Survey: survey, Skills: h.skills}
	if hand != nil { // 一个 nil 的 *computer.Helper 放进去就不是没有了
		conf.Operator = hand
	}
	if book := h.book(); book != nil {
		conf.Calendar = book
	}
	conf.FirstWhale, conf.FirstGoal = locales.OneThingFirstName(), locales.OneThingFirstGoal() // 头一次打开就有一头，名字和目标都有了
	if h.pages != nil {
		v, err := h.pages(h.ctx, h.log)
		if err != nil {
			return err
		}
		conf.Look, h.viewer = v.Look, v
	}
	var tell *herald
	if h.show != nil {
		tell = newHerald(h.show, h.log)
		conf.Notifier = tell
	}
	h.surf = chrome.New(chrome.Config{Dir: filepath.Join(string(work), "connectors", "browser"), Front: toFront})
	conf.Browser = h.surf
	if h.engine, err = engine.New(conf); err != nil {
		return err
	}

	c := live.Config{Engine: h.engine, Now: h.now, Open: h.plan.open, Relaunch: h.again, Updates: updates.None()}
	c.News = updates.News{Undone: h.launch.Undone, Problem: h.launch.Problem, Backups: h.data.backups()}
	if h.updates != nil {
		now := h.updates.Build.Version
		c.News.Version, c.News.Notes, c.News.Updated = now, notes.Of(now), h.launch.Updated != ""
		o := *h.updates
		// 更新器先有，界面服务后有。真要问忙不忙时两边都齐了。
		o.Hold = func() (func(), string) { return h.live.Hold() }
		if h.updater, err = update.New(o); err != nil {
			return err
		}
		c.Updates = h.updater
	}
	if h.live, err = live.New(c); err != nil {
		return err
	}
	if tell != nil {
		go tell.run(h.ctx, h.live.Banner, buttonsOf(h.live), h.live.NoticesBlocked) // 它可能正等着用户答不答应，关的时候不等它
	}
	return nil
}

// hand 把操作电脑的小程序放好。没放成别的照样能用，界面上说操作电脑暂时用不了。
func (h *house) hand() *computer.Helper {
	if h.operator == "" {
		h.log(errors.New("the program that controls the computer is not here, make computer builds it"))
		return nil
	}
	helper, err := computer.Install(h.ctx, h.operator, h.data.computer())
	if err != nil {
		h.log(fmt.Errorf("the program that controls the computer: %w", err))
		return nil
	}
	return helper
}

// book 把读写日历的小程序放好。放好不等于去用：它要等你在连接器里打开，才头一次被叫起来。
func (h *house) book() *calendar.Helper {
	if h.diary == "" {
		h.log(errors.New("the program that reads the calendar is not here, make calendar builds it"))
		return nil
	}
	helper, err := calendar.Install(h.ctx, h.diary, h.data.calendar())
	if err != nil {
		h.log(fmt.Errorf("the program that reads the calendar: %w", err))
		return nil
	}
	return helper
}

// settled 在第一个窗口出来以后叫：新版算是站住了，引擎这才开始动。
// 在那之前出事会退回旧版和旧数据，所以那之前不收用户的话，也不起 dsh。
func (h *house) settled() {
	h.once.Do(func() {
		if err := h.launch.Confirm(); err != nil {
			h.log(fmt.Errorf("finishing the update: %w", err))
		}
		if h.finder != nil && h.offer {
			h.work.Go(func() {
				if err := h.finder.offer(h.ctx, h.engine.FirstTime); err != nil {
					h.log(fmt.Errorf("the item in Finder's menu: %w", err))
				}
			})
		}
		if h.found != nil {
			h.work.Go(func() {
				select {
				case <-h.found: // 现在找得到 dsh 了，鲸鱼也用得上用户装的命令了。鲸鱼都歇下来才重起
					if err := h.engine.TryAgain(h.ctx, engine.NotFound); err != nil {
						h.log(err)
					}
				case <-h.ctx.Done():
				}
			})
		}
		h.work.Go(func() {
			// 它很快，dsh 是它自己另外去起的。
			if err := h.live.Start(h.ctx); err != nil && h.ctx.Err() == nil {
				h.log(err) // 窗口里由 live 说
			}
			close(h.up)
			if h.updater != nil {
				h.updater.Run(h.ctx)
			}
		})
	})
}

// ready 等引擎起完了再做 do，不等它：引擎正在起的那一会儿什么都不收，主线程也不能停在这里。
func (h *house) ready(do func()) {
	h.work.Go(func() {
		select {
		case <-h.up:
			do()
		case <-h.ctx.Done():
			h.log(errors.New("a button of a notification was clicked while quitting, nothing was done"))
		}
	})
}

// reworded 在应用换了一种语言以后叫，不等它：要重读一遍数据库，主线程不能停在这里。
func (h *house) reworded() { h.work.Go(h.live.Reworded) }

// close 关干净：草稿存下，dsh 退出，数据库合上。窗口还没出来就退出不算打不开。
func (h *house) close() error {
	h.cancel()
	h.work.Wait()
	var err error
	h.once.Do(func() { err = h.launch.Confirm() })
	return errors.Join(err, h.tear())
}

func (h *house) tear() error {
	var errs []error
	if h.live != nil {
		h.live.Close()
	}
	if h.engine != nil {
		errs = append(errs, h.engine.Close())
	}
	if h.surf != nil {
		h.surf.Close()
	}
	if h.db != nil {
		errs = append(errs, h.db.Close())
	}
	return errors.Join(errs...)
}
