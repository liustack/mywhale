package approvals

import (
	"cmp"
	"image"
	"path"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// RequestCard 画一张审批。没决定时亮出全部要做的事，决定以后收成一行。
// fresh 是你刚刚决定的，勾当着你的面画出来。
// peek 让要改的文件右键能看，nil 就没有。点开、收起一个文件之前先叫 still，外面的滚动停在原处，点的那一行不从鼠标底下跑掉。
func RequestCard(r Request, desk Desk, peek *files.Peek, fresh bool, still func()) {
	if r.Verdict != Pending {
		settled(r, desk, fresh)
		return
	}
	if r.Stuck != nil {
		StuckCard(r, desk, nil)
		return
	}
	if r.Reached != nil {
		ReachedCard(r, desk)
		return
	}
	if r.Yours != nil {
		YoursCard(r, desk)
		return
	}
	if r.Goal != nil {
		GoalCard(r, desk)
		return
	}
	kit.Card(func() { request(r, desk, peek, still) }).Role(ui.RoleGroup).Label(r.Label())
}

// StoppedCard 画一件被停用了的例行任务：最后一次怎么没做成，从什么时候起、几次。visit 去看它的详情。
func StoppedCard(r Request, desk Desk, visit func(), now time.Time) {
	kit.Card(func() {
		kit.Ask(kit.Routine, about(r), r.Title, nil)
		kit.Entry(theme.RowTall, func() {}, func() {
			kit.Two(func() { ui.Text(r.Stopped.Why).Style(theme.Body) },
				func() {
					ui.Text(locales.RoutineFailedSince(r.Stopped.Times, kit.DayTime(r.Stopped.Since, now))).Style(theme.Note)
				})
		})
		kit.Foot(func() {
			Later(r.ID, desk)
			kit.Button(locales.RoutineVisit(), kit.Plain, visit)
			kit.Button(locales.RoutineTurnOn(), kit.Prominent, func() { kit.Tell(locales.CommonFailed(), desk.Approve(r.ID)) })
		})
	}).Role(ui.RoleGroup).Label(r.Label())
}

// RequestPart 是后台任务卡片里的一张审批：和单独的一张一样能当场定，只是没有自己的底。
func RequestPart(r Request, desk Desk, peek *files.Peek, still func()) {
	ui.Column().Style(s.Width(s.Fill)).Role(ui.RoleGroup).Label(r.Label()).Children(func() { request(r, desk, peek, still) })
}

// request 是一张还没定的审批里的那些行。
func request(r Request, desk Desk, peek *files.Peek, still func()) {
	if r.Yours != nil {
		yours(r, desk)
		return
	}
	// 收不回来的，颜色只给底下那颗红字的「批准」，标题前就不再是橙的。
	if r.Loses {
		kit.Head(sign(r), r.Title, func() { where(r.Dir) })
	} else {
		kit.Ask(sign(r), about(r), r.Title, func() { where(r.Dir) })
	}
	if r.Suggests != "" {
		suggests(locales.ApprovalSuggests(r.Suggests))
	}
	if r.Why != "" {
		note(r.Why)
	}
	if r.Opaque {
		kit.Entry(theme.RowTall, func() {}, func() {
			kit.Two(func() { ui.Text(locales.ApprovalOpaque).Style(theme.Body) },
				func() { ui.Text(locales.ApprovalOpaqueDetail).Style(theme.Note) })
		})
	}
	for _, f := range r.Facts {
		fact(f)
	}
	if r.Picture != nil {
		picture(r.Picture)
	}
	for i := range r.Changes {
		change(r.Whale, r.Changes[i], peek, func() []files.File { return r.files() }, i == 0 && small(r.Changes[i]), still)
	}
	for _, cmd := range r.Commands {
		kit.Inset(func() {
			kit.Entry(theme.Row, func() { ui.Text("$").Style(theme.Code, s.TextColor(theme.Secondary)).AccessHidden(true) },
				func() { ui.Text(cmd).Style(theme.Code, s.Grow(1), s.MinWidth(0)).Selectable() }).Style(kit.Inside)
		})
	}
	if r.Raw != "" {
		kit.Inset(func() {
			kit.Entry(theme.Row, func() { kit.Icon(kit.SymRaw, theme.IconRow, theme.Secondary) },
				func() { ui.Text(r.Raw).Style(theme.Code, s.Grow(1), s.MinWidth(0)).Selectable() }).Style(kit.Inside)
		})
	}
	kit.Foot(func() {
		// 没有默认按钮，回车什么都不做。看不到内容的，批准也不给醒目样式。收不回来的写成红字。
		approve := func() { kit.Tell(locales.CommonFailed(), desk.Approve(r.ID)) }
		deny := func() { kit.Tell(locales.CommonFailed(), desk.Deny(r.ID)) }
		if r.Trust {
			trust(r, desk)
		}
		Later(r.ID, desk)
		if r.Lost {
			kit.Button(locales.WakeLostLeave(), kit.Plain, deny)
			kit.Button(locales.WakeLostGoOn(), kit.Prominent, approve)
			return
		}
		kit.Button(locales.ApprovalDeny(), kit.Plain, deny)
		switch {
		case r.Loses:
			kit.Delete(locales.ApprovalApprove(), about(r), approve)
		case r.Opaque:
			kit.Button(locales.ApprovalApprove(), kit.Plain, approve)
		default:
			kit.Button(locales.ApprovalApprove(), kit.Prominent, approve)
		}
	})
}

// trust 是按钮行最左那颗「更多」，里面一项让这个工具以后直接用。离「批准」最远，一手滑点不到。
func trust(r Request, desk Desk) {
	c := ui.Current()
	kit.QuietMore(locales.ApprovalMoreOf(r.Title), func(m *ui.Menu) {
		m.Item(locales.ApprovalTrustTool()).OnClick(func() {
			if err := desk.Trust(r.ID); err != nil {
				kit.Tell(locales.CommonFailed(), err)
				return
			}
			c.AddToast(ui.Toast{Title: locales.ApprovalTrusted()})
		})
	})
}

// note 是定之前该知道的一句，和标题的字对齐。
func note(line string) {
	kit.Entry(theme.Row, func() {}, func() { ui.Text(line).Style(theme.Body, s.TextColor(theme.Secondary), s.Grow(1), s.MinWidth(0)) })
}

// suggests 是鲸鱼自己建议怎么定的那一行。写明是它说的，应用不替它说，也不因此替你选好。
func suggests(line string) {
	kit.Entry(theme.Row, func() {}, func() { ui.Text(line).Style(theme.Body, s.Grow(1), s.MinWidth(0)) })
}

// Later 是按钮行最左边的「以后再说」。每张等你定的卡片都有，放在离那几颗决定最远的地方。
func Later(id int64, desk Desk) {
	kit.Button(locales.ApprovalLater(), kit.Plain, func() {
		_, err := desk.Later(id)
		kit.Tell(locales.CommonFailed(), err)
	})
	ui.Spacer()
}

// Back 是推迟了的什么时候回来。
func Back(until, now time.Time) string {
	return locales.ApprovalBack(kit.DayCase(until, now), kit.Day(until, now), kit.Clock(until))
}

// AwayCard 是对话里推迟了的一张收成的一行：什么时候再提醒你，是哪一件。不等到那时也能叫它回来。
func AwayCard(id int64, what string, until, now time.Time, desk Desk) {
	back := Back(until, now)
	ui.Column().Style(s.Width(s.Fill)).Role(ui.RoleGroup).Label(locales.ApprovalPutOffLabel(what, back)).Children(func() {
		kit.Outcome(kit.SymLater, false, back, what, func() {
			kit.Button(locales.ApprovalTakeUp(), kit.Quiet, func() { kit.Tell(locales.CommonFailed(), desk.TakeUp(id)) })
		})
	})
}

// about 是这张审批在数标记时叫什么。
func about(r Request) string { return "request " + strconv.FormatInt(r.ID, 10) }

// sign 说这张审批主要是要动什么：一头新鲸鱼、文件、命令，还是看不到。
func sign(r Request) string {
	switch {
	case r.Icon != "":
		return r.Icon
	case r.Goal != nil:
		return kit.SymCompose
	case r.Opaque:
		return kit.SymHidden
	case r.Site != "":
		return kit.Web
	case len(r.Changes) > 0:
		return kit.SymChange
	}
	return kit.SymCommand
}

// fact 是要改的一项：图标说是哪一项，字是它的样子。从什么改成什么写在同一句里，备注这样的长句子整段写出来，不截断：你点头的就是这些。
func fact(f Fact) {
	words := f.Now
	if f.Changes {
		words = locales.FactBecomes(cmp.Or(f.Was, locales.FactNone()), cmp.Or(f.Now, locales.FactNone()))
	}
	kit.Entry(theme.Row, func() { kit.Icon(f.Icon, theme.IconRow, theme.Secondary) }, func() {
		ui.Text(words).Style(theme.Body, s.LineHeight(theme.LeadPassage), s.Grow(1), s.MinWidth(0)).Label(f.Said()).Selectable()
	})
}

// Said 是没有图标的地方怎么说这一项。
func (f Fact) Said() string {
	switch {
	case f.Changes:
		return locales.FactBecomesSaid(f.Name, cmp.Or(f.Was, locales.FactNone()), cmp.Or(f.Now, locales.FactNone()))
	case f.Name != "":
		return locales.FactIs(f.Name, f.Now)
	}
	return f.Now
}

// picture 是网页现在的样子，整张都看得到。
func picture(img image.Image) {
	pic := ui.NewBitmap(img)
	w, h := ui.ImageSize(pic)
	kit.Inset(func() {
		ui.Image(pic).Fit(ui.Contain).Style(s.Width(s.Fill), s.AspectRatio(w/h), s.MaxHeight(theme.CardPicture)).Role(ui.RoleImage).Label(locales.ApprovalPicture())
	})
}

func where(dir string) {
	if dir == "" {
		return
	}
	ui.Row().Style(s.Gap(theme.XS), s.Align(s.Center), s.MinWidth(0), s.MaxWidth(s.Percent(theme.WhereShare))).Children(func() {
		kit.Icon(kit.SymFolder, theme.IconNote, theme.Secondary)
		ui.Text(dir).Style(theme.Note, theme.OneLine, s.MinWidth(0)).TruncateStart()
	})
}

// settled 是定了以后的一行：定了什么、是哪一件。
func settled(r Request, desk Desk, fresh bool) {
	icon, word := "", locales.ApprovalApproved()
	switch r.Verdict {
	case Denied:
		icon, word = kit.SymDenied, locales.ApprovalDenied()
	case Lapsed:
		icon, word = kit.SymLapsed, locales.ApprovalLapsed()
	}
	what := r.Title
	if r.Reached != nil {
		what = r.Reached.Goal
		switch r.Verdict {
		case Approved:
			word = locales.ReachedMarkedDone()
		case Denied:
			word = locales.ReachedNotYet()
		}
	}
	if r.Stuck != nil {
		what, icon, word = r.Stuck.What, kit.SymMovedOn, locales.StuckOver()
	}
	if g := r.Goal; g != nil && r.Verdict != Lapsed {
		what, word = cmp.Or(g.Codename, locales.ApprovalGoal()), locales.ApprovalGoalMade()
		if r.Verdict == Denied {
			word = locales.ApprovalGoalDropped()
		}
	}
	if r.Yours != nil && r.Verdict != Lapsed {
		word = locales.BrowserYouDid()
		switch {
		case r.Verdict == Denied:
			word = locales.BrowserYouDidNot()
		case r.Yours.Taken:
			word = locales.BrowserGaveBack()
		}
	}
	if r.Lost {
		switch r.Verdict {
		case Approved:
			word = locales.WakeLostWentOn()
		case Denied:
			icon, word = kit.SymMovedOn, locales.WakeLostLeft()
		}
	}
	if r.Stopped != nil {
		what = r.Stopped.Name
		switch r.Verdict {
		case Approved:
			word = locales.RoutineTurnedOn()
		case Denied:
			icon, word = kit.SymPower, locales.RoutinePaused()
		}
	}
	kit.Outcome(icon, fresh, word, what, func() {
		again := func() { kit.Tell(locales.CommonFailed(), desk.Approve(r.ID)) }
		switch {
		case r.Again && r.Loses: // 点了照样是批准，一样是红字
			kit.Delete(locales.ApprovalAgain(), about(r), again)
		case r.Again:
			kit.Button(locales.ApprovalAgain(), kit.Quiet, again)
		}
	})
}

// small 报告一处改动小到可以直接摊开。
func small(c Change) bool {
	d := diffOf(c)
	added, gone := d.Stats()
	return added+gone <= 8 && !c.Removed
}

func diffOf(c Change) *editor.DiffState {
	lang := editor.LanguageFor(path.Base(c.Path))
	d := &editor.DiffState{Old: editor.NewBuffer(c.Before), New: editor.NewBuffer(c.After), Layout: editor.DiffUnified, Indicators: editor.DiffClassic,
		FitContent: true, Wrap: c.Prose, ContextLines: 1, NoScrollbars: true, LineHeight: theme.LeadDiff, Font: editor.Font{Family: theme.CodeFont, Size: theme.SizeCode}, Theme: theme.Diff(), RenderSeparator: unchanged}
	d.Old.SetLanguage(lang)
	d.New.SetLanguage(lang)
	return d
}

// unchanged 是没改的几行收成的一行，和卡片里别的行一样平，点一下全展开。
func unchanged(sep ui.Element, d *editor.DiffSeparator) {
	sep.Children(func() {
		kit.RingInside(ui.ButtonBase().Label(locales.ApprovalUnchangedShow(d.Lines)).OnClick(d.ExpandAll)).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, theme.MD, 0, 0), s.Gap(theme.SM), s.Align(s.Center), s.Justify(s.Start)).
			Children(func() {
				ui.Box().Style(s.Width(theme.Pt(theme.LeadBox)), s.Align(s.Center), s.Justify(s.Center), s.Shrink(0)).Children(func() { kit.Icon(kit.SymMore, theme.IconRow, theme.Secondary) })
				ui.Text(locales.ApprovalUnchanged(d.Lines)).Style(theme.Note, theme.Figures)
			})
	})
}

// ChangePart 是别的卡片里的一处改动，start 是一开始就摊开。
func ChangePart(c Change, start bool, still func()) { change(0, c, nil, nil, start, still) }

// files 是要动的文件里盘上已经有的。
func (r Request) files() (out []files.File) {
	for _, c := range r.Changes {
		if c.File != "" {
			out = append(out, files.At(c.File).By(r.Whale))
		}
	}
	return out
}

// change 是一个要改的文件：一行名字和增减，点开看改了什么。看文件现在的样子在右键里，all 是一起翻的。
// 红绿只在点开以后有，那时它是内容。
func change(whale int64, c Change, peek *files.Peek, all func() []files.File, start bool, still func()) {
	d := diffOf(c)
	added, gone := d.Stats()
	open := ui.NewSignal(start)
	dir, name := path.Split(c.Path)
	kit.Inset(func() { // 文件名是这一块的头，点开的差异在它底下
		row := kit.Opener(c.Path, open.Get, func() { still(); open.Set(!open.Peek()) }, func() {
			ui.Row().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(dir).Style(theme.Body, s.TextColor(theme.Secondary), theme.OneLine, s.MinWidth(0)).TruncateStart()
				ui.Text(name).Style(theme.Body, theme.OneLine, s.Shrink(0))
			})
			switch {
			case c.New:
				ui.Text(locales.ApprovalNewFile).Style(theme.Note, s.Shrink(0))
			case c.Removed:
				ui.Text(locales.ApprovalDeletedFile).Style(theme.Note, s.Shrink(0))
			}
			count := func(sign string, n int) {
				if n > 0 {
					ui.Text(sign+strconv.Itoa(n)).Style(theme.Body, theme.Figures, theme.OneLine, s.TextColor(theme.Secondary), s.MinWidth(theme.LG), s.TextAlign(s.End), s.Shrink(0))
				}
			}
			count("+", added)
			count("−", gone)
		}).Style(kit.Inside)
		if peek != nil && c.File != "" {
			peek.Spot(files.At(c.File).By(whale)).Menu(row, all)
		}
		kit.Reveal(open.Get, func() {
			ui.Column().Style(s.Width(s.Fill)).Role(ui.RoleGroup).Label(locales.ApprovalChanges(name)).Children(func() {
				ui.DynamicOn(theme.Ratio, func(by float32) {
					d.Font.Size = theme.SizeCode * by
					editor.DiffView(d).Style(s.Width(s.Fill))
				})
			})
		})
	})
}
