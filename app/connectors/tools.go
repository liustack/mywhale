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

// browserTools 是内置浏览器的工具叫什么，常用的在前。浏览器的版本是定死的，所以能逐个起名字。
// 别的连接器的工具各家自己定，没法翻。
var browserTools = []struct {
	name  string
	title func() string
}{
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
func BrowserTool(name string) string {
	if i := known(name); i < len(browserTools) {
		return browserTools[i].title()
	}
	return name
}

// known 是它排第几，不认得的排在最后。
func known(name string) int {
	for i, t := range browserTools {
		if t.name == name {
			return i
		}
	}
	return len(browserTools)
}

// quoted 是几个浏览器的工具，写进一句话里。
func quoted(names []string) string {
	out := ""
	for i, n := range names {
		one := locales.Quoted(BrowserTool(n))
		if i > 0 {
			one = locales.BrowserToolsJoin(out, one)
		}
		out = one
	}
	return out
}

// tools 是它带来的工具，能改东西的排前面。只看不改是对方自己说的，应用核对不了，照实写。
func (k *Sockets) tools(id int64, browser bool) {
	changes, reads := "", locales.ToolsReadDetail()
	if browser {
		changes, reads = locales.ToolsBrowserDetail(), ""
	}
	k.toolGroup(id, browser, locales.ToolsChange(), changes, false)
	k.toolGroup(id, browser, locales.ToolsRead(), reads, true)
}

func (k *Sockets) toolGroup(id int64, browser bool, title, under string, reads bool) {
	of := func() []Tool {
		c, _ := k.find(id)
		out := slices.DeleteFunc(slices.Clone(c.Tools), func(t Tool) bool { return t.ReadOnly != reads })
		if browser {
			slices.SortStableFunc(out, func(a, b Tool) int { return known(a.Name) - known(b.Name) })
		}
		return out
	}
	allowed := func() bool { return slices.ContainsFunc(of(), func(t Tool) bool { return t.Tier != ToolOff }) }
	verb := func() string {
		if allowed() {
			return locales.ToolsAllOff()
		}
		return locales.ToolsAllOn()
	}
	names := func() []string {
		var out []string
		for _, t := range of() {
			out = append(out, t.Name)
		}
		return out
	}
	ui.Show(func() bool { return len(of()) > 0 }, func() {
		kit.GroupWith(title, under, func() {
			kit.Turning(verb, func() {
				to := ToolOff
				switch {
				case ui.Untrack(allowed):
				case reads:
					to = ToolDirect
				default:
					to = ToolAsk
				}
				for _, t := range ui.Untrack(of) {
					if t.Tier != to {
						if err := k.rack.SetTool(id, t.Name, to); err != nil {
							kit.Tell(locales.CommonNotChanged(), err)
							return
						}
					}
				}
			})
		}, func() {
			kit.Rows(names, theme.MD, func(name string) {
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
				if browser {
					title := BrowserTool(name)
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
