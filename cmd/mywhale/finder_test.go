package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/cmd/mywhale/demo"
)

// registry 顶替 pluginkit，记着用户定的。从来不跑真的：那会动这台电脑上的扩展。
// 印出来的样子照 macOS 27.3 上的抄。
type registry struct {
	tag    string // 用户定的，+ 开，- 关，空的没定过
	absent int    // 还要问几次系统才认识它
	deaf   bool   // 请它拨，它答应了却不拨
	down   error  // 根本跑不起来
	asked  []string
	seen   atomic.Int32 // 问过几次
}

func (r *registry) menu() *finderMenu {
	return &finderMenu{run: r.run, pause: func(context.Context, time.Duration) {}}
}

func (r *registry) run(_ context.Context, args ...string) (string, error) {
	if r.down != nil {
		return "", r.down
	}
	switch args[0] {
	case "-m":
		if !slices.Equal(args[1:], []string{"-i", finderID}) {
			return "", fmt.Errorf("asked %q", args)
		}
		defer r.seen.Add(1)
		if r.absent > 0 {
			r.absent--
			return "  (no matches)\n", nil
		}
		return fmt.Sprintf("%1s    %s(0.1.0)\n", r.tag, finderID), nil
	case "-e":
		r.asked = append(r.asked, args[1])
		if !r.deaf {
			r.tag = map[string]string{"use": "+", "ignore": "-"}[args[1]]
		}
		return "", nil
	}
	return "", fmt.Errorf("asked %q", args)
}

func (r *registry) shows(t *testing.T, f *finderMenu, want app.FinderMenu) {
	t.Helper()
	if got, err := f.now(t.Context()); got != want || err != nil && r.down == nil {
		t.Errorf("设置里写成 %+v（%v），应当是 %+v", got, err, want)
	}
}

// 头一次打开时替用户打开它。用户关掉以后，重开多少次应用都不再打开，连系统忘了他关过也一样。
// 用真的数据库，看它记没记住。
func TestTheFinderMenuIsTurnedOnOnlyOnce(t *testing.T) {
	data, sys := folder(filepath.Join(t.TempDir(), "data")), &registry{}
	launch := func() {
		t.Helper()
		p := planned(t, data, demo.New())
		p.finder, p.offer = sys.menu(), true
		sys.seen.Store(0)
		h, _ := moved(t, p)
		until(t, "问过系统", func() bool { return sys.seen.Load() > 0 })
		time.Sleep(200 * time.Millisecond) // 问完以后该做的做完
		if err := h.close(); err != nil {
			t.Fatal(err)
		}
	}
	launch()
	if sys.tag != "+" {
		t.Fatalf("头一次打开以后，系统记着的是 %q", sys.tag)
	}
	for _, tag := range []string{"-", ""} {
		sys.tag, sys.asked = tag, nil
		launch()
		if sys.tag != tag || len(sys.asked) != 0 {
			t.Errorf("用户关掉以后（系统记着 %q），又替他拨了 %q", tag, sys.asked)
		}
	}
}

// 没打开过的（-data 开的、开发版）不替用户定。
func TestTheFinderMenuIsLeftAloneWhenNotOffered(t *testing.T) {
	sys := &registry{}
	p := planned(t, folder(t.TempDir()), demo.New())
	p.finder = sys.menu()
	h, _ := moved(t, p)
	time.Sleep(200 * time.Millisecond)
	if err := h.close(); err != nil || sys.seen.Load() != 0 || len(sys.asked) != 0 {
		t.Errorf("问了 %d 次，拨了 %q（%v）", sys.seen.Load(), sys.asked, err)
	}
}

func TestOfferingTheFinderMenu(t *testing.T) {
	for name, c := range map[string]struct {
		sys     *registry
		notKept error // 记不下来
		asked   []string
		marked  bool
		fails   bool
		shows   app.FinderMenu
	}{
		"没人定过":     {asked: []string{"use"}, marked: true, shows: app.FinderMenu{On: true}},
		"过一会儿才认识":  {sys: &registry{absent: 3}, asked: []string{"use"}, marked: true, shows: app.FinderMenu{On: true}},
		"用户早就关了":   {sys: &registry{tag: "-"}, marked: true},
		"用户早就开了":   {sys: &registry{tag: "+"}, marked: true, shows: app.FinderMenu{On: true}},
		"系统说不清":    {sys: &registry{tag: "?"}, marked: true},
		"系统答应了却没拨": {sys: &registry{deaf: true}, asked: []string{"use"}, marked: true, fails: true, shows: app.FinderMenu{Stuck: true}},
		"系统一直不认识":  {sys: &registry{absent: 1000}, fails: true, shows: app.FinderMenu{Stuck: true}},
		"跑不起来":     {sys: &registry{down: errors.New("no pluginkit")}, fails: true, shows: app.FinderMenu{Stuck: true}},
		"记不下来就不拨":  {notKept: errors.New("the disk is full"), fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			if c.sys == nil {
				c.sys = &registry{}
			}
			f, marked := c.sys.menu(), false
			err := f.offer(t.Context(), func(context.Context, string) (bool, error) {
				marked = c.notKept == nil
				return marked, c.notKept
			})
			if (err != nil) != c.fails || !slices.Equal(c.sys.asked, c.asked) || marked != c.marked {
				t.Errorf("拨了 %q，记下了 %v，%v", c.sys.asked, marked, err)
			}
			c.sys.shows(t, f, c.shows)
		})
	}
}

// 设置里那颗开关：拨没拨成以系统说的为准。没拨成的，用户在系统设置里拨好了，回来就是好的。
func TestTheSwitchSaysWhatTheSystemSays(t *testing.T) {
	sys := &registry{deaf: true}
	f := sys.menu()
	if err := f.set(t.Context(), true); !errors.Is(err, errFinderStays) {
		t.Errorf("没打开，说的是 %v", err)
	}
	sys.shows(t, f, app.FinderMenu{Stuck: true})
	sys.tag = "+" // 用户在系统设置里打开了
	sys.shows(t, f, app.FinderMenu{On: true})
	if err := f.set(t.Context(), false); !errors.Is(err, errFinderStays) {
		t.Errorf("没关掉，说的是 %v", err)
	}
	sys.shows(t, f, app.FinderMenu{On: true, Stuck: true})
	sys.deaf = false
	if err := f.set(t.Context(), false); err != nil || sys.tag != "-" {
		t.Errorf("系统记着 %q，%v", sys.tag, err)
	}
	sys.shows(t, f, app.FinderMenu{})
}

// 扩展是另一个包，它的标识和菜单上的字不从这边来，两边要对得上。
func TestTheAppAndTheFinderMenuAgree(t *testing.T) {
	extract := func(key, file string) string {
		t.Helper()
		out, err := exec.Command("/usr/bin/plutil", "-extract", key, "raw", "-o", "-", filepath.Join("..", "finder", file)).Output()
		if err != nil {
			t.Fatal(key, file, err)
		}
		return strings.TrimSpace(string(out))
	}
	if id := extract("CFBundleIdentifier", "Info.plist"); id != finderID {
		t.Errorf("扩展的标识是 %s，应用去问的是 %s", id, finderID)
	}
	catalogs, err := filepath.Glob("../../locales/*.json")
	if err != nil || len(catalogs) < 2 {
		t.Fatal(catalogs, err)
	}
	for _, c := range catalogs {
		raw, err := os.ReadFile(c)
		if err != nil {
			t.Fatal(err)
		}
		var words map[string]any
		if err := json.Unmarshal(raw, &words); err != nil {
			t.Fatal(err)
		}
		tag := strings.TrimSuffix(filepath.Base(c), ".json")
		if item, says := extract("give", tag+".lproj/Localizable.strings"), words["finderDetail"].(string); !strings.Contains(says, item) {
			t.Errorf("%s：菜单上是「%s」，设置里说的是「%s」", tag, item, says)
		}
	}
}

// 「打开系统设置」靠系统自己的一个入口，看它在不在。不真的打开。
func TestTheSystemHasAPageForTheFinderMenu(t *testing.T) {
	if _, err := finderController(); err != nil {
		t.Error(err)
	}
}
