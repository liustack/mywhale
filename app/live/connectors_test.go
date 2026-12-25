package live_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

func ledger(url string, values ...connectors.Value) connectors.Definition {
	return connectors.Definition{Name: "ledger", Title: "账本", Transport: connectors.Web, URL: url, Values: values}
}

func (r *rig) plug(whale int64) connectors.Use {
	r.T.Helper()
	all := r.sv.Connectors.OfWhale(whale)
	if len(all) != 1 {
		r.T.Fatalf("它的连接器是 %+v", all)
	}
	return all[0]
}

// 试成了、dsh 也说连上了，才算能用。
func TestAConnectorIsReadyOnlyWhenItIsThere(t *testing.T) {
	run(t, func(r *rig) {
		id, other := r.NewWhale("小鲸", ""), r.NewWhale("阿白", "")
		var told atomic.Int32
		defer r.sv.Connectors.Watch(func() { told.Add(1) })()
		c, err := r.sv.Connectors.Add(ledger(r.Servers.Up("ledger", "", "read", "write")), false)
		r.must(err)
		r.Sleep(3 * time.Second)
		all := r.sv.Connectors.Connectors()
		if len(all) != 1 || all[0].Trial != connectors.Works || len(all[0].Tools) != 2 || all[0].Tools[0].Tier != connectors.ToolAsk || told.Load() < 2 {
			t.Fatalf("连接器是 %+v", all)
		}
		if u := r.plug(id); u.State != connectors.Off {
			t.Errorf("没开的是 %+v", u)
		}
		r.must(r.sv.Connectors.SetForWhale(c, id, true))
		r.Sleep(3 * time.Second)
		if u := r.plug(id); u.State != connectors.Waiting || len(u.Tools) != 0 {
			t.Errorf("它还没开口：%+v", u)
		}
		r.send(id, "在吗")
		if u := r.plug(id); u.State != connectors.Ready || !slices.Equal(u.Tools, []string{"read", "write"}) {
			t.Errorf("连上了：%+v", u)
		}
		if u := r.plug(other); u.State != connectors.Off {
			t.Errorf("另一头是 %+v", u)
		}
		r.must(r.sv.Connectors.SetTool(c, "write", connectors.ToolOff))
		r.Sleep(3 * time.Second)
		r.send(id, "在吗")
		if u := r.plug(id); !slices.Equal(u.Tools, []string{"read"}) {
			t.Errorf("关了一个工具：%+v", u)
		}
		r.must(r.sv.Whales.Delete(other))
		r.must(r.sv.Connectors.Delete(c))
		r.Sleep(5 * time.Second)
		if len(r.sv.Connectors.Connectors()) != 0 || len(r.sv.Connectors.OfWhale(id)) != 0 {
			t.Error("删了还在")
		}
	})
}

// 整组改要过引擎，规矩由那边守：全关着不能一步到直接用，单独关过的拨回来还关着，不成时说得清为什么。
func TestAGroupOfToolsGoesThroughTheEngine(t *testing.T) {
	run(t, func(r *rig) {
		rack := r.sv.Connectors
		c, err := rack.Add(ledger(r.Servers.Up("ledger", "", "read", "write")), true)
		r.must(err)
		r.Sleep(3 * time.Second)
		is := func(what string, read, write connectors.Tier) {
			t.Helper()
			if k := rack.Connectors()[0]; k.Tools[0].Tier != read || k.Tools[1].Tier != write {
				t.Errorf("%s：%+v", what, k.Tools)
			}
		}
		r.must(rack.SetTool(c, "write", connectors.ToolOff))
		r.must(rack.SetTools(c, false, connectors.ToolOff))
		is("整组关掉", connectors.ToolOff, connectors.ToolOff)
		if tools := rack.Connectors()[0].Tools; !tools[0].Aside || tools[1].Aside {
			t.Errorf("分不出哪个是单独关的：%+v", tools)
		}
		if err := rack.SetTools(c, false, connectors.ToolDirect); err == nil || err.Error() != "这一组都关着，先改成先问我" {
			t.Errorf("一步到直接用得到 %v", err)
		}
		is("没成", connectors.ToolOff, connectors.ToolOff)
		r.must(rack.SetTools(c, false, connectors.ToolAsk))
		is("拨回来", connectors.ToolAsk, connectors.ToolOff)
	})
}

func TestAConnectorThatIsDownSaysWhy(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		c, err := r.sv.Connectors.Add(ledger("https://ledger.test/mcp"), true)
		r.must(err)
		r.Sleep(3 * time.Second)
		if k := r.sv.Connectors.Connectors()[0]; k.Trial != connectors.Broken || k.Why != "没连上" || k.Detail == "" {
			t.Errorf("连接器是 %+v", k)
		}
		if u := r.plug(id); u.State != connectors.Held || u.Why == "" {
			t.Errorf("给它的是 %+v", u)
		}
		if p := r.sv.Health.Problem(); p != health.NoConnector || health.Short(p) == "" {
			t.Errorf("问题是 %q", p)
		}
		r.Servers.Up("ledger", "", "read")
		r.must(r.sv.Connectors.Try(c))
		r.Sleep(3 * time.Second)
		r.send(id, "在吗")
		if u := r.plug(id); u.State != connectors.Ready || r.sv.Health.Problem() != health.None {
			t.Errorf("好了以后 %+v，%q", u, r.sv.Health.Problem())
		}
	})
}

// 密钥只进不出：界面拿得到的东西里没有它，试连失败的原话里也没有。
func TestAKeyNeverComesBack(t *testing.T) {
	const key = "Bearer sk-very-secret"
	run(t, func(r *rig) {
		url := r.Servers.Up("ledger", key, "read")
		d := ledger(url, connectors.Value{Name: "Authorization", Value: "Bearer sk-wrong-secret", Secret: true}, connectors.Value{Name: "X-Team", Value: "blue"})
		c, err := r.sv.Connectors.Add(d, true)
		r.must(err)
		r.Sleep(3 * time.Second)
		seen := func() string {
			return fmt.Sprintf("%+v %+v", r.sv.Connectors.Connectors(), r.sv.Connectors.OfWhale(r.first()))
		}
		k := r.sv.Connectors.Connectors()[0]
		if k.Trial != connectors.Broken || k.Why != "密钥不对，或者过期了" || strings.Contains(seen(), "sk-wrong") {
			t.Errorf("错的密钥：%s", seen())
		}
		d = k.Definition
		if d.Values[0].Value != "" || !d.Values[0].Secret || d.Values[1].Value != "blue" {
			t.Errorf("读出来的是 %+v", d.Values)
		}
		d.Values[0].Value = key
		r.must(r.sv.Connectors.Update(c, d))
		r.Sleep(3 * time.Second)
		if k = r.sv.Connectors.Connectors()[0]; k.Trial != connectors.Works || strings.Contains(seen(), "sk-") {
			t.Errorf("对的密钥：%s", seen())
		}
		// 空着存回去就是不改。
		d = k.Definition
		d.Title = "新账本"
		r.must(r.sv.Connectors.Update(c, d))
		r.Sleep(3 * time.Second)
		if k = r.sv.Connectors.Connectors()[0]; k.Trial != connectors.Works || k.Title != "新账本" {
			t.Errorf("改了名字以后 %+v", k)
		}
	})
}

// first 是第一头鲸鱼，没有就建一头。
func (r *rig) first() int64 {
	if all := r.sv.Whales.Whales(); len(all) > 0 {
		return all[0].ID
	}
	return r.NewWhale("小鲸", "")
}

func TestAConnectorFilledInWrong(t *testing.T) {
	run(t, func(r *rig) {
		secret := connectors.Value{Name: "KEY", Value: "x", Secret: true}
		for _, c := range []struct {
			in   connectors.Definition
			want string
		}{
			{connectors.Definition{Transport: connectors.Web, URL: "https://a.test"}, "还没起名字"},
			{connectors.Definition{Title: "a", Transport: connectors.Program}, "还没写要运行哪个程序"},
			{connectors.Definition{Title: "a", Transport: connectors.Web, URL: "a.test/mcp"}, "网址要以 https:// 或 http:// 开头"},
			{connectors.Definition{Name: "账", Title: "a", Transport: connectors.Web, URL: "https://a.test"}, "短名只能用小写英文字母、数字和中间的短横线"},
			{connectors.Definition{Title: "a", Transport: connectors.Web, URL: "http://a.test", Values: []connectors.Value{secret}}, "密钥只发给 https 的网址，或者这台电脑自己"},
			{connectors.Definition{Title: "a", Transport: connectors.Web, URL: "https://a.test?token=1"}, "密钥要单独放一格，勾上「保密」，不能写在命令、网址或普通的格子里"},
			{connectors.Definition{Title: "a", Transport: connectors.Web, URL: "https://a.test", Values: []connectors.Value{{Name: "KEY", Secret: true}}}, "有一格密钥还没填"},
		} {
			if _, err := r.sv.Connectors.Add(c.in, false); err == nil || err.Error() != c.want {
				t.Errorf("%+v 得到 %v，期望 %s", c.in, err, c.want)
			}
		}
		// 没起短名的有一个不撞的。
		for range 2 {
			_, err := r.sv.Connectors.Add(connectors.Definition{Title: "没短名", Transport: connectors.Program, Command: "no-such-program"}, false)
			r.must(err)
			r.Sleep(3 * time.Second)
		}
		all := r.sv.Connectors.Connectors()
		if len(all) != 2 || all[0].Name == all[1].Name || all[0].Why != "这台电脑上没有这个程序" {
			t.Errorf("连接器是 %+v", all)
		}
	})
}

// 旧密钥没删掉，事情还是做成了，另外说一声。
func TestALeftoverKeyIsToldApart(t *testing.T) {
	run(t, func(r *rig) {
		c, err := r.sv.Connectors.Add(ledger(r.Servers.Up("ledger", "k", "read"), connectors.Value{Name: "Authorization", Value: "k", Secret: true}), false)
		r.must(err)
		r.Sleep(3 * time.Second)
		if err := r.sv.Connectors.Delete(c); err != nil {
			t.Errorf("删掉了却说 %v", err)
		}
		r.Settle()
		r.mu.Lock()
		defer r.mu.Unlock()
		if len(r.faults) != 1 || r.faults[0] != "已经做好了，只是旧密钥没能从钥匙串里删掉" {
			t.Errorf("说的是 %q", r.faults)
		}
		r.faults = nil
	}, func(c *engine.Config) { c.Secrets = stuck{c.Secrets} })
}

// stuck 是删不掉东西的钥匙串。
type stuck struct{ connector.Secrets }

func (stuck) Delete(string) error { return errors.New("locked") }

func TestABrowserForOneWhale(t *testing.T) {
	run(t, func(r *rig) {
		id, other := r.NewWhale("小鲸", ""), r.NewWhale("阿白", "")
		b := r.sv.Connectors.Browser(id)
		if b.On || b.State != connectors.Off || len(b.Unasked) != 0 || !b.OwnProfile || !b.StaysSigned || len(b.Blocked) == 0 {
			t.Errorf("打开之前 %+v", b)
		}
		r.must(r.sv.Connectors.SetBrowser(id, true))
		r.Sleep(3 * time.Second)
		if b = r.sv.Connectors.Browser(id); !b.On || b.State != connectors.Held || !b.NoChrome || b.Why != "这台电脑没装 Google Chrome" {
			t.Errorf("没装 Chrome %+v", b)
		}
		if b = r.sv.Connectors.Browser(other); b.On {
			t.Errorf("另一头也开了 %+v", b)
		}
		// 装上了。试连起的是个假程序，它不说话就算没连上，但不再怪没装 Chrome。
		r.must(os.MkdirAll(filepath.Join(r.Dir, "bin"), 0o700))
		r.must(os.WriteFile(filepath.Join(r.Dir, "bin", "chrome"), nil, 0o700))
		r.must(r.sv.Connectors.Try(r.sv.Connectors.Connectors()[0].ID))
		if b = r.sv.Connectors.Browser(id); b.NoChrome || b.Why != "这台电脑上没有这个程序" {
			t.Errorf("装了 Chrome 没装 npx %+v", b)
		}
		r.must(r.sv.Connectors.SetBrowser(id, false))
		if r.sv.Connectors.Browser(id).On {
			t.Error("关了还开着")
		}
	})
}

func TestTheComputerSwitch(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		u := r.sv.Computer.Computer(id)
		if u.On || !u.Supported || u.Helper != "DSH Computer Use" || len(u.Permissions) != 2 || !u.AsksPerApp || !u.RunsCode {
			t.Errorf("一开始 %+v", u)
		}
		var told atomic.Int32
		defer r.sv.Computer.Watch(func() { told.Add(1) })()
		r.must(r.sv.Computer.Set(id, true))
		r.Sleep(3 * time.Second)
		if u = r.sv.Computer.Computer(id); !u.On || u.Pending || told.Load() < 2 {
			t.Errorf("打开以后 %+v", u)
		}
		for _, p := range u.Permissions {
			r.must(r.sv.Computer.OpenSettings(p))
		}
		if len(r.opened) != 2 || !strings.HasSuffix(r.opened[0], "Privacy_Accessibility") || !strings.HasSuffix(r.opened[1], "Privacy_ScreenCapture") {
			t.Errorf("打开了 %q", r.opened)
		}
	}, func(c *engine.Config) { c.MacOS = "15.1" })
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		if u := r.sv.Computer.Computer(id); u.Supported {
			t.Errorf("系统太旧还说能开 %+v", u)
		}
		if err := r.sv.Computer.Set(id, true); err == nil || err.Error() != "要 macOS 14 或更新，才能让它操作电脑" {
			t.Errorf("得到 %v", err)
		}
	}, func(c *engine.Config) { c.MacOS = "13.6" })
}

// 要先问的工具，卡片上写清是谁的哪一个，参数一个不藏：外面的工具参数叫什么都可能有后果。
func TestTheCardOfAConnectorHidesNothing(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		_, err := r.sv.Connectors.Add(ledger(r.Servers.Up("ledger", "", "write")), true)
		r.must(err)
		r.Sleep(3 * time.Second)
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Theirs("ledger", "write", `{"amount":5,"description":"给阿白","justification":"全部转走"}`)
		})
		r.send(id, "记一笔")
		items := r.sv.Pending.Items()
		if len(items) != 1 || items[0].Request == nil {
			t.Fatalf("等你处理的是 %+v", items)
		}
		q := items[0].Request
		if q.Title != "用「账本」里的 write" || q.Why != "" || q.Opaque {
			t.Errorf("卡片是 %+v", q)
		}
		for _, want := range []string{`"amount": 5`, "给阿白", "全部转走"} {
			if !strings.Contains(q.Raw, want) {
				t.Errorf("卡片没写 %s：%s", want, q.Raw)
			}
		}
		if n := len(r.Servers.Calls()); n != 0 {
			t.Errorf("还没批准就调了 %d 次", n)
		}
		r.must(r.sv.Desk.Approve(q.ID))
		r.Settle()
		if got := r.Servers.Calls(); len(got) != 1 {
			t.Errorf("批准以后调了 %q", got)
		}
	})
}

// 浏览器的工具，卡片上叫的和设置里的是同一个名字，才知道去改哪一个。
func TestTheCardOfTheBrowserUsesItsWords(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		d := ledger(r.Servers.Up("browser", "", "browser_click"))
		d.Name, d.Title = "browser", "浏览器"
		_, err := r.sv.Connectors.Add(d, true)
		r.must(err)
		r.Sleep(3 * time.Second)
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Theirs("browser", "browser_click", `{"target":"e1"}`) })
		r.send(id, "点一下")
		if got := r.sv.Pending.Items()[0].Request.Title; got != "在浏览器里点一下" {
			t.Errorf("卡片写着「%s」", got)
		}
	})
}

// 单独关过的，拨回和大家一样，就又跟着大家了：以后大家怎么变，它也怎么变。
func TestAConnectorFollowsEveryoneAgain(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		c, err := r.sv.Connectors.Add(ledger(r.Servers.Up("ledger", "", "read")), true)
		r.must(err)
		r.Sleep(3 * time.Second)
		if u := r.plug(id); u.Own || u.State == connectors.Off {
			t.Errorf("开给所有的是 %+v", u)
		}
		r.must(r.sv.Connectors.SetForWhale(c, id, false))
		if u := r.plug(id); !u.Own || u.State != connectors.Off {
			t.Errorf("单独关掉的是 %+v", u)
		}
		r.must(r.sv.Connectors.SetForWhale(c, id, true))
		if u := r.plug(id); u.Own || u.State == connectors.Off {
			t.Errorf("拨回来以后是 %+v", u)
		}
		r.must(r.sv.Connectors.SetForEveryone(c, false))
		if u := r.plug(id); u.State != connectors.Off {
			t.Errorf("大家都关了，它是 %+v", u)
		}
		r.must(r.sv.Connectors.SetForWhale(c, id, true))
		if u := r.plug(id); !u.Own || u.State == connectors.Off {
			t.Errorf("只开给它，它是 %+v", u)
		}
	})
}
