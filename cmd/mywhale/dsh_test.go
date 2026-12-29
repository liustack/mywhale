package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/dsh/dshtest"
	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/theme"
)

// 真的 dsh 适配接上来，底下换成说同一套协议的替身。从来不起真的 dsh。

func stand(t *testing.T, l dsh.Launcher, tools bool) (app.Services, *pane) {
	t.Helper()
	return standWith(t, l, tools, nil)
}

// standWith 同 stand，found 见 plan。
func standWith(t *testing.T, l dsh.Launcher, tools bool, found <-chan struct{}) (app.Services, *pane) {
	t.Helper()
	data := folder(filepath.Join(t.TempDir(), "data"))
	// 登录文件的路径指着一个没有的地方：这里谁也不该去开它。
	var real engine.Harness = harness.New(harness.Config{Dir: data.dsh(), CredentialsFile: filepath.Join(t.TempDir(), "login"), Model: model, Launcher: l})
	if tools {
		real = connected{real, t}
	}
	at := &pane{t: t}
	p := planned(t, data, real)
	p.found = found
	p.open = func(url string) error { at.opened = append(at.opened, url); return nil }
	h, sv := moved(t, p)
	win := ui.NewTesterWith(app.NewWindow(sv, app.Saved{}).View, theme.WindowWidth, theme.WindowHeight, ui.TesterOptions{Now: time.Now()})
	t.Cleanup(func() {
		win.Close()
		if err := h.close(); err != nil {
			t.Errorf("没关干净：%v", err)
		}
	})
	at.Tester, at.up = win, h.up
	return sv, at
}

type pane struct {
	*ui.Tester
	t      *testing.T
	opened []string        // 用浏览器打开过的
	up     <-chan struct{} // 引擎起完了就关上
}

// say 在窗口里说一句。引擎正在起的那一小会儿不收，字会留在输入框里，所以等它起完。
func (p *pane) say(text string) {
	p.t.Helper()
	until(p.t, "引擎起完", func() bool {
		select {
		case <-p.up:
			return true
		default:
			return false
		}
	})
	p.Type(text)
	p.Key(0, ui.KeyEnter)
	p.Advance(50 * time.Millisecond)
}

func (p *pane) shows(what string) {
	p.t.Helper()
	end := time.Now().Add(30 * time.Second)
	for !p.HasText(what) {
		if time.Now().After(end) {
			p.t.Fatalf("窗口里等不到「%s」，有的是 %q", what, p.Texts())
		}
		time.Sleep(5 * time.Millisecond)
		p.Advance(50 * time.Millisecond)
	}
}

// connected 替 dsh 做一件替身不做的事：起来以后，每头鲸鱼去列一遍我们的工具。
// 列过了引擎才肯发第一句话。
type connected struct {
	engine.Harness
	t *testing.T
}

func (h connected) Start(ctx context.Context, s engine.Setup) error {
	if err := h.Harness.Start(ctx, s); err != nil {
		return err
	}
	return h.list(ctx, s.Presets...)
}

func (h connected) AddPreset(ctx context.Context, p engine.Preset) error {
	if err := h.Harness.AddPreset(ctx, p); err != nil {
		return err
	}
	return h.list(ctx, p)
}

func (h connected) list(ctx context.Context, all ...engine.Preset) error {
	for _, p := range all {
		for _, url := range []string{p.ToolsURL, p.KitURL} {
			c, err := mcp.NewClient(&mcp.Implementation{Name: "dsh", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{
				Endpoint: url, HTTPClient: &http.Client{Transport: bearer(p.ToolsToken)}, DisableStandaloneSSE: true,
			}, nil)
			if err != nil {
				return err
			}
			h.t.Cleanup(func() { c.Close() })
			if _, err := c.ListTools(ctx, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func TestDshTalksAndAsks(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		turn.Say("我来", "看看。")
		if turn.Approval("bash", `{"command":"git push --tags","description":"推标签"}`, "要用到网络") {
			turn.Say("推好了。")
		}
	})
	sv, win := stand(t, srv, true)
	win.shows("小鲸")
	win.UseScreenReader()
	win.Frame()
	win.say("发版")
	win.shows("我来看看。")
	win.shows("git push --tags")
	// 对话里先看到命令，「需要你的」那份随后才重读，读屏说的也从那里来。
	until(t, "「需要你的」里有这一件", func() bool { return len(sv.Pending.Items()) == 1 })
	var heard string
	until(t, "读屏说完", func() bool {
		win.Advance(50 * time.Millisecond)
		heard += strings.Join(win.Announcements(), "\n") + "\n"
		return strings.Contains(heard, "小鲸，等你批准：") && strings.Contains(heard, "我来看看。")
	})
	r := sv.Pending.Items()[0].Request
	if len(r.Commands) != 1 || r.Commands[0] != "git push --tags" {
		t.Fatalf("要批准的命令是 %q", r.Commands)
	}
	if err := sv.Desk.Approve(r.ID); err != nil {
		t.Fatal(err)
	}
	win.shows("推好了。")
}

// dsh 起来了却连不上我们的工具：话不发出去，窗口里要说，不能一直转圈。
func TestDshWithoutOurTools(t *testing.T) {
	_, win := stand(t, dshtest.New(t), false)
	win.shows("小鲸")
	win.say("在吗")
	win.shows("记忆连不上，你说的话先存着，连上就发")
}

type missing struct{ dsh.Launcher }

func (missing) Version(context.Context, dsh.Config) (string, error) { return "", dsh.ErrNotInstalled }

// dsh 用不了的几种情况，一路说到窗口里，还没有鲸鱼时也一样。
func TestDshTroubleReachesTheWindow(t *testing.T) {
	for _, c := range []struct {
		name  string
		set   func(*dshtest.Server) dsh.Launcher
		want  health.Problem
		shown string
	}{
		{"没装", func(s *dshtest.Server) dsh.Launcher { return missing{s} }, health.Missing, "先装 DeepSeek Harness"},
		{"没登录", func(s *dshtest.Server) dsh.Launcher { s.SignOut(); return s }, health.SignedOut, "在 DeepSeek Harness 里登录"},
		{"版本不认识", func(s *dshtest.Server) dsh.Launcher { s.SetVersion("9.9.9"); return s }, health.Unfamiliar, "还不认识"},
	} {
		t.Run(c.name, func(t *testing.T) {
			sv, win := stand(t, c.set(dshtest.New(t)), false)
			win.shows(c.shown)
			if got := sv.Health.Problem(); got != c.want {
				t.Errorf("问题是 %q，应当是 %q", got, c.want)
			}
		})
	}
}

// 照提示装好以后，点一下再试就起得来，不用重开应用。
func TestDshInstalledMeanwhile(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	apps := t.TempDir()
	srv := dshtest.New(t)
	l := finding{checked{srv}, func() []string { return findDsh([]string{apps}) }, whole}
	sv, win := stand(t, l, false)
	win.shows("先装 DeepSeek Harness")

	at := filepath.Join(apps, "DeepSeek Harness.app/Contents/Resources/runtime/cli/bin/dsh")
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	for range 2 { // 头一次是去下载，回来再试，不再打开网页
		if err := sv.Health.Fix(health.Missing); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"https://www.deepseek.com/harness/"}; !slices.Equal(win.opened, want) {
		t.Errorf("打开了 %q，应当是 %q", win.opened, want)
	}
	until(t, "起来", func() bool { return sv.Health.Problem() == health.None && srv.Starts() == 1 })
	k := whaleOf(t, sv)
	if err := sv.Conversations.Send(k.ID, chat.Draft{Text: "在吗"}); err != nil {
		t.Fatal(err)
	}
}

// whole 是 PATH 早就齐了。
func whole(context.Context) bool { return true }

// checked 在没找到命令时像真的那样说没装。
type checked struct{ dsh.Launcher }

func (l checked) Version(ctx context.Context, c dsh.Config) (string, error) {
	if len(c.Command) == 0 {
		return "", dsh.ErrNotInstalled
	}
	return l.Launcher.Version(ctx, c)
}

func TestFindDsh(t *testing.T) {
	bin, apps := t.TempDir(), t.TempDir()
	inside := filepath.Join(apps, "DeepSeek Harness.app/Contents/Resources/runtime/cli/bin/dsh")
	if err := os.MkdirAll(filepath.Dir(inside), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	want := func(at string) {
		t.Helper()
		if got := strings.Join(findDsh([]string{t.TempDir(), apps}), " "); got != at {
			t.Errorf("找到 %q，应当是 %q", got, at)
		}
	}
	want("")
	if err := os.WriteFile(inside, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	want(inside)
	if err := os.WriteFile(filepath.Join(bin, "dsh"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	want(filepath.Join(bin, "dsh"))

	if got := widerPath("/usr/bin:/usr/local/bin", ""); got != "/usr/bin:/usr/local/bin:/opt/homebrew/bin" {
		t.Errorf("PATH 成了 %s", got)
	}
	// 原来有的在前，登录 shell 的接着，重复的和空的不要。
	if got := widerPath("/usr/bin:/bin", "/a:/usr/bin::/usr/local/bin:/a"); got != "/usr/bin:/bin:/a:/usr/local/bin:/opt/homebrew/bin" {
		t.Errorf("PATH 成了 %s", got)
	}
}
