package tasks

import (
	"reflect"
	"slices"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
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

// Hands 是卡片要用到的：看哪、交给谁。
type Hands struct {
	Board   Board
	Desk    approvals.Desk
	Replies *approvals.Replies
	Now     func() time.Time
	// Look 打开后台任务里的那段对话，nil 就没有这个入口。
	Look func(id int64)
	// Say 替你跟它说一句，没说出去返回 false。Give 把一句话写进输入框，等你加上东西再发。
	// Keep 把它的做法存成技能，Repeat 把它做成例行任务。nil 就没有要它们的那几颗按钮。
	Say          func(words string) bool
	Give         func(words string)
	Keep, Repeat func(t Task)
	// Peek 看证据里的文件，Files 是一起翻的那些。
	Peek  *files.Peek
	Files func() []files.File
	// Page 是卡片在任务自己的那一页上，名字已经写在页头：卡片头上写此刻怎么样了，完了的直接摊开。
	// 要你定的事在它的经过里定，卡片上不再列一遍。
	Page bool
}

// Card 画一个后台任务。task 每次都给最新的样子。要你定的事就在卡片里定，不用去别处。
// open 是完了的那种展开了没有。展开、收起之前先叫 still，外面的滚动停在原处。
func Card(task func() Task, h Hands, open *ui.Signal[bool], still func()) {
	now := ui.NewMemoFunc(task, func(a, b Task) bool { return reflect.DeepEqual(a, b) })
	c := kit.Card(func() {
		ui.DynamicOn(func() Phase {
			if p := now.Get().Phase; p.Over() {
				return p
			}
			return Running // 还没完的一直是同一张卡片，自己跟着变
		}, func(p Phase) {
			if p.Over() {
				ended(ui.Untrack(now.Get), h, open, still)
			} else {
				ongoing(now.Get, h, still)
			}
		})
	})
	c.Role(ui.RoleGroup).Label(func() string { return locales.TaskLabel(now.Get().Title, Status(now.Get())) })
}

// Result 是一件完了的后台任务怎么样了，一句话：没做成的说为什么，没核对上的说是哪样东西。
func Result(t Task) string {
	switch t.Phase {
	case Claimed:
		if i := t.unproven(); i >= 0 {
			return locales.TaskClaimedUnchecked(t.Evidence[i].Title)
		}
	case Stopped: // 停了就是你停的，不用再说一遍是谁
		return Word(t.Phase)
	}
	return kit.Because(Word(t.Phase), t.Summary)
}

// head 是还没完的卡片头上的两行：名字，走到哪一步、花了多久。要你定的事自己带着橙色，头上不再说一遍。
func head(task func() Task, h Hands, right func()) {
	kit.Entry(theme.RowTall, func() { kit.Icon(kit.Task, theme.IconHead, theme.Secondary) }, func() {
		if h.Page {
			kit.Two(func() {
				ui.Text(func() string { return Status(task()) }).Style(theme.Headline, s.MaxLines(3))
			}, func() {
				kit.Plainly(func() string { return Meta(task(), h.Now()) })
			})
		} else {
			kit.Two(func() {
				ui.Text(func() string { return task().Title }).Style(theme.Headline, s.MaxLines(3)).Role(ui.RoleHeading)
			}, func() {
				kit.Plainly(func() string { t := task(); return t.Word() + " · " + Meta(t, h.Now()) })
			})
		}
		right()
	})
}

// ongoing 是还没完的：此刻在做什么，点它看里面的对话，等你定的事一件件排在下面。
func ongoing(task func() Task, h Hands, still func()) {
	stuck := func() bool { return len(task().Left) > 0 }
	stopping := func() bool { return task().Stopping && !stuck() }
	stop := func() { kit.Tell(locales.ChatNotStopped(), h.Board.Stop(ui.Untrack(task).ID)) }
	head(task, h, func() {
		// 正在停的时候那颗按钮让给转圈，停不掉的能再停一次。
		ui.Show(stopping, func() {
			ui.Box().Style(s.Size(theme.HeightLarge), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Label(locales.TaskStopping).Role(ui.RoleStatus).Children(func() { kit.Busy(theme.Spinner) })
		}, func() {
			ui.DynamicOn(stuck, func(again bool) {
				if h.Page && !again { // 那一页的输入框右端就是停
					return
				}
				name := locales.TaskStop()
				if again {
					name = locales.TaskStopAgain()
				}
				kit.StopButton(name, stop)
			})
		})
	})
	doing := func() string {
		switch t := task(); {
		case len(t.Left) > 0:
			return locales.TaskWontStop()
		case t.Stopping:
			return locales.TaskStopping()
		case t.Phase != Running: // 头上写着在等你，这里不再说一遍
			return locales.TaskSeeProgress()
		case t.Doing != "":
			return t.Doing
		default:
			return Word(t.Phase)
		}
	}
	lead := func() {
		ui.DynamicOn(func() [2]bool { return [2]bool{stuck(), task().Phase == Running && !task().Stopping} }, func(on [2]bool) {
			switch {
			case !on[0] && on[1]:
				kit.Busy(theme.SpinSmall)
			case !ui.Untrack(stopping):
				kit.Icon("text.bubble", theme.IconBar, theme.Secondary)
			}
		})
	}
	words := func() {
		ui.Text(doing).Style(theme.Body, theme.OneLine, s.Grow(1), s.MinWidth(0))
	}
	switch {
	case h.Page: // 头上已经写着在等你、在排队，这一行只说手上这一步
		ui.Show(func() bool { t := task(); return len(t.Left) > 0 || t.working() && t.Doing != "" }, func() { kit.Entry(theme.Row, lead, words) })
	case h.Look == nil:
		kit.Entry(theme.Row, lead, words)
	default:
		kit.EntryButton(theme.Row, locales.TaskSeeProgress(), func() { h.Look(ui.Untrack(task).ID) }, lead, func() {
			words()
			kit.Arrow()
		}).Description(doing)
	}
	left := ui.NewMemoFunc(func() []string { return task().Left }, slices.Equal)
	ui.For(left, func(l string) string { return l }, func(l string) {
		kit.Inset(func() {
			kit.Entry(theme.Row, func() { kit.Icon("terminal", theme.IconBar, theme.Secondary) }, func() {
				ui.Text(l).Style(theme.Code, s.Grow(1), s.MinWidth(0), s.MaxLines(3)).Selectable()
			}).Style(kit.Inside)
		})
	})
	// 定完的那一件收起来，下面的顶上来。
	part := func(fn func()) {
		ui.Column().Style(s.Width(s.Fill), s.Overflow(s.Clip), ui.Animate(&ui.Transition{Animation: theme.Slide, Opacity: true, Height: true}), s.Exit(s.Opacity(0), s.Collapse(true))).Children(func() {
			kit.Apart()
			fn()
		})
	}
	if h.Page {
		return
	}
	ui.For(ui.NewMemoFunc(func() []approvals.Request { return task().Requests }, same[approvals.Request]), func(r approvals.Request) int64 { return r.ID }, func(r approvals.Request) {
		part(func() { approvals.RequestPart(r, h.Desk, h.Peek, still) })
	})
	ui.For(ui.NewMemoFunc(func() []approvals.Question { return task().Questions }, same[approvals.Question]), func(q approvals.Question) int64 { return q.ID }, func(q approvals.Question) {
		part(func() { approvals.QuestionPart(q, h.Replies) })
	})
}

func same[T any](a, b []T) bool { return len(a) == 0 && len(b) == 0 || reflect.DeepEqual(a, b) }

// ended 是完了的，做成没做成都一样收成一行：是什么，怎么样了。证据、经过、下一步点开才有。
// 只有断了的那种还等你说接不接着做，那一排按钮一直露着。
func ended(t Task, h Hands, open *ui.Signal[bool], still func()) {
	if h.Page {
		open = ui.NewSignal(true)
		kit.Entry(theme.RowTall, func() { seal(t, open) }, func() {
			kit.Two(func() { ui.Text(Result(t)).Style(theme.Headline, s.MaxLines(6)) }, func() { kit.Plainly(spent(t, h)) })
		})
	} else {
		folded(t, h, open, still)
	}
	ui.Show(open, func() {
		proofs(t, h)
		done(t)
		past(t, h)
		switch t.Phase {
		case Verified:
			keep(t, h)
		case Failed:
			again(t, h)
		case Claimed:
			recheck(t, h)
		}
	})
	if t.Phase == Interrupted {
		resume(t, h)
	}
}

// seal 是完了的那一行行首：核对过的是一枚章，点开时是绿的。
func seal(t Task, open *ui.Signal[bool]) {
	if t.Phase == Verified {
		kit.Seal("task "+strconv.FormatInt(t.ID, 10), open.Get)
	} else {
		kit.Icon(kit.Task, theme.IconHead, theme.Secondary)
	}
}

// spent 是花了多久，这一轮改了文件的也说改了几个。
func spent(t Task, h Hands) string {
	out := Meta(t, h.Now())
	if t.done() && t.Changed > 0 {
		out += " · " + locales.TaskChanged(t.Changed)
	}
	return out
}

// folded 是对话里收成一行的那种：是什么，怎么样了，点开才有下面的。
func folded(t Task, h Hands, open *ui.Signal[bool], still func()) {
	kit.EntryButton(theme.RowTall, kit.Say(t.Title, t.Word()), func() { still(); open.Set(!open.Peek()) }, func() { seal(t, open) }, func() {
		lines := func(most int) func() int {
			return func() int {
				if open.Get() {
					return most
				}
				return 1
			}
		}
		kit.Two(func() { ui.Text(t.Title).Style(theme.Headline, s.MaxLines(lines(3))) },
			func() { kit.Plainly(Result(t)).Style(s.MaxLines(lines(6))) })
		kit.Chevron(open.Get)
	}).Description(Result(t)).Expanded(open)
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
		})
	})
}

// past 是看它怎么一步步做的入口。
func past(t Task, h Hands) {
	if h.Look == nil {
		return
	}
	see := locales.TaskSeeInside
	if t.Phase == Interrupted { // 断了还没完，等你说接不接着做
		see = locales.TaskSeeProgress
	}
	kit.EntryButton(theme.Row, see(), func() { h.Look(t.ID) }, func() { kit.Icon("text.bubble", theme.IconBar, theme.Secondary) }, func() {
		ui.Text(see).Style(theme.Body, theme.OneLine, s.Grow(1))
		kit.Plainly(Meta(t, h.Now())).Style(s.Shrink(0))
		kit.Arrow()
	})
}

// resume 是断了的那种底下的一排：左边不做了，右边接着做。花到上限的先放宽才走得下去。
func resume(t Task, h Hands) {
	spent := ui.NewSignal(t.Limit > 0 && t.Spent >= t.Limit)
	go1 := func(limit int64) {
		err := h.Board.Continue(t.ID, limit)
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
		kit.Button(locales.TaskGiveUp(), kit.Plain, func() { kit.Tell(locales.CommonFailed(), h.Board.Stop(t.ID)) })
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
			paper(e, h)
		} else {
			proof(e)
		}
	}
}

// paper 是证据里的一个文件，点一下就地看。
func paper(e Evidence, h Hands) {
	p := h.Peek.Spot(files.At(e.Path))
	under := func() string {
		if p.Missing() && e.Verified { // 核对的时候还在。没核对上的，底下那句已经说了是为什么
			return locales.CommonGone()
		}
		if e.Detail == "" && p.Now().Here {
			return kit.Bytes(p.Now().Size)
		}
		return e.Detail
	}
	p.Handle(kit.EntryButton(theme.RowTall, "", nil, func() { p.Icon("doc.text") }, func() {
		kit.Two(func() { p.Title() }, func() {
			ui.Show(func() bool { return under() != "" }, func() { ui.Text(under).Style(theme.Note, theme.OneLine) })
		})
		kit.Plainly(e.word()).Style(s.Shrink(0))
	}), h.Files).Description(func() string { return kit.Say(under(), e.word()) })
}

// word 是核对上了没有。
func (e Evidence) word() string {
	if e.Verified {
		return locales.TaskProofGood()
	}
	return locales.TaskProofBad()
}

// proof 是一条命令或者链接的证据，右端写核对上了没有。
func proof(e Evidence) {
	icon := map[string]string{"command": "terminal", "link": "link"}[e.Kind]
	if icon == "" {
		icon = "doc.text"
	}
	kit.Entry(theme.RowTall, func() { kit.Icon(icon, theme.IconBar, theme.Secondary) }, func() {
		kit.Two(func() {
			st := theme.Body
			if e.Kind == "command" {
				st = theme.Code
			}
			ui.Text(e.Title).Style(st, theme.OneLine)
		}, func() { ui.Text(e.Detail).Style(theme.Note, theme.OneLine) })
		kit.Plainly(e.word()).Style(s.Shrink(0))
	}).Role(ui.RoleGroup).Label(func() string {
		if e.Verified {
			return locales.TaskProofGoodLabel(e.Title)
		}
		return locales.TaskProofBadLabel(e.Title, e.Detail)
	})
}
