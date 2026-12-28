package kit

import (
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// 设置、技能、连接器几个窗口，和填表的小窗口用的组件。尺寸照系统的分组表单：行 36 和 52，组圆角 12，
// 组标题 13 半粗，组底下的说明 11。

// Beat 让直接从接口读的地方跟着数据变：读之前 Heed 一下，数据一变就重读。
type Beat struct{ n *ui.Signal[int] }

// NewBeat 做一个，Follow 之前不会动。
func NewBeat() Beat { return Beat{ui.NewSignal(0)} }

// Follow 开始听，视图没了就不再听。
func (b Beat) Follow(watch func(fn func()) (stop func())) {
	c := ui.Current()
	ui.OnCleanup(watch(func() { c.Post(func() { b.n.Set(b.n.Peek() + 1) }) }))
}

// Heed 让正在算的东西跟着数据变。
func (b Beat) Heed() { b.n.Get() }

// Leaf 是一页的内容：能滚的一列组。at 记着滚到哪，从里面退回来还在原处。
func Leaf(at *ui.ScrollState, label string, fn func()) {
	ui.ScrollView().TrackScroll(at).ScrollPadding(func() (float32, float32) { return theme.BarHeight, theme.LG }).Label(label).
		ScrollbarInsets(s.Pad(theme.BarHeight, 0, 0, 0)).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(theme.LG), s.Padding(theme.BarHeight+theme.XS, theme.LG, theme.LG, theme.LG)).Children(fn)
	Edge(func() float32 { return theme.BarHeight }, false).Style(ui.LiveOpacity(func() float32 { return min(max(at.Y()/theme.EdgeFade, 0), 1) }))
}

// Group 是表单和详情页里带标题的一组行，标题是黑粗的 Headline。右栏里的用 Block。title 空着就没有标题。under 是组底下的一句说明，空着就没有。
func Group(title, under string, fn func()) {
	GroupWith(title, under, nil, fn)
}

// GroupWith 同 Group，标题右边还能放一颗文字按钮。
func GroupWith(title, under string, more, fn func()) {
	grouped(title, under, theme.Headline, s.Gap(theme.SM), more, fn)
}

// grouped 是一组的骨架，face 是标题的字样，head 是标题那一行另外的样式。
func grouped(title, under string, face, head s.Attr, more, fn func()) {
	g := ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Shrink(0))
	if title != "" {
		g.Role(ui.RoleGroup).Label(title)
	}
	g.Children(func() {
		if title != "" {
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, theme.MD), s.Align(s.Center), head).Children(func() {
				ui.Text(title).Style(face, theme.OneLine, s.Grow(1), s.MinWidth(0)).Role(ui.RoleHeading)
				if more != nil {
					more()
				}
			})
		}
		Panel(fn)
		if under != "" {
			Caption(under)
		}
	})
}

// Caption 是组底下的一句说明。
func Caption[V ui.StringValue](text V) ui.Element {
	return ui.Text(text).Style(theme.Note, s.LineHeight(theme.LeadPassage), s.Padding(0, theme.MD))
}

// Rows 是设置窗口里一组行，行间一根从 from 起的线。items 里放编号，行里的内容自己跟着数据变，
// 数据一变就重画整行的话，拨到一半的开关会跳。
func Rows[K comparable](items func() []K, from float32, fn func(K)) {
	type row struct {
		k     K
		first bool
	}
	ui.For(ui.NewMemoFunc(func() []row {
		all := items()
		out := make([]row, len(all))
		for i, k := range all {
			out[i] = row{k, i == 0}
		}
		return out
	}, nil), func(r row) K { return r.k }, func(r row) {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			if !r.first {
				Rule(from)
			}
			fn(r.k)
		})
	})
}

// Switch 是拨了就生效的开关。没改成就自己拨回去，把原因说出来。
func Switch(get func() bool, label string, set func(on bool) error) ui.Element {
	on := Mirror(get)
	return Toggle(on, label, func() {
		if err := set(on.Peek()); err != nil {
			on.Set(!on.Peek())
			Tell(locales.CommonNotChanged(), err)
		}
	})
}

// Setting 是设置里的一行：左边名字，底下一句小字，右边一个控件。under 是空的就没有那一句。
func Setting(title string, under func() string, right func()) {
	Still(theme.Row, func() {
		Two(func() { ui.Text(title).Style(theme.Body) }, func() {
			ui.Show(func() bool { return under() != "" }, func() {
				ui.Text(under).Style(theme.Note, theme.Figures, s.LineHeight(theme.LeadPassage))
			})
		})
		ui.Row().Style(s.AlignSelf(s.Center), s.Shrink(0)).Children(right)
	}).Style(TallWhen(func() bool { return under() != "" }))
}

// SwitchRow 是右边放一个开关的 Setting。
func SwitchRow(title, under string, get func() bool, set func(on bool) error) {
	Setting(title, func() string { return under }, func() { Switch(get, title, set) })
}

// Pair 是一项只读的名字和值：名字在左，灰的，wide 宽，值从同一条线起，跟在后面。look 是字号，跟着所在的地方。
// 能改的用 Setting，填表的用 Slot。more 是值后面再跟的一点，一行放不下就换到值底下，没有就是 nil。
func Pair(name, value func() string, look s.Attr, wide float32, more func()) ui.Element {
	return ui.Row().Style(s.Width(s.Fill), s.Gap(theme.SM), s.Align(s.Baseline)).Children(func() {
		ui.Text(name).Style(look, theme.OneLine, s.Width(theme.Pt(wide)), s.Shrink(0), s.TextColor(theme.Secondary))
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Wrap(true), s.GapX(theme.SM), s.Align(s.Baseline)).Children(func() {
			ui.Text(value).Style(look, theme.Figures, s.MaxLines(2), s.MinWidth(0), s.TextColor(theme.Label))
			if more != nil {
				more()
			}
		})
	})
}

// Fact 是打开一样东西之前要知道的一件事：图标、一句话、再说清楚一点。图标和第一行对齐。
func Fact(icon, title, detail string, right func()) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(theme.MD), s.Gap(theme.SM), s.Align(s.Start)).Children(func() {
		ui.Box().Style(s.Width(theme.Pt(theme.LeadBox)), s.Height(theme.Pt(theme.SizeBody*1.25)), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Children(func() {
			Icon(icon, theme.IconRow, theme.Secondary)
		})
		Two(func() { ui.Text(title).Style(theme.Body) }, func() {
			if detail != "" {
				ui.Text(detail).Style(theme.Note, s.LineHeight(theme.LeadPassage))
			}
		})
		if right != nil {
			ui.Row().Style(s.AlignSelf(s.Center), s.Shrink(0)).Children(right)
		}
	})
}

// 一样东西给了鲸鱼，到没到它手上，全应用只有这几种说法。好好的不写字，开关开着就够了。
func NotInForce() string  { return locales.StateNotInForce() }
func Unreachable() string { return locales.StateUnreachable() }

// NextTalk 是给了，还没轮到它换上。
func NextTalk() string { return locales.StateNextTalk() }

// Mark 是一样东西此刻的样子，写在一行右端。
type Mark struct {
	Text string
	Busy bool // 正在做，前面一个转圈
	Done bool // 好了，前面一个勾
	// Why 是再说清楚一点，写在这一行底下。Raw 是对方或系统给的原话，收着，点开才看得到。
	Why, Raw string
	// Fix 是能当场做的下一步，Do 去做。
	Fix string
	Do  func()
}

// Show 画图标和那几个字。
func (m Mark) Show() {
	ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center), s.Shrink(0)).Children(func() {
		if m.Busy {
			Busy(theme.SpinSmall)
		}
		if m.Done {
			Icon(SymApprove, theme.IconNote, theme.Secondary)
		}
		if m.Text != "" {
			ui.Text(m.Text).Style(theme.Note, theme.OneLine, theme.Figures)
		}
	})
}

// Marked 画会变的那一个。只有看得见的变了才重画。
func Marked(m func() Mark) {
	type look struct {
		text       string
		busy, done bool
	}
	ui.DynamicOn(func() look { m := m(); return look{m.Text, m.Busy, m.Done} }, func(l look) { Mark{Text: l.text, Busy: l.busy, Done: l.done}.Show() })
}

// Explained 画会变的那一个的说明，字从 from 起，和它说的那一行的名字对齐。
func Explained(from float32, m func() Mark) {
	type look struct{ why, raw, fix string }
	ui.DynamicOn(func() look { m := m(); return look{m.Why, m.Raw, m.Fix} }, func(l look) {
		Mark{Why: l.why, Raw: l.raw, Fix: l.fix, Do: func() { ui.Untrack(m).Do() }}.more(from)
	})
}

// more 画 Why、Raw 和下一步。都没有就什么都不画。
func (m Mark) more(from float32) {
	if m.Why == "" && m.Raw == "" && m.Fix == "" {
		return
	}
	open := ui.NewSignal(false)
	ui.Column().Style(s.Width(s.Fill), s.Padding(0, theme.MD, theme.MD, 0), s.PaddingLeft(Start(from))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(theme.MD), s.Align(s.Center)).Children(func() {
			ui.Text(m.Why).Style(theme.Note, s.LineHeight(theme.LeadPassage), s.Grow(1), s.MinWidth(0))
			if m.Raw != "" {
				verb := func() string {
					if open.Get() {
						return locales.CommonHideOriginal()
					}
					return locales.CommonSeeOriginal()
				}
				Turning(verb, func() { open.Set(!open.Peek()) }).Expanded(open)
			}
			if m.Fix != "" {
				Button(m.Fix, Plain, m.Do)
			}
		})
		Reveal(open.Get, func() {
			ui.Text(m.Raw).Style(theme.Code, s.TextColor(theme.Secondary), s.PaddingTop(theme.SM)).Selectable()
		})
	})
}

// Turning 是名字会变的文字按钮。
func Turning(label func() string, do func()) ui.Element {
	b := textButton("", do).Label(label)
	b.Children(func() { ui.Text(label).Style(theme.Note, theme.OneLine, s.TextColor(theme.Link)) })
	return b
}

// SearchField 是列表上面的搜索框，和主窗口左栏那个一个样子，在这里直接打字。
func SearchField(value *ui.Signal[string], label string) *ui.TextInputElement {
	f := ui.SearchField(value).Placeholder(label)
	f.Label(label)
	f.Style(s.Height(theme.Pt(theme.HeightLarge)), s.MinHeight(0), s.Radius(theme.RadiusRound), s.Background(theme.Hover), s.BorderWidth(theme.Line), s.BorderColor(s.Transparent),
		theme.Body, s.PlaceholderColor(theme.Secondary), glow())
	f.FocusRing(false)
	return f
}

// Area 是写一段话的框，和 Field 是一家。height 是它多高，再长就在里面滚。
func Area(value *ui.Signal[string], placeholder string, height float32) *ui.TextAreaElement {
	a := ui.TextArea(value).Placeholder(placeholder)
	a.Style(s.Width(s.Fill), s.Height(theme.Pt(height)), s.MinHeight(0), s.Radius(theme.RadiusControl), s.Background(theme.Well), s.BorderWidth(theme.Line), s.BorderColor(theme.Separator),
		s.Padding(theme.RowInset, theme.SM), theme.Body, theme.Passage, s.PlaceholderColor(theme.Secondary), glow())
	a.FocusRing(false)
	return a
}

// glow 是聚焦时那条细边变成强调色。外面不加一圈，系统那圈 3 宽的太粗（用户定）。
func glow() s.Attr {
	return s.Of(ui.Animate(&ui.Transition{Animation: theme.Glow, Colors: true}), s.Focused(s.BorderColor(theme.Halo)))
}

// inplace 是原地改字的样子：字还在原来的地方，字号、行距、颜色都不动，平时和不能改的时候看不出差别。
// 鼠标移上去露一层淡底，键盘在哪一处，哪一处有一圈和别的输入框一样的细边。上下左右各比字宽出 in 和 MD。
func inplace(in float32) s.Attr {
	return s.Of(s.MinHeight(0), s.Radius(theme.RadiusControl), s.Background(s.Transparent), s.BorderWidth(theme.Line), s.BorderColor(s.Transparent), s.PlaceholderColor(theme.Tertiary),
		s.Padding(in-theme.Line, theme.MD-theme.Line), s.Hover(s.Background(theme.Hover)), glow())
}

// Title 是一页的标题原地变成能改的字，name 是读屏念的，空着时也写着它。
func Title(value *ui.Signal[string], name string) *ui.TextInputElement {
	f := ui.TextInput(value).Placeholder(name)
	f.Label(name).FocusRing(false).Style(theme.PageTitle, inplace(theme.Line), s.Grow(1), s.MinWidth(0), s.Height(theme.Pt(theme.HeightRegular)), s.Margin(0, 0, 0, -theme.MD))
	return f
}

// Words 是一页里的一段话原地变成能改的字，写多少占多高，自己不滚，跟着整页走。face 是它平常的字样。
// 只能是一段的（oneline），回车不换行。
func Words(value *ui.Signal[string], name string, face s.Attr, oneline bool) *ui.TextAreaElement {
	a := ui.TextArea(value).Lines(1, math.MaxInt32).Placeholder(name)
	if oneline {
		a.OnTextKey(func(k ui.TextKey) bool { return k.Key == ui.KeyEnter })
	}
	a.Label(name).FocusRing(false).Style(face, inplace(theme.XS), s.Margin(-theme.XS, -theme.MD), s.AlignSelf(s.Stretch))
	return a
}

// Told 是交给鲸鱼一段话的框，和 Area 一个样子，跟着字长高。回车就交，Shift 加回车换行，和对话的输入框一样。
func Told(value *ui.Signal[string], placeholder string, give func()) *ui.TextAreaElement {
	a := ui.TextArea(value).Lines(3, 9).Placeholder(placeholder).OnTextKey(func(k ui.TextKey) bool {
		if k.Key != ui.KeyEnter || k.Mods != 0 {
			return false
		}
		give()
		return true
	})
	a.FocusRing(false).Style(s.Width(s.Fill), s.MinHeight(0), s.Radius(theme.RadiusControl), s.Background(theme.Well), s.BorderWidth(theme.Line), s.BorderColor(theme.Separator),
		s.Padding(theme.RowInset, theme.SM), theme.Body, theme.Passage, s.PlaceholderColor(theme.Secondary), glow())
	return a
}

// Fields 是填表小窗口中间的那几格。窗口矮，装不下就在里面滚，标题和按钮一直看得见。
// submit 是交这张表，停在哪一格按 ⌘Return 都算，没填齐由它自己拦。一行字的格子另外认回车，一段话的格子里回车是换行。
func Fields(panel ui.Element, label string, submit, fn func()) {
	ui.Shortcut(ui.Cmd, ui.KeyEnter, submit)
	at := ui.NewScrollState()
	// 往外让出一圈，聚焦的光晕才不会被切掉。右边让得多一点，滚动条落在那儿，不压着格子。
	ui.Column().Style(s.AlignSelf(s.Stretch), s.MinHeight(0), s.Shrink(1), s.Position(s.Relative), s.Margin(-theme.XS, -theme.MD, -theme.XS, -theme.XS)).Children(func() {
		all := ui.ScrollView().TrackScroll(at).Label(label).ScrollPadding(func() (float32, float32) { return theme.XL, theme.XL }).Style(s.Width(s.Fill), s.MinHeight(0), s.Shrink(1), s.Gap(theme.MD), s.Padding(theme.XS, theme.MD, theme.XS, theme.XS)).Children(fn)
		// 一出来就装不下，或者摊开「更多」以后装不下，滚动条亮一下再淡掉，和系统的一样。平时靠边上淡出去看出还有。
		ui.Watch(func() bool { return at.MaxY() > 0 }, func(over, _ bool) {
			if over {
				all.FlashScrollbars()
			}
		})
		more := func(bottom bool, left func() float32) { // 最外面那圈留白不算还有
			EdgeOn(func() float32 { return 0 }, bottom, func() s.Color { return theme.Raised }, theme.MD).
				Style(ui.LiveOpacity(func() float32 { return min(max((left()-theme.XS)/theme.EdgeFade, 0), 1) }))
		}
		more(false, at.Y)
		more(true, func() float32 { return at.MaxY() - at.Y() })
	})
}

// Slot 是填表小窗口里的一格：名字在左边靠右对齐，要填的在右边。under 是底下的一句说明。
func Slot[V ui.StringValue](name V, under string, fn func()) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(theme.MD), s.Align(s.Start)).Children(func() {
		ui.Row().Style(s.Width(theme.Pt(theme.FormLabel)), s.Height(theme.Pt(theme.HeightRegular)), s.Align(s.Center), s.Justify(s.End), s.Shrink(0)).Children(func() {
			ui.Text(name).Style(theme.Body, theme.OneLine)
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.XS)).Children(func() {
			fn()
			if under != "" {
				ui.Text(under).Style(theme.Note, s.LineHeight(theme.LeadPassage))
			}
		})
	})
}

// Wrong 是填表小窗口里没存成的原因，空着就不出现。
func Wrong(why *ui.Signal[string]) {
	Refused(why).Style(s.PaddingLeft(func() float32 { return theme.FormLabel*theme.Ratio() + theme.MD }))
}

// Refused 是填的东西为什么没收下，写在那一格底下，空着就不占地方。比旁边的说明深一档，
// 不用红字和叹号：你正看着这一格，不用再喊一声。
func Refused(why *ui.Signal[string]) ui.Element {
	return ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Show(func() bool { return why.Get() != "" }, func() {
			ui.Text(why).Style(theme.Note, s.TextColor(theme.Label), s.LineHeight(theme.LeadPassage), s.MinWidth(0)).Role(ui.RoleAlert)
		})
	})
}

// Check 是一个小勾选框，右边带字。
func Check(on *ui.Signal[bool], label string, change func()) ui.Element {
	return ui.CheckboxBase(on).Label(label).OnChange(change).Style(s.Gap(theme.XS), s.Align(s.Center), s.Height(theme.Pt(theme.HeightRegular)), s.Radius(theme.RadiusControl), s.Shrink(0)).Children(func() {
		tickBox(on.Get)
		ui.Text(label).Style(theme.Body, theme.OneLine)
	})
}

// Away 在旁边做一件可能要等的事，没做成就说。只在事件里叫。
func Away(title string, do func() error) {
	c := ui.Current()
	go func() {
		if err := do(); err != nil {
			c.Post(func() { Tell(title, err) })
		}
	}()
}

// Fold 把一段话收成最多 n 个字，给提示条和标题用。
func Fold(text string, n int) string {
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > n {
		return string(r[:n]) + "…"
	}
	return text
}
