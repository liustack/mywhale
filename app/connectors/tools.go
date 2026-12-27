package connectors

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// named 是一份自带的工具各叫什么，照排的先后。nil 是别人的，叫什么由对方说。
type named []struct {
	name  string
	title func() string
}

// at 是它排第几，不认得的排在最后。
func (n named) at(name string) int {
	for i, t := range n {
		if t.name == name {
			return i
		}
	}
	return len(n)
}

// title 是一个工具叫什么，不认得的给回原名。
func (n named) title(name string) string {
	if i := n.at(name); i < len(n) {
		return n[i].title()
	}
	return name
}

// quoted 是几个工具，写进一句话里。
func (n named) quoted(names []string) string {
	out := ""
	for i, x := range names {
		one := locales.Quoted(n.title(x))
		if i > 0 {
			one = locales.BrowserToolsJoin(out, one)
		}
		out = one
	}
	return out
}

// names 是它的工具叫什么。
func (c Connector) names() named {
	switch {
	case c.Browser:
		return browserTools
	case c.Diary != "":
		return c.Diary.of().tools
	}
	return nil
}

// browserTools 是内置浏览器的工具叫什么，常用的在前。浏览器的版本是定死的，所以能逐个起名字。
// 别的连接器的工具各家自己定，没法翻。
var browserTools = named{
	{"browser_navigate", locales.BrowserToolNavigate},
	{"browser_click", locales.BrowserToolClick},
	{"browser_type", locales.BrowserToolType},
	{"browser_fill_form", locales.BrowserToolFill},
	{"browser_select_option", locales.BrowserToolSelect},
	{"browser_press_key", locales.BrowserToolKey},
	{"browser_navigate_back", locales.BrowserToolBack},
	{"browser_tabs", locales.BrowserToolTabs},
	{"browser_hover", locales.BrowserToolHover},
	{"browser_drag", locales.BrowserToolDrag},
	{"browser_handle_dialog", locales.BrowserToolDialog},
	{"browser_wait_for", locales.BrowserToolWait},
	{"browser_resize", locales.BrowserToolResize},
	{"browser_emulate_media", locales.BrowserToolMedia},
	{"browser_close", locales.BrowserToolClose},
	{"browser_drop", locales.BrowserToolDrop},
	{"browser_file_upload", locales.BrowserToolUpload},
	{"browser_evaluate", locales.BrowserToolEvaluate},
	{"browser_run_code_unsafe", locales.BrowserToolRun},

	{"browser_snapshot", locales.BrowserToolSnapshot},
	{"browser_take_screenshot", locales.BrowserToolScreenshot},
	{"browser_find", locales.BrowserToolFind},
	{"browser_console_messages", locales.BrowserToolConsole},
	{"browser_network_requests", locales.BrowserToolRequests},
	{"browser_network_request", locales.BrowserToolRequest},
}

// BrowserTool 是内置浏览器的一个工具叫什么。不认得的给回原名。
func BrowserTool(name string) string { return browserTools.title(name) }

// ToolOf 说哪个连接器里的哪个工具：「邮箱里的 send_email」。
func ToolOf(place, tool string) string {
	const later = "\uE001" // 先放工具，连接器的位置占着，谁的名字里都不会有它
	said := kit.Named(func(tool string) string { return locales.StepToolOf(tool, later) }, tool)
	return kit.Named(func(place string) string { return strings.ReplaceAll(said, later, place) }, place)
}

// tools 是它带来的工具：两组各一行一个菜单，能改东西的在前。要一个个定的收在底下。
func (k *Sockets) tools(id int64) {
	c, _ := k.peek(id)
	called := c.names()
	of := func(reads bool) func() []Tool {
		return func() []Tool {
			c, _ := k.find(id)
			out := slices.DeleteFunc(slices.Clone(c.Tools), func(t Tool) bool { return t.ReadOnly != reads })
			if called != nil {
				slices.SortStableFunc(out, func(a, b Tool) int { return called.at(a.Name) - called.at(b.Name) })
			}
			return out
		}
	}
	changes, reads := of(false), of(true)
	some := func(of func() []Tool) func() bool { return func() bool { return len(of()) > 0 } }
	ui.Show(func() bool { return len(changes())+len(reads()) > 0 }, func() {
		detail := ""
		if c.Browser {
			detail = locales.ToolsBrowserDetail()
		}
		kit.Group(locales.ToolsTitle(), detail, func() {
			ui.Show(some(changes), func() { k.gang(id, locales.ToolsChange(), false, false, changes) })
			// 自带的是我们自己核对过的，别家的只看不改是对方说的。
			ui.Show(some(reads), func() { k.gang(id, locales.ToolsRead(), called == nil, true, reads) })
		})
		kit.Unfold(ui.NewSignal(false), locales.ToolsEach(), func() {
			k.each(id, called, locales.ToolsChangeHeading(), changes)
			k.each(id, called, locales.ToolsReadHeading(), reads)
		})
	})
}

// gangLook 是一组工具此刻的样子。
type gangLook struct {
	tier  Tier // 都是这一档，空的是各不相同。单独关掉的不算在里面
	back  bool // 全关着时，有没有能一起拨回来的
	under string
}

// ganged 算一组工具怎么说，claimed 是「只看不改」这话是对方自己说的。单独关掉的、单独打开的都数出来，不能只写那一个大家都是的。
func ganged(all []Tool, claimed bool) gangLook {
	count := map[Tier]int{}
	seen := map[Tier]bool{}
	l := gangLook{tier: ToolOff}
	for _, t := range all {
		count[t.Tier]++
		if t.Tier != ToolOff && !t.Alone {
			seen[t.Tier] = true
		}
		l.back = l.back || t.Aside && !t.Alone
	}
	switch {
	case len(seen) > 1:
		l.tier = ""
	case seen[ToolAsk]:
		l.tier = ToolAsk
	case seen[ToolDirect]:
		l.tier = ToolDirect
	}
	parts := []string{locales.ToolsCount(len(all))}
	for _, x := range []struct {
		tier Tier
		say  func(int) string
	}{{ToolOff, locales.ToolsCountOff}, {ToolAsk, locales.ToolsCountAsk}, {ToolDirect, locales.ToolsCountDirect}} {
		if n := count[x.tier]; n > 0 && x.tier != l.tier {
			parts = append(parts, x.say(n))
		}
	}
	l.under = kit.Say(parts...)
	if l.tier == ToolOff && !l.back {
		l.under = locales.ToolsOneByOne(len(all), l.under)
	}
	if claimed {
		l.under = locales.ToolsClaimed(len(all), l.under)
	}
	return l
}

// tierWord 是一档叫什么。
func tierWord(t Tier) string {
	switch t {
	case ToolOff:
		return locales.ToolOff()
	case ToolAsk:
		return locales.ToolAsk()
	case ToolDirect:
		return locales.ToolAllow()
	}
	return locales.ToolsMixed()
}

// gang 是一组工具的那一行。全关着的时候只能先拨回「先问我」。
func (k *Sockets) gang(id int64, title string, claimed, reads bool, of func() []Tool) {
	look := func() gangLook { return ganged(of(), claimed) }
	kit.Still(theme.RowTall, func() {
		kit.Two(func() { ui.Text(title).Style(theme.Body, theme.OneLine) }, func() {
			ui.Text(func() string { return look().under }).Style(theme.Note, theme.Figures, s.LineHeight(theme.LeadPassage))
		})
		kit.PopUp(title, func() string { return tierWord(look().tier) }, func(m *ui.Menu) {
			now := ui.Untrack(func() gangLook { return look() })
			for _, t := range tiers {
				kit.Pick(m, tierWord(t), now.tier == t, func() {
					kit.Tell(locales.CommonNotChanged(), k.rack.SetTools(id, reads, t))
				}).Disabled(now.tier == ToolOff && (t == ToolDirect || t == ToolAsk && !now.back))
			}
		}).Style(s.AlignSelf(s.Center))
	})
}

// each 把一组里的每个工具各列一行，各定各的。
func (k *Sockets) each(id int64, called named, title string, of func() []Tool) {
	names := func() []string {
		var out []string
		for _, t := range of() {
			out = append(out, t.Name)
		}
		return out
	}
	ui.Show(func() bool { return len(of()) > 0 }, func() {
		kit.Group(title, "", func() {
			ui.For(ui.NewMemoFunc(names, nil), func(name string) string { return name }, func(name string) {
				t := func() Tool {
					all := of()
					if i := slices.IndexFunc(all, func(t Tool) bool { return t.Name == name }); i >= 0 {
						return all[i]
					}
					return Tool{}
				}
				row := func(height float32, title string, words func()) {
					kit.Still(height, func() {
						words()
						tiered(func() Tier { return t().Tier }, title, func(to Tier) error { return k.rack.SetTool(id, name, to) })
					})
				}
				if called != nil {
					title := called.title(name)
					row(theme.Row, title, func() {
						ui.Text(title).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0)).Tooltip(name)
					})
					return
				}
				told(name, ui.Untrack(t).Detail, row)
			})
		})
	})
}

// told 画外接的一个工具：对方的说明在上，名字在下。没给说明就只有名字。
func told(name, detail string, row func(height float32, title string, words func())) {
	detail = strings.TrimSpace(detail)
	title, _, _ := strings.Cut(detail, "\n")
	if title == "" {
		row(theme.Row, name, func() {
			ui.Text(name).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0)).TooltipTruncated()
		})
		return
	}
	row(theme.RowTall, title, func() {
		kit.Two(func() { ui.Text(title).Style(theme.Body, theme.OneLine).Tooltip(detail) }, func() {
			ui.Text(name).Style(theme.Note, theme.OneLine, s.Font(theme.CodeFont)).TooltipTruncated()
		})
	})
}

var tiers = []Tier{ToolOff, ToolAsk, ToolDirect}

// tiered 是一个工具的三档。改不成就弹回原来那一档。
func tiered(get func() Tier, tool string, set func(Tier) error) {
	want := ui.Untrack(get) // 你最后点的，或者数据说的，哪个晚算哪个
	at := ui.NewSignal(slices.Index(tiers, want))
	ui.Watch(get, func(now, _ Tier) {
		want = now
		at.Set(slices.Index(tiers, now))
	})
	ui.Watch(at.Get, func(now, was int) {
		if tiers[now] == want {
			return
		}
		want = tiers[now]
		if err := set(want); err != nil {
			want = tiers[was]
			at.Set(was)
			kit.Tell(locales.CommonNotChanged(), err)
		}
	})
	kit.Segments(at, tool, locales.ToolOff(), locales.ToolAsk(), locales.ToolAllow()).Style(s.MinWidth(theme.Pt(tiersWidth)))
}

// tiersWidth 放得下三段一样宽的「先问我」。别的语言的词更长（英文的 Ask First）就按词撑开。
const tiersWidth = 216
