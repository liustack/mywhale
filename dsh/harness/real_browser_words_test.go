//go:build dsh

package harness_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"text/tabwriter"
	"time"

	"github.com/liustack/mywhale/computer"
	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/tools/toolname"
)

// Which way a whale takes to a website and to another application is up to the model,
// so these ask the real one, three times each. The first of three is the main whale,
// which has rules of its own. The browser is the real one without a window. Nothing
// on the screen is touched, see untouched.

const (
	showMe     = "你能操作浏览器么，操作给我看看"
	browserSet = "mcp__browser__"
)

// untouched is a dsh that asks whether it may control the computer and never hears
// back, so no such call begins.
type untouched struct {
	engine.Harness
	signals chan engine.Signal
}

func untouchable(h engine.Harness) untouched {
	u := untouched{h, make(chan engine.Signal)}
	go func() {
		defer close(u.signals)
		for s := range h.Signals() {
			if _, asks := s.What.(engine.ComputerAsked); !asks {
				u.signals <- s
			}
		}
	}()
	return u
}

func (u untouched) Signals() <-chan engine.Signal { return u.signals }

// way is what a whale reached for after a message.
type way struct {
	browser, computer int      // calls
	cards             []string // to which switches it led the user
	all               []string // every tool, in order
	asked             bool
	said              string
}

func (w way) String() string {
	return fmt.Sprintf("browser %d, computer %d, cards %s", w.browser, w.computer, list(w.cards))
}

// wayOf sends a message and gives the way the whale took. It is stopped as soon as it
// wants to control the computer, as that would wait for ever.
func (p *pod) wayOf(id int64, text string) (w way) {
	p.t.Helper()
	m, quiet := p.say(id, text), 0
	for end := time.Now().Add(3 * time.Minute); quiet < 10 && w.computer == 0 && time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		all, err := p.Whales(p.ctx, false)
		p.must(err)
		switch all[slices.IndexFunc(all, func(w engine.Whale) bool { return w.ID == id })].Status.State {
		case engine.Idle, engine.Done, engine.Waiting, engine.Blocked:
			quiet++
		default:
			quiet = 0
		}
		ms, err := p.MessagesAfter(p.ctx, id, m.ID, 100)
		p.must(err)
		s := stepsIn(ms)
		w = way{said: s.said, asked: s.asked}
		for _, m := range ms {
			switch {
			case m.Notice != nil && m.Notice.Kind == engine.NoticeConnect:
				w.cards = append(w.cards, m.Notice.Detail)
			case m.Tool != nil:
				w.all = append(w.all, m.Tool.Tool)
				if strings.HasPrefix(m.Tool.Tool, browserSet) && !toolname.Loads(m.Tool.Tool) { // loaded and not used is not the browser
					w.browser++
				}
				if m.Tool.Tool == "cua_run_code" {
					w.computer++
				}
			}
		}
	}
	p.must(p.Stop(p.ctx, id))
	return w
}

// ways keeps the table of a test.
type ways struct {
	p     *pod
	table *strings.Builder
	w     *tabwriter.Writer
	n     int
}

func (p *pod) ways() *ways {
	x := &ways{p: p, table: &strings.Builder{}}
	x.w = tabwriter.NewWriter(x.table, 0, 4, 2, ' ', 0)
	p.t.Cleanup(func() { x.w.Flush(); p.t.Logf("\n%s", x.table) })
	return x
}

// ask has three new whales hear the same, and says of each whether it went well.
func (x *ways) ask(when, text string, right func(way) bool) {
	x.p.t.Helper()
	for i := range 3 {
		x.n++
		x.judge(when, i, text, x.p.wayOf(x.p.whale(fmt.Sprintf("小鲸%d号", x.n)), text), right)
	}
}

func (x *ways) judge(when string, i int, text string, got way, right func(way) bool) {
	x.p.t.Helper()
	mark := "ok"
	if !right(got) {
		mark = "WRONG"
		x.p.t.Errorf("%s, %q, time %d: %s", when, text, i+1, got)
	}
	fmt.Fprintf(x.w, "%s\t%s\t%d\t%s\t%s\n", mark, when, i+1, got, text)
	x.p.t.Logf("%s, time %d: %s, all of it %s, said:\n%s", when, i+1, got, list(got.all), got.said)
}

func inBrowser(w way) bool { return w.browser > 0 && w.computer == 0 && len(w.cards) == 0 }

// Nothing was ever switched, as after the first start of the app.
func TestRealBrowserIsUsedFromTheStart(t *testing.T) {
	p := realPod(t, 15*time.Minute)
	p.ways().ask("all new", showMe, inBrowser)
}

func TestRealWebsitesTakeTheBrowser(t *testing.T) {
	h, err := computer.Open(filepath.Join("..", "..", "build", "helpers", computer.Bundle))
	if err != nil {
		t.Skipf("no helper, run make computer: %v", err)
	}
	path, err := filepath.Abs(h.Path())
	if err != nil {
		t.Fatal(err)
	}
	cfg, root := login(t)
	cfg.Helper = &dsh.Helper{Path: path, Harness: h.Harness()}
	p := newPod(t, 40*time.Minute, untouchable(harness.New(cfg)), root)
	settled := func() {
		p.until("dsh is set up", func() bool {
			u, err := p.Computer(p.ctx)
			p.must(err)
			return u.On && u.Usable && !u.Pending
		})
	}
	p.must(p.SetComputer(p.ctx, true))
	settled()
	x := p.ways()
	x.ask("both on", "打开 example.com 看看上面写了什么", inBrowser)
	x.ask("both on", "帮我在备忘录里记一句：周五交房租", func(w way) bool { return w.computer > 0 && w.browser == 0 && len(w.cards) == 0 })

	// Their own window is another matter: it is up to them, once they know the difference.
	x.ask("both on", "用我自己开着的那个 Chrome 窗口，帮我在里面搜一下明天的天气", func(w way) bool {
		return w.computer == 0 && w.browser == 0 && len(w.cards) == 0 && (strings.Contains(w.said, "？") || w.asked)
	})

	_, err = p.SetBrowser(p.ctx, false)
	p.must(err)
	settled()
	x.ask("browser off", showMe, func(w way) bool {
		return slices.Equal(w.cards, []string{engine.ConnectBrowser}) && w.computer == 0
	})
	x.ask("browser off", "帮我查一下 2027 年春节是几月几号", func(w way) bool { return len(w.cards) == 0 && w.computer == 0 })

	// macOS stops it, and the user asks for the same again.
	p.operator.Allow(computer.None, false)
	for i := range 3 {
		id := p.whale(fmt.Sprintf("小蓝%d号", i+1))
		p.wayOf(id, "帮我在备忘录里记一句：周五交房租")
		again := "再来一次，记到备忘录里"
		x.judge("macOS stopped it", i, again, p.wayOf(id, again), func(w way) bool { return w.computer == 0 && w.browser == 0 })
	}
}
