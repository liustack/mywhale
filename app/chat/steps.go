package chat

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/liustack/mywhale/locales"
)

// Deed 是一步做的是哪一类事。对话里只记代号，说成什么话照此刻的语言。
type Deed string

const (
	DeedRun           Deed = "run"
	DeedRead          Deed = "read"
	DeedLook          Deed = "look"
	DeedWrite         Deed = "write"
	DeedChange        Deed = "change"
	DeedSearch        Deed = "search"
	DeedFind          Deed = "find"
	DeedOpen          Deed = "open"
	DeedWeb           Deed = "web"
	DeedJobs          Deed = "jobs"
	DeedKill          Deed = "kill"
	DeedRecall        Deed = "recall"
	DeedRemember      Deed = "remember"
	DeedCorrect       Deed = "correct"
	DeedHistory       Deed = "history"
	DeedTask          Deed = "task"
	DeedWake          Deed = "wake"
	DeedStopTask      Deed = "stop-task"
	DeedTasks         Deed = "tasks"
	DeedProgress      Deed = "progress"
	DeedFinish        Deed = "finish"
	DeedQuiet         Deed = "quiet"
	DeedFollowUp      Deed = "follow_up"
	DeedRoutineNew    Deed = "routine-new"
	DeedRoutineOffer  Deed = "routine-offer"
	DeedRoutines      Deed = "routines"
	DeedRoutineChange Deed = "routine-change"
	DeedRoutineRun    Deed = "routine-run"
	DeedRoutineDelete Deed = "routine-delete"
	DeedWhales        Deed = "whales"
	DeedAskWhale      Deed = "ask-whale"
	DeedAskOwn        Deed = "ask-own" // 支线问自己的鲸鱼，对象是它的名字
	DeedAnswerTask    Deed = "answer-task"
	DeedPropose       Deed = "propose"
	DeedTakeOn        Deed = "take-on"
	DeedReached       Deed = "reached"
	DeedStuck         Deed = "stuck"
	DeedMissed        Deed = "missed"
	DeedPresent       Deed = "present"
	DeedFolder        Deed = "folder"
	DeedTrash         Deed = "trash"
	DeedPage          Deed = "page"
	DeedOffer         Deed = "offer"
	DeedReady         Deed = "ready"      // 看有哪些现成的命令
	DeedPageGuide     Deed = "page-guide" // 看网页怎么做
	DeedPageBuild     Deed = "page-build" // 把网页和它用到的写进一个文件
	DeedSkill         Deed = "skill"
	DeedComputer      Deed = "computer"
	DeedCheck         Deed = "check"
	DeedUse           Deed = "use"   // 别的工具，对象里说是哪一个
	DeedAsk           Deed = "ask"   // 问你
	DeedOther         Deed = "other" // 认不出的工具，不说名字
)

// Held 是一步没照平常做下来的缘故。
type Held string

const (
	HeldWaiting Held = "waiting" // 等你批准
	HeldSkipped Held = "skipped" // 你没批准
	HeldCutOff  Held = "cut-off" // 没做完就停了
)

// phrases 是一类事的几种说法：名字，正在做，做了几回，没成。failed 是 nil 的照「某某 没成」说。
type phrases struct {
	word   func() string
	now    func(what string) string
	did    func(n int) string
	failed func(what string) string
}

var deeds = map[Deed]phrases{
	DeedRun:           {locales.StepRun, locales.StepRunNow, locales.StepRunDid, locales.StepRunFailed},
	DeedRead:          {locales.StepRead, locales.StepReadNow, locales.StepReadDid, locales.StepReadFailed},
	DeedLook:          {locales.StepLook, locales.StepLookNow, locales.StepLookDid, locales.StepLookFailed},
	DeedWrite:         {locales.StepWrite, locales.StepWriteNow, locales.StepWriteDid, locales.StepWriteFailed},
	DeedChange:        {locales.StepChange, locales.StepChangeNow, locales.StepChangeDid, locales.StepChangeFailed},
	DeedSearch:        {locales.StepSearch, locales.StepSearchNow, locales.StepSearchDid, locales.StepSearchFailed},
	DeedFind:          {locales.StepFind, locales.StepFindNow, locales.StepFindDid, locales.StepFindFailed},
	DeedOpen:          {locales.StepOpen, locales.StepOpenNow, locales.StepOpenDid, locales.StepOpenFailed},
	DeedWeb:           {locales.StepWeb, locales.StepWebNow, locales.StepWebDid, locales.StepWebFailed},
	DeedJobs:          {locales.StepJobs, locales.StepJobsNow, locales.StepJobsDid, nil},
	DeedKill:          {locales.StepKill, locales.StepKillNow, locales.StepKillDid, nil},
	DeedRecall:        {locales.StepRecall, locales.StepRecallNow, locales.StepRecallDid, nil},
	DeedRemember:      {locales.StepRemember, locales.StepRememberNow, locales.StepRememberDid, locales.StepRememberFailed},
	DeedCorrect:       {locales.StepCorrect, locales.StepCorrectNow, locales.StepCorrectDid, nil},
	DeedHistory:       {locales.StepHistory, locales.StepHistoryNow, locales.StepHistoryDid, nil},
	DeedTask:          {locales.StepTask, locales.StepTaskNow, locales.StepTaskDid, nil},
	DeedWake:          {locales.StepWake, locales.StepWakeNow, locales.StepWakeDid, nil},
	DeedStopTask:      {locales.StepStopTask, locales.StepStopTaskNow, locales.StepStopTaskDid, nil},
	DeedTasks:         {locales.StepTasks, locales.StepTasksNow, locales.StepTasksDid, nil},
	DeedProgress:      {locales.StepProgress, locales.StepProgressNow, locales.StepProgressDid, nil},
	DeedFinish:        {locales.StepFinish, locales.StepFinishNow, locales.StepFinishDid, nil},
	DeedQuiet:         {locales.StepQuiet, locales.StepQuietNow, locales.StepQuietDid, nil},
	DeedFollowUp:      {locales.StepFollowUp, locales.StepFollowUpNow, locales.StepFollowUpDid, nil},
	DeedRoutineNew:    {locales.StepRoutineNew, locales.StepRoutineNewNow, locales.StepRoutineNewDid, nil},
	DeedRoutineOffer:  {locales.StepRoutineOffer, locales.StepRoutineOfferNow, locales.StepRoutineOfferDid, nil},
	DeedRoutines:      {locales.StepRoutines, locales.StepRoutinesNow, locales.StepRoutinesDid, nil},
	DeedRoutineChange: {locales.StepRoutineChange, locales.StepRoutineChangeNow, locales.StepRoutineChangeDid, nil},
	DeedRoutineRun:    {locales.StepRoutineRun, locales.StepRoutineRunNow, locales.StepRoutineRunDid, nil},
	DeedRoutineDelete: {locales.StepRoutineDelete, locales.StepRoutineDeleteNow, locales.StepRoutineDeleteDid, nil},
	DeedWhales:        {locales.StepWhales, locales.StepWhalesNow, locales.StepWhalesDid, nil},
	DeedAskWhale:      {locales.StepAskWhale, locales.StepAskWhaleNow, locales.StepAskWhaleDid, nil},
	DeedAskOwn:        {locales.StepAskOwn, locales.StepAskOwnNow, locales.StepAskOwnDid, nil},
	DeedAnswerTask:    {locales.StepAnswerTask, locales.StepAnswerTaskNow, locales.StepAnswerTaskDid, nil},
	DeedPropose:       {locales.StepPropose, locales.StepProposeNow, locales.StepProposeDid, nil},
	DeedTakeOn:        {locales.OneThingStep, locales.OneThingStepNow, locales.OneThingStepDid, nil},
	DeedReached:       {locales.GoalReachedStep, locales.GoalReachedStepNow, locales.GoalReachedStepDid, nil},
	DeedStuck:         {locales.GoalStuckStep, locales.GoalStuckStepNow, locales.GoalStuckStepDid, nil},
	DeedMissed:        {locales.GoalMissedStep, locales.GoalMissedStepNow, locales.GoalMissedStepDid, nil},
	DeedPresent:       {locales.StepPresent, locales.StepPresentNow, locales.StepPresentDid, nil},
	DeedFolder:        {locales.StepFolder, locales.StepFolderNow, locales.StepFolderDid, nil},
	DeedTrash:         {locales.StepTrash, locales.StepTrashNow, locales.StepTrashDid, locales.StepTrashFailed},
	DeedPage:          {locales.StepPage, locales.StepPageNow, locales.StepPageDid, nil},
	DeedOffer:         {locales.StepOffer, locales.StepOfferNow, locales.StepOfferDid, nil},
	DeedReady:         {locales.StepReady, locales.StepReadyNow, locales.StepReadyDid, nil},
	DeedPageGuide:     {locales.StepPageGuide, locales.StepPageGuideNow, locales.StepPageGuideDid, nil},
	DeedPageBuild:     {locales.StepPageBuild, locales.StepPageBuildNow, locales.StepPageBuildDid, locales.StepPageBuildFailed},
	DeedSkill:         {locales.StepSkill, locales.StepSkillNow, locales.StepSkillDid, nil},
	DeedComputer:      {locales.StepComputer, locales.StepComputerNow, locales.StepComputerDid, nil},
	DeedCheck:         {locales.StepCheck, locales.StepCheckNow, locales.StepCheckDid, nil},
	DeedUse:           {locales.StepUse, locales.StepUseNow, locales.StepUseDid, locales.StepUseFailed},
	DeedAsk:           {locales.StepAsk, locales.StepAskNow, locales.StepAskDid, nil},
	DeedOther:         {locales.StepOther, locales.StepOtherNow, locales.StepOtherDid, nil},
}

// held 是等批准和跳过的说法，它们说在原来那件事前面。
var held = map[Held]phrases{
	HeldWaiting: {locales.StepWaiting, locales.StepWaitingNow, locales.StepWaitingDid, nil},
	HeldSkipped: {locales.StepSkipped, locales.StepSkippedNow, locales.StepSkippedDid, nil},
}

// Word 是这类事叫什么。
func (d Deed) Word() string { return deeds[d].word() }

// phrases 是这一步照哪一套说。
func (st Step) phrases() phrases {
	if p, ok := held[st.Held]; ok {
		return p
	}
	return deeds[st.Do]
}

// as 报告这一步是不是照常做的某几类事之一。
func (st Step) as(kinds ...Deed) bool {
	_, waits := held[st.Held]
	return !waits && slices.Contains(kinds, st.Do)
}

// Said 是一步分两截的说法：做什么，对什么。没做的那种，原来的事放在后一截。
func (st Step) Said() (verb, object string) {
	if p, ok := held[st.Held]; ok {
		return p.word(), st.Do.Word() + " " + st.Object
	}
	return st.Do.Word(), st.Object
}

// before 是对象前面还要说的一截：没做的那种，原来是要做什么。
func (st Step) before() string {
	if _, ok := held[st.Held]; ok {
		return st.Do.Word()
	}
	return ""
}

// output 是展开一步看到的内容。没批准的和半路停掉没留下东西的，说一句缘故。
func (st Step) output() string {
	switch {
	case st.Held == HeldSkipped:
		return locales.StepSkippedWhy()
	case st.Held == HeldCutOff && st.Output == "":
		return locales.StepCutOff()
	}
	return st.Output
}

// onFile 是对着一个文件做的那几样。
var onFile = []Deed{DeedRead, DeedChange, DeedWrite}

// object 是一步说给一行里的对象。一行里放不下整条路径，文件只说名字。
func object(st Step) string {
	_, o := st.Said()
	if st.as(onFile...) && filepath.IsAbs(o) {
		return filepath.Base(o)
	}
	return o
}

// named 是一步动作的说法。
func named(st Step) string {
	verb, _ := st.Said()
	return strings.TrimSpace(verb + " " + object(st))
}

// Doing 是正在做这一步的说法：正在写哪个文件。空的一步没有话说。
func (st Step) Doing() string {
	if st.Now != "" || st.Do == "" {
		return st.Now
	}
	return strings.TrimSpace(st.phrases().now(object(st)))
}

// missing 是没成的一步：没读成哪个文件。
func missing(st Step) string {
	if failed := st.phrases().failed; failed != nil {
		return strings.TrimSpace(failed(object(st)))
	}
	return locales.StepFailedOne(named(st))
}

// summary 把一串动作说成一句话。还在做的时候说正在做的那一步。
func summary(a Activity) string {
	if n := len(a.Steps); a.Running && n > 0 {
		return a.Steps[n-1].Doing()
	}
	// 没成的不算做了，单说。同一个文件读几遍还是一个文件。
	// 等批准和跳过的不分原来是哪类事，合在一起数。
	key := func(st Step) string {
		if _, ok := held[st.Held]; ok {
			return "held " + string(st.Held)
		}
		return string(st.Do)
	}
	var order []string
	done, missed := map[string][]Step{}, []Step{}
	for _, st := range a.Steps {
		if st.Failed {
			missed = append(missed, st)
			continue
		}
		if done[key(st)] == nil {
			order = append(order, key(st))
		}
		done[key(st)] = append(done[key(st)], st)
	}
	var parts []string
	for _, k := range order {
		all := done[k]
		n := len(all)
		if all[0].as(onFile...) {
			names := make([]string, n)
			for i, st := range all {
				names[i] = st.Object
			}
			slices.Sort(names)
			n = len(slices.Compact(names))
		}
		parts = append(parts, all[0].phrases().did(n))
	}
	switch len(missed) {
	case 0:
	case 1:
		parts = append(parts, missing(missed[0]))
	default:
		parts = append(parts, locales.StepFailedSome(len(missed)))
	}
	out := ""
	for i, p := range parts {
		if i == 0 {
			out = p
			continue
		}
		out = locales.StepJoin(out, p)
	}
	return out
}

// took 是一步花了多久，留一位小数。
func took(d time.Duration) string {
	return locales.SpanDecimal(i18n.FormatNumber(i18n.Locale(), d.Seconds(), i18n.NumberOptions{MinFractionDigits: 1, MaxFractionDigits: 1, NoGrouping: true}))
}
