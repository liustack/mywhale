package live

import (
	"cmp"
	"path/filepath"
	"strings"

	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/approval"
	helper "github.com/liustack/mywhale/computer"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/whale"
)

// 引擎只给代号、数据和别人的原话，句子都在这里写。
//
// 代号会多出新的，这一版不认识的不能显示成空的：照实说出了没见过的状况，带上那个代号。

// troubles 是引擎说的毛病放在一句话中间的说法。
var troubles = map[engine.Problem]func() string{
	engine.NotInstalled: locales.ProblemNotInstalled, engine.NotFound: locales.ProblemNotFound, engine.UnknownVersion: locales.ProblemUnknownVersion, engine.Broken: locales.ProblemBroken,
	engine.SignedOut: locales.ProblemSignedOut, engine.OutOfCredit: locales.ProblemNoCredit, engine.Offline: locales.ProblemOffline,
	engine.NoMemory: locales.ProblemNoMemory, engine.NoKit: locales.ProblemNoKit, engine.ModelError: locales.ProblemModel, engine.RateLimited: locales.ProblemTooMany,
	engine.ServerError: locales.ProblemServer, engine.LogUploaded: locales.ProblemUploaded, engine.WhaleBroken: locales.ProblemWhale,
	engine.NoWebSearch: locales.ProblemNoSearch, engine.SkillMissing: locales.ProblemSkill, engine.ConnectorMissing: locales.ProblemConnector,
	engine.TooLong: locales.ProblemTooLong, engine.ModelGone: locales.ProblemModelGone, engine.NoPictures: locales.ProblemNoPictures,
	engine.InboxStuck: locales.ProblemInboxStuck, engine.WakeStuck: locales.ProblemWakeStuck,
}

// say 从一张代号到句子的表里取，表里没有的用 unknown 说。
func say[K ~string](words map[K]func() string, code K, unknown func(code string) string) string {
	if w, ok := words[code]; ok {
		return w()
	}
	return unknown(string(code))
}

func trouble(p engine.Problem) string { return say(troubles, p, locales.ProblemUnknown) }

// sentence 是应用自己说的一句话，一行。停下之前做了什么不在里面，那要另起一行。
func sentence(n engine.Notice) string {
	left := kit.List(n.Left...)
	which := func(plain func() string, with func(string) string) string {
		if left == "" {
			return plain()
		}
		return with(left)
	}
	switch n.Kind {
	case engine.NoticeStopped:
		return locales.NoticeStopped()
	case engine.NoticeNotStopped:
		return which(locales.NoticeNotStopped, locales.NoticeNotStoppedWhich)
	case engine.NoticeCutOff:
		return which(locales.NoticeCutOff, locales.NoticeCutOffWhich)
	case engine.NoticeQuit:
		return which(locales.NoticeQuit, locales.NoticeQuitWhich)
	case engine.NoticeLapsed:
		return locales.NoticeLapsed()
	case engine.NoticeFailed:
		return locales.NoticeFailed(trouble(n.Problem))
	case engine.NoticePreApproved:
		return locales.NoticePreApproved(deed(n.Detail))
	case engine.NoticeUndelivered:
		return locales.NoticeUndelivered()
	case engine.NoticeUnsure:
		return locales.NoticeUnsure()
	case engine.NoticeOverruled:
		return locales.JoinColon(locales.NoticeOverruled(), deed(n.Detail))
	case engine.NoticeUnapproved:
		return locales.JoinColon(locales.NoticeUnapproved(), deed(n.Detail))
	case engine.NoticeOverLimit:
		if n.Over != nil {
			return over(*n.Over)
		}
	case engine.NoticeWatchLost:
		return locales.NoticeWatchLost(n.Title, n.Detail)
	case engine.NoticeWatchLoop:
		return locales.NoticeWatchLoop(n.Title)
	case engine.NoticeFolderGone:
		return locales.NoticeFolderGone(n.Detail)
	case engine.NoticeNoPermission:
		return locales.NoticeNoPermission(kit.List(lacking(n.Needs)...))
	case engine.NoticeAppLeftOut:
		return locales.NoticeAppLeftOut(n.Detail)
	case engine.NoticeOffLimits:
		return locales.NoticeOffLimits(n.Detail)
	case engine.NoticeConnect:
		switch n.Detail {
		case string(engine.CalendarReminders):
			return locales.NoticeConnectReminders()
		case engine.ConnectBrowser:
			return locales.NoticeConnectBrowser()
		case engine.ConnectComputer:
			return locales.NoticeConnectComputer()
		}
		return locales.NoticeConnectCalendar()
	case engine.NoticeMatter:
		if n.Matter != nil {
			return settled(*n.Matter).Said()
		}
	case engine.NoticeWakeHeld:
		if n.Over != nil {
			return locales.NoticeWakeHeldDay(kit.Tokens(n.Over.Used), kit.Tokens(n.Over.Cap))
		}
		return locales.NoticeWakeHeldTurns(n.Woken)
	case engine.NoticeReachedKept:
		return locales.ReachedKept(say(heldBy, engine.BusyWith(n.Detail), locales.ProblemUnknown))
	case engine.NoticeMemory:
		if n.Memory != nil {
			return remembered(*n.Memory)
		}
	}
	return locales.NoticeUnknown(string(n.Kind))
}

// lacking 是系统还没允许的那几样，叫法和「操作电脑」那一页上的一样。
func lacking(all []helper.Permission) (out []string) {
	for _, p := range all {
		out = append(out, say(rights, p, locales.ProblemUnknown))
	}
	return out
}

var rights = map[helper.Permission]func() string{helper.Accessibility: locales.ComputerControl, helper.ScreenRecording: locales.ComputerScreen}

// settled 是鲸鱼给自己写了什么：叫什么，目标是什么。没动的空着。
func settled(m engine.Matter) (out whales.Matter) {
	out.Back, out.Backed = m.Revertible() && !m.Undone, m.Undone
	if m.Name != m.WasName {
		out.Name, out.Again = m.Name, m.Quote != ""
	}
	if m.Duty != m.WasDuty {
		out.Duty = oneLine(m.Duty)
	}
	// 头一次写下目标时只说名字和目标，那一回合读过外面的内容才把怎么算数也写出来。
	if !m.First() || m.Outside {
		if m.Kind != m.WasKind {
			out.Kind = whales.Kind(m.Kind)
		}
		if m.DoneWhen != m.WasDoneWhen {
			out.DoneWhen = oneLine(m.DoneWhen)
		}
		out.Keep = m.Kind == whale.DutyKeep
	}
	return out
}

// remembered 是记忆里的一处改动在左栏、搜索这些只有一句话的地方怎么说。撤销过的，这一句里要说出撤销了。
func remembered(m engine.MemoryChange) string {
	line := noted(m)
	if m.Undone {
		return locales.RememberUndone(line)
	}
	return line
}

// noted 是记忆里的一处改动。记的是一件活怎么做的，只说是哪件活。
func noted(m engine.MemoryChange) string {
	text := oneLine(m.Content)
	switch m.Op {
	case "add", "edit":
		switch {
		case m.Job != "" && m.Redone:
			return locales.WayRedone(m.Job)
		case m.Job != "":
			return locales.WayRemembered(m.Job)
		case m.Op == "edit":
			return locales.RememberEdit(text)
		case m.Origin == memory.External:
			return locales.RememberAddOutside(text)
		}
		return locales.RememberAdd(text)
	case "delete":
		if m.Job != "" {
			return locales.WayForgot(m.Job)
		}
		return locales.RememberDelete(text)
	case "restore":
		if m.Job != "" {
			return locales.WayBrought(m.Job)
		}
		return locales.RememberRestore(text)
	case "pin":
		return locales.RememberPin(text)
	case "unpin":
		return locales.RememberUnpin(text)
	}
	return locales.JoinColon(locales.NoticeUnknown(m.Op), text)
}

// maxPlaces 是一句话里最多说花在哪几处，再多的并成「别的」。
const maxPlaces = 3

// over 说花到了哪个上限，花在哪。
func over(s engine.Spending) string {
	var places []string
	for i, on := range s.On {
		if i == maxPlaces {
			places = append(places, locales.SpendingPlaceOther())
			break
		}
		places = append(places, locales.NoticeOverPart(spentPlace(on), kit.Amount(on.Tokens)))
	}
	used, limit, parts := kit.Tokens(s.Used), kit.Tokens(s.Cap), kit.List(places...)
	var text string
	switch s.Limit {
	case engine.LimitDay:
		text = locales.NoticeOverDay(used, limit, parts)
	case engine.LimitTask:
		text = locales.NoticeOverTask(used, limit, parts)
	case engine.LimitRun:
		text = locales.NoticeOverRun(used, limit, parts)
	default:
		return locales.NoticeUnknown(string(s.Limit))
	}
	if s.Guessed > 0 {
		text = locales.JoinSentences(text, locales.NoticeOverGuessed(kit.Amount(s.Guessed)))
	}
	return text
}

// spentPlace 是一笔花费花在哪：一头鲸鱼、一个后台任务，或者一个后台任务里的哪一样。
func spentPlace(on engine.SpentOn) string {
	switch on.What {
	case engine.SpentWhale, engine.SpentTask:
		return on.Name
	case engine.SpentGone:
		return locales.SpendingPlaceGone()
	case engine.SpentWork:
		return locales.SpendingPlaceTask()
	case engine.SpentTrial:
		return locales.SpendingPlaceTrial(on.Name)
	case engine.SpentTidying:
		return locales.SpendingPlaceTidy()
	}
	return locales.NoticeUnknown(string(on.What))
}

// came 说一个后台任务，或者一次例行任务，做得怎么样。是哪一件由旁边说。它自己的话有几行就是几行。
func came(o engine.Outcome) string {
	summary := cmp.Or(strings.TrimSpace(o.Summary), locales.TaskNoResult())
	switch {
	case o.Why != nil:
		return sentence(*o.Why)
	case o.Phase == task.Verified:
		return locales.RunChecked(summary)
	case o.Phase == task.Claimed:
		return locales.RunClaimed(summary)
	case o.Phase == task.Failed:
		return locales.RunFailedWhy(summary)
	case o.Phase == task.Stopped:
		return locales.NoticeStopped()
	case o.Phase == "":
		return summary // 早先的记录，整句都存着
	}
	return locales.JoinColon(locales.NoticeUnknown(string(o.Phase)), summary)
}

// doubts 是它说做完了，却没核对上的那几样，都对得上就空着。
func doubts(o engine.Outcome) string {
	var bad []string
	for _, e := range o.Unproven {
		bad = append(bad, locales.TaskRecheckItem(cmp.Or(e.Path, e.Excerpt, string(e.Kind)), say(unproven, e.Reason, locales.ProblemUnknown)))
	}
	if len(bad) == 0 {
		return ""
	}
	return locales.OutcomeClaimedBad(kit.List(bad...))
}

// unproven 是一条证据为什么没核对上。
var unproven = map[task.Reason]func() string{
	task.ReasonNoPath: locales.TaskWhyNoPath, task.ReasonRelative: locales.TaskWhyRelative, task.ReasonMissing: locales.TaskWhyMissing,
	task.ReasonUnreadable: locales.TaskWhyUnreadable, task.ReasonNotFile: locales.TaskWhyNotFile, task.ReasonOld: locales.TaskWhyOld,
	task.ReasonEmpty: locales.TaskWhyEmpty, task.ReasonMismatch: locales.TaskWhyMismatch,
	task.ReasonNoResult: locales.TaskWhyNoResult, task.ReasonLink: locales.TaskWhyLink, task.ReasonOwnCommand: locales.TaskWhyOwnCommand,
	task.ReasonPageErrors: locales.TaskWhyPageErrors, task.ReasonPageNotSeen: locales.TaskWhyPageNotSeen,
	task.ReasonTaskUnverified: locales.TaskWhyTaskUnverified, task.ReasonTestsFailed: locales.TaskWhyTestsFailed,
}

// silent 是别的鲸鱼为什么没有回话。
var silent = map[engine.HandoffReason]func() string{
	engine.HandoffNoWhale: locales.HandoffWhyNoWhale, engine.HandoffTurnedAway: locales.HandoffWhyStopped, engine.HandoffNothingSaid: locales.HandoffWhyNothing,
	engine.HandoffDeleted: locales.HandoffWhyDeleted, engine.HandoffQuit: locales.HandoffWhyQuit, engine.HandoffCutOff: locales.HandoffWhyCutOff,
	engine.HandoffUndelivered: locales.HandoffWhyUndelivered, engine.HandoffHalted: locales.HandoffWhyHalted, engine.HandoffOverLimit: locales.HandoffWhyLimit,
}

func whySilent(h engine.Handoff) string {
	if h.Reason == engine.HandoffProblem {
		return trouble(h.Problem)
	}
	return say(silent, h.Reason, locales.ProblemUnknown)
}

// reply 是别的鲸鱼的回话：它说的，和它为这件事做的后台任务各怎么样了。
func reply(h engine.Handoff) string {
	parts := []string{strings.TrimSpace(h.Answer)}
	for _, o := range h.Results {
		parts = append(parts, strings.TrimSpace(came(o)+"\n"+doubts(o)))
	}
	return strings.TrimSpace(strings.Join(parts, "\n\n"))
}

// lastLine 是列表里一条对话最新的那一行，那一条不是谁说的话时才用。
func (l *Live) lastLine(m engine.Message) string {
	switch {
	case m.Notice != nil:
		if m.Notice.Kind == engine.NoticeStopped && len(m.Notice.Did) == 0 {
			return locales.JoinSentences(locales.NoticeStopped(), locales.NoticeStoppedNothing())
		}
		return sentence(*m.Notice)
	case m.Outcome != nil:
		return came(*m.Outcome) + "\n" + doubts(*m.Outcome)
	case m.Run != nil:
		return l.runCard(*m.Run)
	case m.Trial != nil:
		return triedLine(*m.Trial)
	case m.Task != nil:
		return m.Task.Title
	case m.Way != nil:
		return wayOffer(*m.Way).Title()
	case m.Offer != nil:
		return locales.OfferLine(m.Offer.Title)
	case m.Handoff != nil && !m.Handoff.IsAnswer:
		return m.Handoff.Text
	case m.Handoff != nil && m.Handoff.Status == engine.HandoffFailed:
		return locales.HandoffNoReply(whySilent(*m.Handoff))
	case m.Handoff != nil:
		return reply(*m.Handoff)
	case m.Ask != nil:
		return l.asking(*m.Ask)
	}
	return locales.NoticeUnknown(string(m.Kind))
}

// maxLost 是一句话里最多说几个名字，全的在卡片上。
const maxLost = 3

// several 把几个路径写进一句话，多了只说前几个和另外还有几个。name 是一个路径写成什么样。
func several(paths []string, name func(string) string) string {
	var names []string
	for i, x := range paths {
		if i == maxLost {
			return locales.ApprovalLostSome(kit.Count1(len(paths)-maxLost), kit.List(names...))
		}
		names = append(names, name(x))
	}
	return kit.List(names...)
}

// losing 说批准以后什么会收不回来。name 是一个路径在这句话里写成什么样。
func losing(loss engine.Loss, name func(string) string) string {
	out, unseen := "", false
	for _, t := range loss.Things {
		unseen = unseen || t.Unseen
		here := len(t.Targets) == 1 && filepath.Clean(t.Targets[0]) == "."
		what := several(t.Targets, name)
		// 目标写在命令里就写名字，是前一步找出来的就这么说，都不是就只说会没掉这一类东西。
		pick := func(named func(string) string, piped, some func() string) string {
			switch {
			case t.Unseen:
				return some()
			case what == "":
				return piped()
			}
			return named(what)
		}
		// 本来就是说全部的那几种，写明了只动哪些才跟在后面。
		only := func(all string) string {
			if what == "" || here {
				return all
			}
			return locales.JoinColon(all, what)
		}
		var line string
		switch t.Kind {
		case approval.LostFiles:
			line = pick(locales.ApprovalLostFiles, locales.ApprovalLostFilesPiped, locales.ApprovalLostFilesSome)
		case approval.LostFound:
			if line = locales.ApprovalLostFound(what); here {
				line = locales.ApprovalLostFoundHere()
			}
		case approval.LostContent:
			line = pick(locales.ApprovalLostContent, locales.ApprovalLostContentPiped, locales.ApprovalLostContentSome)
		case approval.LostUntracked:
			line = only(locales.ApprovalLostUntracked())
		case approval.LostChanges:
			line = only(locales.ApprovalLostChanges())
		case approval.LostStash:
			line = locales.ApprovalLostStash()
		case approval.LostBranch:
			line = pick(func(what string) string { return locales.ApprovalLostBranch(len(t.Targets), what) }, locales.ApprovalLostBranchPiped, locales.ApprovalLostBranchSome)
		case approval.LostRemote:
			line = only(locales.ApprovalLostRemote())
		case approval.LostRemoteBranch:
			line = pick(locales.ApprovalLostRemoteBranch, locales.ApprovalLostRemoteBranchPiped, locales.ApprovalLostRemoteBranchPiped)
		case approval.LostEvent:
			line = locales.ApprovalLostEvent(locales.Quoted(what))
		case approval.LostSeries:
			line = locales.ApprovalLostSeries(locales.Quoted(what))
		case approval.LostReminder:
			line = locales.ApprovalLostReminder(locales.Quoted(what))
		default:
			line = locales.ApprovalLostUnknown()
		}
		if out != "" {
			line = locales.StepJoin(out, line)
		}
		out = line
	}
	switch {
	case unseen: // 叫人去看命令，就用不着再说可能还有别的
		return locales.ApprovalLostUnseen(out)
	case loss.More:
		return locales.ApprovalLostMore(out)
	}
	return out
}

// asking 是它在问什么，一行：它自己说的理由或者问题，没说就写要做的那一步。
// 批准了就收不回来的，理由前面先说会没掉什么：通知和左栏那一行里只看得到开头。
func (l *Live) asking(a engine.Ask) string {
	if a.Reached != nil || a.Stuck != nil { // 它说的话单拿出来看不出是哪一件事
		return l.lay(a, false).Title
	}
	if !a.Loss.None() && a.Text != "" {
		return locales.JoinColon(l.lay(a, false).Title, a.Text)
	}
	if a.Pointer {
		return pointerAsk(a.App)
	}
	if a.App != "" {
		return locales.ComputerAsk(a.App)
	}
	if a.Text != "" || a.Kind != approval.KindApproval {
		return a.Text
	}
	r := l.lay(a, false)
	if len(r.Commands) > 0 {
		return locales.JoinColon(r.Title, r.Commands[0])
	}
	return r.Title
}

// 通知里一行多长，只有一条时那一段多长。
const (
	newsLine = 60
	newsText = 200
)

// Banner 是一条系统通知的标题和正文。同一类的攒在一起，几件就是几行。
func (l *Live) Banner(n engine.Notification) (title, text string) {
	if text, all := l.offered(n); all != nil {
		return n.Whale, text
	}
	if len(n.About) == 1 {
		return n.Whale, clip(oneLine(l.news(n.About[0])), newsText)
	}
	lines := make([]string, len(n.About))
	for i, a := range n.About {
		line := oneLine(l.news(a))
		if n.Whale == "" { // 不止一头
			line = locales.JoinColon(a.Whale, line)
		}
		lines[i] = clip(line, newsLine)
	}
	text = strings.Join(lines, "\n")
	if n.Whale != "" {
		return locales.NotifySome(len(n.About), n.Whale), text
	}
	if of, ok := gathered[n.Kind]; ok {
		return of(len(n.About)), text
	}
	return locales.NoticeUnknown(string(n.Kind)), text
}

var gathered = map[engine.NotificationKind]func(count int) string{
	engine.NotifyNeedsYou: locales.NotifyNeedsYou, engine.NotifyTaskDone: locales.NotifyTaskDone, engine.NotifyTaskFailed: locales.NotifyTaskFailed,
	engine.NotifyRoutineDone: locales.NotifyRoutineDone, engine.NotifyOverLimit: locales.NotifyOverLimit, engine.NotifyReminder: locales.NotifyReminder,
}

func (l *Live) news(a engine.About) string {
	switch {
	case a.Ask != nil:
		return l.asking(*a.Ask)
	case a.Outcome != nil:
		return locales.JoinColon(a.Outcome.Title, came(*a.Outcome)+"\n"+doubts(*a.Outcome))
	case a.Told != nil:
		text, about, _ := l.reminds(*a.Told)
		if a.Told.Folder != "" {
			about = a.Told.Title
		}
		return locales.JoinColon(about, text)
	case a.Over != nil && a.Title != "":
		return locales.JoinColon(a.Title, over(*a.Over))
	case a.Over != nil:
		return over(*a.Over)
	}
	return locales.NoticeUnknown("news")
}

// clip 最多留 n 个字。
func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
