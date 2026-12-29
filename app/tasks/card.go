package tasks

import (
	"cmp"
	"reflect"
	"slices"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Word 是阶段的说法。「做完了，已核对」和「它说做完了」分开写，不混成一个「完成」。
func Word(p Phase) string {
	switch p {
	case Running:
		return locales.TaskWorking()
	case AwaitingApproval:
		return locales.TaskNeedsApproval()
	case AwaitingAnswer:
		return locales.TaskNeedsAnswer()
	case AwaitingReview: // 引擎从不停在这里，见 live 包
		return locales.TaskNeedsLook()
	case Verified:
		return locales.TaskChecked()
	case Claimed:
		return locales.TaskClaimed()
	case Failed:
		return locales.TaskFailed()
	case Interrupted:
		return locales.TaskCutOff()
	case Stopped:
		return locales.TaskStopped()
	}
	return string(p)
}

// Word 是这个后台任务走到哪了，正在停的先说正在停。
func (t Task) Word() string {
	switch {
	case t.Stopping:
		return locales.TaskStopping()
	case t.Phase == Claimed && t.unproven() >= 0:
		return locales.TaskUnconfirmed()
	}
	return Word(t.Phase)
}

// unproven 是头一样没核对上的东西，都对上了是 -1。
func (t Task) unproven() int {
	return slices.IndexFunc(t.Evidence, func(e Evidence) bool { return !e.Verified })
}

// Meta 是花了多久。还在花的，快到上限了也说一声。
func Meta(t Task, now time.Time) string {
	end := t.Ended
	if end.IsZero() {
		end = now
	}
	out := kit.Span(end.Sub(t.Started))
	if used := kit.Used(t.Spent, t.Limit); used != "" && !t.Phase.Over() {
		out += " · " + used
	}
	return out
}

// Hands 是卡片要用到的。
type Hands struct {
	Board Board
	Now   func() time.Time
	// Say 替你跟它说一句，没说出去返回 false。Give 把一句话写进输入框，等你加上东西再发。
	// Keep 把它的做法存成技能，Repeat 把它做成例行任务。nil 就没有要它们的那几颗按钮。
	Say          func(words string) bool
	Give         func(words string)
	Keep, Repeat func(t Task)
	// Peek 看证据里的文件，Files 是一起翻的那些。
	Peek  *files.Peek
	Files func() []files.File
	// Aside 把一件要等的事放到旁边做，nil 就起一个协程。
	Aside func(func())
}

// Card 是任务那一页输入框上面的那张卡片，只在有东西给你的时候才有。完了的写结果、证据和下一步，
// 停不掉的写还在跑的命令，能再停一次。在做、在等你、正在停的什么都不画：经过里那一行就是它此刻
// 在做什么，要你定的事也在经过里定，正在停由输入框右端那颗转着，花了多久写在页头。
// task 每次都给最新的样子。
func Card(task func() Task, h Hands) {
	now := ui.NewMemoFunc(task, func(a, b Task) bool { return reflect.DeepEqual(a, b) })
	ui.DynamicOn(func() Phase {
		switch t := now.Get(); {
		case t.Phase.Over():
			return t.Phase
		case len(t.Left) > 0:
			return Running
		}
		return ""
	}, func(p Phase) {
		if p == "" {
			return
		}
		c := kit.Card(func() {
			if p.Over() {
				ended(now.Get, h)
			} else {
				halting(now.Get, h)
			}
		})
		c.Role(ui.RoleGroup).Label(func() string { return locales.TaskLabel(now.Get().Title, Status(now.Get())) })
	})
}

// Result 是一件完了的后台任务怎么样了，一句话：没做成的说为什么，没核对上的说是哪样东西。
func Result(t Task) string {
	switch t.Phase {
	case Claimed:
		if i := t.unproven(); i >= 0 {
			if t.Evidence[i].Kind == Tests {
				return locales.TaskClaimedTests()
			}
			return locales.TaskClaimedUnchecked(t.Evidence[i].Title)
		}
	case Stopped: // 停了就是你停的，不用再说一遍是谁
		return Word(t.Phase)
	}
	return kit.Because(Word(t.Phase), t.Summary)
}

// halting 是停不掉的：只有这里在转，能再停一次，底下是还在跑的命令。
func halting(task func() Task, h Hands) {
	stop := func() { kit.Tell(locales.ChatNotStopped(), h.Board.Stop(ui.Untrack(task).ID)) }
	kit.Entry(theme.RowTall, func() { kit.Busy(theme.Spinner) }, func() {
		ui.Text(func() string { return Status(task()) }).Style(theme.Headline, s.Grow(1), s.MinWidth(0), s.MaxLines(3))
		kit.StopButton(locales.TaskStopAgain(), stop)
	})
	left := ui.NewMemoFunc(func() []string { return task().Left }, slices.Equal)
	ui.For(left, func(l string) string { return l }, func(l string) {
		kit.Inset(func() {
			kit.Entry(theme.Row, func() { kit.Icon(kit.SymCommand, theme.IconRow, theme.Secondary) }, func() {
				ui.Text(l).Style(theme.Code, s.Grow(1), s.MinWidth(0), s.MaxLines(3)).Selectable()
			}).Style(kit.Inside)
		})
	})
}

// ended 是完了的，直接摊开：怎么样了，证据，下一步。断了的那种还等你说接不接着做。
func ended(task func() Task, h Hands) {
	t := ui.Untrack(task)
	kit.Entry(theme.RowTall, func() { seal(t) }, func() {
		result := func() { ui.Text(Result(t)).Style(theme.Headline, s.MaxLines(6)) }
		kit.Two(result, func() {
			ui.Show(func() bool { return t.done() && t.Changed > 0 && kept(task()) == (standing{}) }, func() { // 底下没有放回原样那一行，这里说改了几个
				kit.Plainly(locales.TaskChanged(t.Changed))
			})
		})
	})
	proofs(t, h)
	done(t)
	putBack(task, h)
	switch t.Phase {
	case Verified:
		keep(t, h)
	case Failed:
		again(t, h)
	case Claimed:
		recheck(t, h)
	case Interrupted:
		resume(t, h.Board)
	}
}

// seal 是完了的那一行行首：核对过的是一枚绿的章。
func seal(t Task) {
	if t.Phase == Verified {
		kit.Seal("task "+strconv.FormatInt(t.ID, 10), func() bool { return true })
	} else {
		kit.Icon(kit.Task, theme.IconHead, theme.Secondary)
	}
}

// done 是停下之前做过的那几步。
func done(t Task) {
	if t.Phase != Stopped && t.Phase != Interrupted {
		return
	}
	kit.Entry(theme.Row, func() {}, func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(theme.XS)).Children(func() {
			if len(t.Did) == 0 {
				ui.Text(locales.TaskNothingDone).Style(theme.Body, s.TextColor(theme.Secondary))
				return
			}
			ui.Text(locales.TaskDidBefore).Style(theme.Note)
			for _, d := range t.Did {
				ui.Text(d).Style(theme.Body, s.MaxLines(2))
			}
			if t.Stays != "" {
				ui.Text(t.Stays).Style(theme.Note, theme.Passage)
			}
		})
	})
}

// resume 是断了的那种底下的一排：左边不做了，右边接着做。花到上限的先放宽才走得下去。
// 它自己那一页、对话里那一行、「需要你的」那张卡片上都是这一排，叫的是同一个 Board。
func resume(t Task, b Board) {
	spent := ui.NewSignal(t.Limit > 0 && t.Spent >= t.Limit)
	go1 := func(limit int64) {
		err := b.Continue(t.ID, limit)
		if err != nil && limit == 0 && t.Limit > 0 {
			spent.Set(true) // 照原来的上限走不下去，换成放宽
		}
		kit.Tell(locales.TaskNotResumed(), err)
	}
	if !t.Resumes {
		kit.Entry(theme.Row, func() {}, func() {
			ui.Text(locales.TaskForgot).Style(theme.Body, s.TextColor(theme.Secondary), s.Grow(1), s.MinWidth(0))
		})
	}
	kit.Foot(func() {
		kit.Button(locales.TaskGiveUp(), kit.Plain, func() { kit.Tell(locales.CommonFailed(), b.Stop(t.ID)) })
		ui.DynamicOn(spent.Get, func(over bool) {
			if !over {
				kit.Button(locales.TaskContinue(), kit.Prominent, func() { go1(0) })
				return
			}
			kit.MenuButton(locales.TaskRaise(), kit.Prominent, func(m *ui.Menu) {
				var last int64
				for i, limit := range Wider(t) {
					if limit == last { // 花得很少的时候，几档凑成同一个整数
						continue
					}
					last = limit
					m.Item(times[i](kit.Tokens(limit))).OnClick(func() { go1(limit) })
				}
			})
		})
	})
}

// Wider 是能放宽到的几档，连已经花掉的一起算，都是好念的整数。
func Wider(t Task) []int64 {
	base := max(t.Limit, t.Spent)
	unit := int64(10_000)
	for unit*100 < base {
		unit *= 10
	}
	var out []int64
	for _, by := range []int64{15, 20, 30, 50} {
		out = append(out, (base*by/10+unit-1)/unit*unit)
	}
	return out
}

// times 是 Wider 的几档，各是已经花掉的几倍。
var times = [...]func(tokens string) string{locales.TaskRaiseHalf, locales.TaskRaiseDouble, locales.TaskRaiseTriple, locales.TaskRaiseFive}

// proofs 是它交的证据。没核对上的，标题底下说的是哪样东西，它自己的话写在这里。
func proofs(t Task, h Hands) {
	if t.Phase == Claimed && t.Summary != "" && Result(t) != kit.Because(Word(t.Phase), t.Summary) {
		kit.Entry(theme.Row, func() {}, func() { ui.Text(t.Summary).Style(theme.Body, s.Grow(1), s.MinWidth(0)) })
	}
	for _, e := range t.Evidence {
		if e.Path != "" {
			paper(t.Whale, e, h)
		} else {
			proof(e)
		}
	}
}

// paper 是证据里的一个文件，点一下就地看。
func paper(whale int64, e Evidence, h Hands) {
	p := h.Peek.Spot(files.At(e.Path).By(whale))
	under := func() string {
		if p.Missing() && e.Verified { // 核对的时候还在。没核对上的，底下那句已经说了是为什么
			return locales.CommonGone()
		}
		if e.Detail == "" && p.Now().Here {
			return kit.Bytes(p.Now().Size)
		}
		return e.Detail
	}
	p.Handle(kit.EntryButton(theme.RowTall, "", nil, func() { p.Icon(kit.FileIcon(p.Name)) }, func() {
		kit.Two(func() { p.Title() }, func() {
			ui.Show(func() bool { return under() != "" }, func() { ui.Text(under).Style(theme.Note, theme.OneLine) })
		})
		kit.Plainly(e.word()).Style(s.Shrink(0))
	}), h.Files).Description(func() string { return kit.Say(under(), e.word()) })
}

// word 是右端那几个字：应用自己找到的写它怎么样，别的写核对上了没有。
func (e Evidence) word() string {
	switch {
	case e.State != "":
		return e.State
	case e.Verified:
		return locales.TaskProofGood()
	}
	return locales.TaskProofBad()
}

// marks 是不是文件的那几种证据前面的图标。
var marks = map[string]string{Command: kit.SymCommand, Link: kit.SymCopyPath, Tests: kit.SymTests, Commits: kit.SymCommits, Pull: kit.SymPull}

// proof 是一条不是文件的证据，右端写它怎么样。有地址的点一下在浏览器里打开。
func proof(e Evidence) {
	lead := func() { kit.Icon(cmp.Or(marks[e.Kind], kit.FileIcon(e.Title)), theme.IconRow, theme.Secondary) }
	fn := func() {
		kit.Two(func() {
			st := theme.Body
			if e.Kind == Command || e.Kind == Tests {
				st = theme.Code
			}
			ui.Text(e.Title).Style(st, theme.OneLine)
		}, func() { ui.Text(e.Detail).Style(theme.Note, theme.OneLine) })
		kit.Plainly(e.word()).Style(s.Shrink(0))
		if e.URL != "" {
			kit.Arrow()
		}
	}
	if c := ui.Current(); e.URL != "" {
		kit.EntryButton(theme.RowTall, kit.Say(e.Title, e.Detail, e.word()), func() { c.OpenURL(e.URL) }, lead, fn)
		return
	}
	kit.Entry(theme.RowTall, lead, fn).Role(ui.RoleGroup).Label(func() string {
		switch {
		case e.State != "":
			return kit.Say(e.Title, e.Detail, e.State)
		case e.Verified:
			return locales.TaskProofGoodLabel(e.Title)
		}
		return locales.TaskProofBadLabel(e.Title, e.Detail)
	})
}
