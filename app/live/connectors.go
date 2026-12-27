package live

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/liustack/mywhale/app/computer"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

// 连接器，内置的浏览器，和操作电脑的开关。

type rack struct{ l *Live }

func (k rack) Connectors() []connectors.Connector { return k.l.extras.plugs.of(0) }

func (k rack) OfWhale(whaleID int64) []connectors.Use { return k.l.extras.sockets.of(whaleID) }

func (k rack) Watch(fn func()) (stop func()) {
	return together(fn, &k.l.extras.plugs.signal, &k.l.extras.sockets.signal)
}

// broken 是试连失败的原话翻成的一句话。认不出的就说没连上，原话在旁边。
func broken(problem string) (why, detail string) {
	if problem == "" {
		return "", ""
	}
	for _, x := range []struct {
		has string
		why func() string
	}{
		{connector.NoChrome, locales.BrowserNoChrome},
		{connector.NoNode, locales.BrowserNoNode},
		{"no such program", locales.PlugNoProgram},
		{"no answer in", locales.PlugNoAnswer},
		{"the address moved", locales.PlugMoved},
		{"from the keychain", locales.PlugKeychain},
		{"Unauthorized", locales.PlugWrongKey},
		{"Forbidden", locales.PlugNoRight},
	} {
		if strings.Contains(problem, x.has) {
			return x.why(), problem
		}
	}
	return locales.PlugFailed(), problem
}

func plugOf(c engine.Connector) connectors.Connector {
	out := connectors.Connector{
		ID: c.ID, Browser: c.Builtin == "browser", Everyone: c.Everyone, Trial: connectors.Untried, Tried: c.CheckedAt,
		Definition: connectors.Definition{Name: c.Name, Title: c.Title, Transport: connectors.Transport(c.Transport), Command: c.Command, Args: c.Args, URL: c.URL},
	}
	if out.Browser {
		out.Title = locales.SettingsBrowser() // 应用自带的，名字跟着界面走。别的是你起的
	}
	for _, v := range c.Values {
		out.Values = append(out.Values, connectors.Value{Name: v.Name, Value: v.Value, Secret: v.Secret})
	}
	for _, t := range c.Tools {
		out.Tools = append(out.Tools, connectors.Tool{Name: t.Name, Detail: t.Description, ReadOnly: t.ReadOnly, Tier: connectors.Tier(t.Tier), Aside: t.Aside, Alone: t.Alone})
	}
	switch out.Why, out.Detail = broken(c.Problem); {
	case c.Trying:
		out.Trial = connectors.Trying
	case c.Problem != "":
		out.Trial = connectors.Broken
	case c.Ready():
		out.Trial = connectors.Works
	}
	return out
}

func (l *Live) readConnectors(int64) ([]connectors.Connector, error) {
	all, err := l.eng.Connectors(l.ctx)
	out := make([]connectors.Connector, len(all))
	for i, c := range all {
		out[i] = plugOf(c)
	}
	return out, err
}

var plugStates = map[engine.ConnectorState]connectors.State{
	engine.ConnectorOff: connectors.Off, engine.ConnectorUntried: connectors.Held, engine.ConnectorLeftOut: connectors.Held, engine.ConnectorEmpty: connectors.Empty,
	engine.ConnectorWaiting: connectors.Waiting, engine.ConnectorReady: connectors.Ready, engine.ConnectorPartly: connectors.Partly, engine.ConnectorMissed: connectors.Lost,
}

func (l *Live) readSockets(whaleID int64) ([]connectors.Use, error) {
	all, err := l.eng.WhaleConnectors(l.ctx, whaleID)
	if err != nil {
		return nil, gone(err)
	}
	out := make([]connectors.Use, len(all))
	for i, x := range all {
		out[i] = connectors.Use{Connector: x.Connector.ID, Whale: whaleID, Own: x.Own, State: plugStates[x.State], Tools: x.Tools, Missing: x.Missing}
		out[i].Why, out[i].Detail = broken(x.Reason)
	}
	return out, nil
}

// checkPlug 先说清最常见的几种没填好。别的由引擎拦。
func checkPlug(d connectors.Definition) error {
	switch u, err := url.Parse(strings.TrimSpace(d.URL)); {
	case strings.TrimSpace(d.Title) == "":
		return &saying{locales.ErrorWhaleNameless}
	case !shortName.MatchString(strings.TrimSpace(d.Name)):
		return errShortName
	case d.Transport == connectors.Program && strings.TrimSpace(d.Command) == "":
		return &saying{locales.ErrorProgram}
	case d.Transport == connectors.Web && (err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http"):
		return &saying{locales.ErrorAddress}
	}
	return nil
}

func definitionOf(d connectors.Definition) engine.ConnectorDefinition {
	out := engine.ConnectorDefinition{Name: d.Name, Title: d.Title, Transport: connector.Transport(d.Transport), Command: d.Command, Args: d.Args, URL: d.URL}
	for _, v := range d.Values {
		out.Values = append(out.Values, engine.ConnectorValue{Name: v.Name, Value: v.Value, Secret: v.Secret})
	}
	return out
}

// change 改连接器。旧密钥没删干净不算没做成，另外说一声。
func (k rack) change(f func() error) error {
	err := k.l.using(f)
	if errors.Is(err, connector.ErrSecretLeft) {
		k.l.faults.tell(err)
		return nil
	}
	return err
}

func (k rack) Add(d connectors.Definition, everyone bool) (id int64, err error) {
	if d.Name == "" {
		d.Name = k.freeName()
	}
	if err := checkPlug(d); err != nil {
		return 0, err
	}
	return id, k.change(func() error {
		c, err := k.l.eng.AddConnector(k.l.ctx, engine.NewConnector{Definition: definitionOf(d), Everyone: everyone})
		id = c.ID
		return err
	})
}

// freeName 给没起短名的起一个。
func (k rack) freeName() string {
	all := k.Connectors()
	for i := 1; ; i++ {
		name := fmt.Sprintf("tools-%d", i)
		if !slices.ContainsFunc(all, func(c connectors.Connector) bool { return c.Name == name }) {
			return name
		}
	}
}

func (k rack) Update(id int64, d connectors.Definition) error {
	if err := checkPlug(d); err != nil {
		return err
	}
	return k.change(func() error {
		_, err := k.l.eng.UpdateConnector(k.l.ctx, id, definitionOf(d))
		return err
	})
}

func (k rack) Delete(id int64) error {
	return k.change(func() error { return k.l.eng.DeleteConnector(k.l.ctx, id) })
}

func (k rack) Try(id int64) error {
	return k.change(func() error {
		_, err := k.l.eng.TryConnector(k.l.ctx, id)
		return err
	})
}

func (k rack) SetTool(id int64, tool string, tier connectors.Tier) error {
	return k.change(func() error { return k.l.eng.SetConnectorTool(k.l.ctx, id, tool, engine.ToolTier(tier)) })
}

func (k rack) SetTools(id int64, reads bool, tier connectors.Tier) error {
	return k.change(func() error { return k.l.eng.SetConnectorTools(k.l.ctx, id, reads, engine.ToolTier(tier)) })
}

func (k rack) SetForEveryone(id int64, on bool) error {
	return k.change(func() error { return k.l.eng.SetConnectorForEveryone(k.l.ctx, id, on) })
}

func (k rack) SetForWhale(id, whaleID int64, on bool) error {
	return k.change(func() error {
		c, err := k.l.eng.Connector(k.l.ctx, id)
		switch {
		case err != nil:
			return err
		case c.Everyone == on:
			return k.l.eng.ConnectorFollowsEveryone(k.l.ctx, id, whaleID)
		}
		return k.l.eng.SetConnectorForWhale(k.l.ctx, id, whaleID, on)
	})
}

func (k rack) Follow(id, whaleID int64) error {
	return k.change(func() error { return k.l.eng.ConnectorFollowsEveryone(k.l.ctx, id, whaleID) })
}

func (k rack) SetBrowser(whaleID int64, on bool) error {
	return k.change(func() error {
		_, err := k.l.eng.OpenBrowser(k.l.ctx, whaleID, on)
		return err
	})
}

func (k rack) OldLogins() bool {
	old, err := k.l.eng.OldLogins(k.l.ctx)
	if err != nil {
		k.l.faults.tell(err)
	}
	return old
}

func (k rack) TrashOldLogins() error {
	return k.change(func() error { return k.l.eng.TrashOldLogins(k.l.ctx) })
}

func (k rack) Browser(whaleID int64) connectors.Browser {
	b := connectors.Browser{State: connectors.Off, OwnProfile: true, StaysSigned: true}
	for _, x := range connector.Builtins() {
		if x.Key == "browser" {
			b.Blocked = x.New.Blocked
		}
	}
	all := k.Connectors()
	i := slices.IndexFunc(all, func(c connectors.Connector) bool { return c.Browser })
	if i < 0 {
		return b
	}
	c := all[i]
	b.Trying, b.NoChrome, b.Why = c.Trial == connectors.Trying, strings.Contains(c.Detail, connector.NoChrome), c.Why
	b.Blocked = nil
	for _, t := range c.Tools {
		switch {
		case t.Tier == connectors.ToolOff:
			b.Blocked = append(b.Blocked, t.Name)
		case t.Tier == connectors.ToolDirect && !t.ReadOnly:
			b.Unasked = append(b.Unasked, t.Name)
		}
	}
	for _, u := range k.OfWhale(whaleID) {
		if u.Connector == c.ID {
			b.State, b.On = u.State, u.State != connectors.Off
		}
	}
	return b
}

// 操作电脑。

type control struct{ l *Live }

func (c control) Watch(fn func()) (stop func()) { return c.l.extras.control.watch(fn) }

func (c control) Computer(whaleID int64) computer.Use {
	if u := c.l.extras.control.of(whaleID); len(u) > 0 {
		return u[0]
	}
	return computer.Use{}
}

func (l *Live) readControl(whaleID int64) ([]computer.Use, error) {
	u, err := l.eng.Computer(l.ctx, whaleID)
	if err != nil {
		return nil, gone(err)
	}
	out := computer.Use{
		On: u.On, Pending: u.Pending, Supported: u.Supported, Needs: u.Needs, Helper: strings.TrimSuffix(u.Helper, ".app"), AsksPerApp: u.AsksPerApp, RunsCode: u.RunsCode,
	}
	for _, p := range u.Permissions {
		out.Permissions = append(out.Permissions, computer.Permission(p))
	}
	return []computer.Use{out}, nil
}

func (c control) Set(whaleID int64, on bool) error {
	return c.l.using(func() error { return c.l.eng.SetComputer(c.l.ctx, whaleID, on) })
}

// panes 是系统设置里的那两页。
var panes = map[computer.Permission]string{
	computer.Accessibility:   "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility",
	computer.ScreenRecording: "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture",
}

func (c control) OpenSettings(p computer.Permission) error { return c.l.Open(panes[p]) }
