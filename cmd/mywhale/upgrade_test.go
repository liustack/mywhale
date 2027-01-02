package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/cmd/mywhale/demo"
	"github.com/liustack/mywhale/computer"
	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/update"
	"github.com/liustack/sqlite"
)

// 更新得快就当什么都没有。慢过一会儿才开窗说。没有要更新的，再慢也不说。
func TestOnlyASlowUpdateIsTold(t *testing.T) {
	for name, c := range map[string]struct {
		migrates bool
		takes    time.Duration
		quiet    bool
	}{
		"平常打开":    {false, 20 * time.Millisecond, true},
		"没有要更新的":  {false, 5 * time.Second, true},
		"更新得快":    {true, 900 * time.Millisecond, true},
		"更新得慢":    {true, 6 * time.Second, false},
		"更新得慢又没成": {true, 6 * time.Second, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				broken := errors.New("disk full")
				u := begin(func(tell func(db.Step)) (*sql.DB, db.Upgrade, error) {
					if c.migrates {
						tell(db.Migrating)
					}
					time.Sleep(c.takes)
					return nil, db.Upgrade{}, broken
				})
				if got := u.within(patience); got != c.quiet {
					t.Errorf("等了 %v，不用开窗说 = %v", c.takes, got)
				}
				if <-u.done; u.got.err != broken {
					t.Errorf("出的错成了 %v", u.got.err)
				}
			})
		})
	}
}

// stages 让测试程序当一回真的应用，在一张假的桌面上：没有看得见的窗口。
const stages = "MYWHALE_TEST_STAGE"

// onStage 打开 MYWHALE_TEST_DATA 里的老数据，不等就开窗说在更新，把看到的印出来。
func onStage(mode string) int {
	apptest.Install()
	data := folder(os.Getenv("MYWHALE_TEST_DATA"))
	mygo.App.SetPath(mygo.PathUserData, string(data))
	d := newDesk(data.window())
	d.panels = panelSystem{pressed: func() bool { return false }, apart: func(uintptr) {}} // 假桌面上没有真的窗口
	mygo.App.OnWindowCreated(func(w *mygo.Window) {
		if w.IsPanel() {
			return // 小面板先做好，藏着
		}
		fmt.Println("window, updating:", d.opening != nil && d.model == nil)
		if mode == "quit" {
			mygo.App.Quit()
		}
	})
	p := plan{
		data: data, harness: func(folder, *computer.Helper) engine.Harness { return demo.New() }, secrets: &enginetest.Keys{}, launch: &update.Launch{}, now: time.Now,
		log: func(err error) { fmt.Println("log:", err) }, open: func(string) error { return nil },
	}
	if mode == "off" {
		onOff(d)
		return run(d, p, time.Minute)
	}
	if mode == "quick" {
		onQuick(d)
		return run(d, p, time.Minute)
	}
	if play := map[string]func(*desk, *enginetest.Harness){"press": onPress, "reply": onReply}[mode]; play != nil {
		dsh := demo.New().Harness // 演什么由测试说
		p.harness = func(folder, *computer.Helper) engine.Harness { return dsh }
		play(d, dsh)
		return run(d, p, time.Minute)
	}
	if mode == "link" {
		onLink(d)
		return run(d, p, time.Minute)
	}
	mygo.App.WhenReady(func() {
		go func() {
			for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
				at := make(chan app.Services, 1)
				mygo.App.WhenReady(func() { at <- d.sv })
				// 收下一句话，就是引擎动起来了：真的窗口画出来了它才动。
				if sv := <-at; sv.Whales != nil && sv.Conversations.Send(sv.Whales.Whales()[0].ID, chat.Draft{Text: "在吗"}) == nil {
					fmt.Println("open")
					break
				}
			}
			mygo.App.Quit()
		}()
	})
	code := run(d, p, 0)
	fmt.Println("windows:", len(slices.DeleteFunc(apptest.Windows(), (*mygo.Window).IsPanel)))
	return code
}

// 老数据更新得久：窗口先出来说一声，更新好了还是这个窗口。更新到一半说退出，做完再退。
// 没更新成就退出，数据还是原来的，这时窗口里不能还说在更新。
func TestTheWindowWhileOldDataIsUpdated(t *testing.T) {
	// 老数据停在 first 之前：它和排在它后面的各步都还没做。后面的步子会改它建的表，只能一起留到最后。
	const first = "engine/1-tables"
	at := slices.IndexFunc(engine.Migrations, func(m db.Migration) bool { return m.ID == first })
	old := engine.Migrations[:at]
	all := len(engine.Migrations)
	for mode, want := range map[string]struct {
		out      []string
		code     int
		migrated int
	}{
		"open":   {[]string{"window, updating: true", "open", "windows: 1"}, 0, all},
		"quit":   {[]string{"window, updating: true", "windows: 1"}, 0, all},
		"broken": {[]string{"window, updating: true", "对话打不开", "windows: 1"}, 1, at},
	} {
		t.Run(mode, func(t *testing.T) {
			data := folder(t.TempDir())
			d, err := db.Open(t.Context(), data.db(), old...)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "broken" { // first 要建的表已经有了
				if _, err := d.Exec(`CREATE TABLE engine_trash (id INTEGER)`); err != nil {
					t.Fatal(err)
				}
			}
			d.Close()

			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			c := exec.CommandContext(ctx, os.Args[0])
			c.Env = append(os.Environ(), stages+"="+mode, "MYWHALE_TEST_DATA="+string(data))
			raw, err := c.CombinedOutput()
			out := string(raw)
			if code := c.ProcessState.ExitCode(); code != want.code {
				t.Errorf("退出的代码是 %d，应当是 %d（%v）", code, want.code, err)
			}
			rest := out
			for _, w := range want.out {
				var ok bool
				if _, rest, ok = strings.Cut(rest, w); !ok {
					t.Fatalf("没有按次序看到 %q：\n%s", w, out)
				}
			}
			if mode != "open" && strings.Contains(out, "\nopen\n") {
				t.Errorf("不该打开的打开了：\n%s", out)
			}

			if d, err = sqlite.Open(data.db()); err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			var n int
			if err := d.QueryRow(`SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil || n != want.migrated {
				t.Errorf("数据更新了 %d 步，应当是 %d（%v）", n, want.migrated, err)
			}
		})
	}
}
