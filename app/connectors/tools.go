package connectors

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// browserTools 是内置浏览器的工具叫什么，常用的在前。浏览器的版本是定死的，所以能逐个起名字。
// 别的连接器的工具各家自己定，没法翻。
var browserTools = []struct{ name, title string }{
	{"browser_navigate", "打开网页"},
	{"browser_click", "点一下"},
	{"browser_type", "打字"},
	{"browser_fill_form", "填表单"},
	{"browser_select_option", "选下拉菜单里的一项"},
	{"browser_press_key", "按一个键"},
	{"browser_navigate_back", "退回上一页"},
	{"browser_tabs", "开关标签页"},
	{"browser_hover", "把鼠标移过去"},
	{"browser_drag", "拖动网页里的东西"},
	{"browser_handle_dialog", "回答网页弹出的框"},
	{"browser_wait_for", "等网页变好"},
	{"browser_resize", "改窗口大小"},
	{"browser_emulate_media", "换成深色或打印的样子"},
	{"browser_close", "关掉网页"},
	{"browser_drop", "把文件拖进网页"},
	{"browser_file_upload", "上传文件"},
	{"browser_evaluate", "在网页里跑代码"},
	{"browser_run_code_unsafe", "在这台电脑上跑代码"},

	{"browser_snapshot", "读网页上的字"},
	{"browser_take_screenshot", "拍下网页"},
	{"browser_find", "在网页里找"},
	{"browser_console_messages", "看网页报的错"},
	{"browser_network_requests", "看网页连了哪里"},
	{"browser_network_request", "看其中一次传了什么"},
}

// BrowserTool 是内置浏览器的一个工具叫什么。不认得的给回原名。
func BrowserTool(name string) string {
	if i := known(name); i < len(browserTools) {
		return browserTools[i].title
	}
	return name
}

// known 是它排第几，不认得的排在最后。
func known(name string) int {
	if i := slices.IndexFunc(browserTools, func(t struct{ name, title string }) bool { return t.name == name }); i >= 0 {
		return i
	}
	return len(browserTools)
}

// quoted 是几个浏览器的工具，写进一句话里。
func quoted(names []string) string {
	var out strings.Builder
	for _, n := range names {
		out.WriteString("「" + BrowserTool(n) + "」")
	}
	return out.String()
}

// tools 是它带来的工具，能改东西的排前面。只看不改是对方自己说的，应用核对不了，照实写。
func (k *Sockets) tools(id int64, browser bool) {
	changes, reads := "", "这是对方自己说的，应用核对不了。"
	if browser {
		changes, reads = "改成直接用，它下单、发帖也不再问你。跑代码和上传文件，一开始就关着。", ""
	}
	k.toolGroup(id, browser, "能改东西的", changes, false)
	k.toolGroup(id, browser, "只看不改的", reads, true)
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
			return "全部关掉"
		}
		return "全部打开"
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
							kit.Tell("没改成", err)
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
			kit.Tell("没改成", err)
		}
	})
	kit.Segments(at, tool, "关", "先问我", "直接用").Style(s.Width(theme.Pt(tiersWidth)))
}

// tiersWidth 放得下三段一样宽的「先问我」。
const tiersWidth = 216
