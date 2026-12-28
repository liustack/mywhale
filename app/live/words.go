package live

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/skill"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/tools/toolname"
	"github.com/liustack/mywhale/whale"
)

// askTool 是 dsh 里提问的那个工具。
const askTool = "ask_user_question"

// verbs 是 dsh 自带的每个工具做的是哪一类事。
var verbs = map[string]chat.Deed{
	"bash": chat.DeedRun, "read": chat.DeedRead, "read_image": chat.DeedLook, "write": chat.DeedWrite, "edit": chat.DeedChange, "apply_patch": chat.DeedChange,
	"grep": chat.DeedSearch, "glob": chat.DeedFind, "web_fetch": chat.DeedOpen, "web_search": chat.DeedWeb,
	"job_output": chat.DeedJobs, "job_list": chat.DeedJobs, "job_kill": chat.DeedKill,
	"skill": chat.DeedSkill, "cua_run_code": chat.DeedComputer, askTool: chat.DeedAsk,
}

// ourVerbs 是我们自己的，不管它在哪一个工具服务里。
var ourVerbs = map[string]chat.Deed{
	"memory_search": chat.DeedRecall, "memory_write": chat.DeedRemember, "memory_update": chat.DeedCorrect,
	"history_search": chat.DeedHistory, "history_read": chat.DeedHistory,
	"task_start": chat.DeedTask, "task_continue": chat.DeedWake, "task_list": chat.DeedTasks, "task_progress": chat.DeedProgress, "task_finish": chat.DeedFinish,
	"routine_create": chat.DeedRoutineNew, "routine_propose": chat.DeedRoutineOffer, "routine_list": chat.DeedRoutines, "routine_update": chat.DeedRoutineChange,
	"routine_run_now": chat.DeedRoutineRun, "routine_delete": chat.DeedRoutineDelete,
	"whale_list": chat.DeedWhales, "whale_ask": chat.DeedAskWhale, "whale_propose": chat.DeedPropose, "whale_take_on": chat.DeedTakeOn,
	"present": chat.DeedPresent, "folder_request": chat.DeedFolder, "trash_put": chat.DeedTrash, "page_check": chat.DeedPage, "connector_offer": chat.DeedOffer,
	"skill_list": chat.DeedSkills, "skill_draft": chat.DeedDraft,
	"goal_reached": chat.DeedReached, "goal_stuck": chat.DeedStuck, "goal_missed": chat.DeedMissed,
}

// verbOf 是一个工具做的是哪一类事，按它在 dsh 里的名字找。
func verbOf(tool string) (do chat.Deed, ok bool) {
	if name, ours := toolname.Ours(tool); ours {
		do, ok = ourVerbs[name]
	} else {
		do, ok = verbs[tool]
	}
	return do, ok
}

// deedOf 是一步工具动作是哪一类事、对着什么。外面接来的工具说是谁的哪一个，别的认不出的
// 不说名字：它在 dsh 里的原名不是给人看的。
func deedOf(tool, summary string, args json.RawMessage) (do chat.Deed, object string) {
	if tool == "apply_patch" {
		if files := patched(args); len(files) > 0 {
			summary = kit.List(files...)
		}
	}
	if tool == "bash" {
		var a struct{ Command string }
		if json.Unmarshal(args, &a) == nil {
			if do, object, ok := helped(a.Command); ok {
				return do, object
			}
		}
	}
	if v, ok := verbOf(tool); ok {
		return v, summary
	}
	if server, _, _ := strings.Cut(strings.TrimPrefix(tool, "mcp__"), "__"); server != tool {
		if _, ok := diaryOf(server); ok {
			summary = diaryObject(args)
		}
		return chat.DeedUse, strings.TrimSpace(plug(tool) + " " + summary)
	}
	return chat.DeedOther, summary
}

// forwards 说这一步是不是转发。转发自己有一行，不画成一步。
func forwards(tool string, args json.RawMessage) bool {
	var a struct{ Forward bool }
	name, ours := toolname.Ours(tool)
	return ours && name == "whale_ask" && json.Unmarshal(args, &a) == nil && a.Forward
}

// helped 认出整条命令就是我们自己的一个（cmd/whalekit），画成和工具一样的一步。拼在管道、循环
// 里的，或者还带着别的命令的，就是一条终端命令，照实说。
func helped(command string) (do chat.Deed, object string, ok bool) {
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(command), "")
	if err != nil || len(file.Stmts) != 1 {
		return "", "", false
	}
	st := file.Stmts[0]
	call, plain := st.Cmd.(*syntax.CallExpr)
	if !plain || st.Negated || st.Background || st.Coprocess || len(call.Assigns) > 0 ||
		slices.ContainsFunc(st.Redirs, func(r *syntax.Redirect) bool { return r.Op != syntax.DplOut }) { // 2>&1 不算带着别的
		return "", "", false
	}
	var words []string
	for _, w := range call.Args {
		if slices.ContainsFunc(w.Parts, func(p syntax.WordPart) bool { return !literal(p) }) {
			return "", "", false
		}
		text, err := expand.Literal(nil, w)
		if err != nil {
			return "", "", false
		}
		words = append(words, text)
	}
	if len(words) == 0 || filepath.Base(words[0]) != "mywhale" {
		return "", "", false
	}
	switch words = words[1:]; {
	case slices.Equal(words, []string{"guide"}):
		return chat.DeedReady, "", true
	case slices.Equal(words, []string{"page", "guide"}):
		return chat.DeedPageGuide, "", true
	case len(words) == 4 && words[0] == "page" && words[1] == "build" && !strings.HasPrefix(words[2], "-") && !strings.HasPrefix(words[3], "-"):
		return chat.DeedPageBuild, filepath.Base(words[3]), true
	}
	return "", "", false
}

// literal 说一个词里的这一截是不是照写的，没有变量和别的命令。
func literal(p syntax.WordPart) bool {
	switch p := p.(type) {
	case *syntax.Lit, *syntax.SglQuoted:
		return true
	case *syntax.DblQuoted:
		return !slices.ContainsFunc(p.Parts, func(p syntax.WordPart) bool { return !literal(p) })
	}
	return false
}

// touched 是一步读写的文件，完整路径，相对的从 dir 算起。不是对着文件做的就没有。
func touched(tool string, args json.RawMessage, dir string) []string {
	var paths []string
	switch tool {
	case "read", "read_image", "write", "edit":
		var a struct {
			Path string `json:"file_path"`
		}
		if json.Unmarshal(args, &a) == nil && a.Path != "" {
			paths = []string{a.Path}
		}
	case "apply_patch":
		paths = patched(args)
	}
	for i, p := range paths {
		paths[i] = within(dir, p)
	}
	return paths
}

// plug 把外面的工具在 dsh 里的名字写成谁的哪一个，不是外面的照旧。
func plug(tool string) string {
	rest, ok := strings.CutPrefix(tool, "mcp__")
	server, name, split := strings.Cut(rest, "__")
	if !ok || !split {
		return tool
	}
	if server == "browser" { // 和设置里叫一样的名字，才知道去改哪一个
		server = locales.StepBrowser()
		if title := connectors.BrowserTool(name); title != name {
			name = locales.Quoted(title)
		}
	}
	if d, ok := diaryOf(server); ok {
		server = d.Title()
		if title := d.Tool(name); title != name {
			name = locales.Quoted(title)
		}
	}
	return connectors.ToolOf(server, name)
}

// deed 把引擎写成「工具: 摘要」的一次调用换成界面的说法，认工具和步骤行走同一个办法。
func deed(call string) string {
	if call == "" {
		return ""
	}
	tool, rest, _ := strings.Cut(call, ": ")
	var args json.RawMessage
	if tool == "bash" { // 摘要就是那条命令
		args, _ = json.Marshal(map[string]string{"command": rest})
	}
	do, object := deedOf(tool, rest, args)
	return strings.TrimSpace(do.Word() + " " + object)
}

// 停下的那句话里最多说几步，每步多长。全的在卡片和经过里。
const (
	maxDeeds  = 3
	deedRunes = 40
)

// deeds 把做过的几步串成一句，all 是整句的说法。多了只说最后几步，用 last。
func deeds(list []string, all, last func(steps string) string) string {
	whole := all
	if len(list) > maxDeeds {
		whole, list = last, list[len(list)-maxDeeds:]
	}
	out := make([]string, len(list))
	for i, s := range list {
		tool, rest, _ := strings.Cut(s, ": ")
		switch tool {
		case "read", "read_image", "write", "edit":
			s = tool + ": " + filepath.Base(rest)
		}
		out[i] = clip(deed(s), deedRunes)
	}
	return whole(kit.List(out...))
}

// stays 说在哪些应用里已经动过手了，停下也收不回来。没动过就空着。
func stays(apps []string) string {
	if len(apps) == 0 {
		return ""
	}
	named := make([]string, len(apps))
	for i, a := range apps {
		named[i] = locales.ComputerNamed(a)
	}
	return kit.Named(locales.ComputerStays, kit.List(named...))
}

func lines(all ...string) string {
	return strings.Join(slices.DeleteFunc(all, func(s string) bool { return s == "" }), "\n")
}

// notice 是应用自己说的话，配上界面的样子。
func notice(e *chat.Entry, n engine.Notice) {
	e.Kind, e.Notice, e.Text = chat.Notice, chat.NoticeInfo, sentence(n)
	switch n.Kind {
	case engine.NoticeStopped:
		e.Notice, e.Detail = chat.NoticeStopped, locales.NoticeStoppedNothing()
		if len(n.Did) > 0 {
			e.Detail = deeds(n.Did, locales.NoticeStoppedDid, locales.NoticeStoppedDidLast)
		}
		e.Detail = lines(e.Detail, stays(n.Apps))
	case engine.NoticeNotStopped:
		e.Notice = chat.NoticeError
		if len(n.Did) > 0 {
			e.Detail = deeds(n.Did, locales.NoticeNotStoppedDid, locales.NoticeNotStoppedDidLast)
		}
		e.Detail = lines(e.Detail, stays(n.Apps))
	case engine.NoticeCutOff, engine.NoticeUndelivered, engine.NoticeUnsure:
		e.Notice = chat.NoticeError
	case engine.NoticeFailed:
		e.Notice = chat.NoticeError
		switch n.Problem {
		case engine.Offline:
			e.Notice = chat.NoticeOffline
		case engine.TooLong:
			e.Notice, e.Text, e.Cut = chat.NoticeInfo, locales.NoticeTooLong(), true
		}
	case engine.NoticeOverruled:
		e.Notice, e.Text, e.Detail = chat.NoticeAlarm, locales.NoticeOverruled(), deed(n.Detail)
	case engine.NoticeUnapproved:
		e.Notice, e.Text, e.Detail = chat.NoticeAlarm, locales.NoticeUnapproved(), deed(n.Detail)
	case engine.NoticeOverLimit, engine.NoticeWatchLost, engine.NoticeWatchLoop, engine.NoticeFolderGone,
		engine.NoticeNoPermission, engine.NoticeAppLeftOut:
		e.Notice = chat.NoticeError
	case engine.NoticeReachedKept:
		e.Text = locales.ReachedKept(say(heldBy, engine.BusyWith(n.Detail), locales.ProblemUnknown))
	case engine.NoticeConnect:
		e.Connect = n.Detail
	case engine.NoticeMatter:
		if n.Matter != nil {
			m := settled(*n.Matter)
			e.Matter = &m
			e.Text, e.Detail = m.Words()
		}
	case engine.NoticeMemory:
		if n.Memory == nil {
			break
		}
		// 撤销过的那一行原样写记住了什么，撤销了由那一行自己说。左栏那句另说，见 remembered。
		e.Notice, e.Text = chat.NoticeMemory, noted(*n.Memory)
		if n.Memory.Quote != "" {
			e.Detail = locales.Quoted(n.Memory.Quote)
		}
		e.Undo = !n.Memory.Undone
		if m := n.Memory; m.Job != "" && m.Op != "delete" {
			e.Recalls = m.MemoryID
		}
	}
}

// problems 是引擎说的毛病在界面上叫什么。
var problems = map[engine.Problem]health.Problem{
	engine.NotInstalled: health.Missing, engine.NotFound: health.NotFound, engine.UnknownVersion: health.Unfamiliar, engine.Broken: health.Broken,
	engine.SignedOut: health.SignedOut, engine.OutOfCredit: health.OutOfCredit, engine.Offline: health.Offline,
	engine.NoMemory: health.NoMemory, engine.NoKit: health.NoKit, engine.ModelError: health.ModelError,
	engine.RateLimited: health.RateLimited, engine.ServerError: health.ServerError, engine.WhaleBroken: health.WhaleBroken,
	engine.LogUploaded: health.Uploaded, engine.NoWebSearch: health.NoSearch,
	engine.SkillMissing: health.NoSkill, engine.ConnectorMissing: health.NoConnector, engine.ModelGone: health.ModelGone,
}

// told 是说给用户听的错，原来的错还在里面。说的时候才取字，换了语言它也跟着换。
type told struct {
	text func() string
	err  error
}

func (t told) Error() string { return t.text() }
func (t told) Unwrap() error { return t.err }

// saying 是界面自己拦下来的错，底下没有别的错。用指针，errors.Is 才认得出是哪一个。
type saying struct{ text func() string }

func (s *saying) Error() string { return s.text() }

// said 是用户自己能明白、能改正的那些错的说法。
var said = []struct {
	err  error
	text func() string
}{
	{engine.ErrClosed, locales.ErrorNotReady},
	{engine.ErrNotLast, locales.ErrorNotLast},
	{engine.ErrEmpty, locales.ErrorEmpty},
	{engine.ErrStillRunning, locales.ErrorStillRunning},
	{engine.ErrOwnFolder, locales.ErrorOwnFolder},
	{engine.ErrFolder, locales.ErrorNoFolder},
	{engine.ErrOneAnswer, locales.ErrorOneAnswer},
	{engine.ErrTaskGoesOn, locales.ErrorTaskGoesOn},
	{engine.ErrOldSystem, locales.ErrorOldSystem},
	{engine.ErrNoBrowser, locales.BrowserNoWindow},
	{engine.ErrNoOperator, locales.ErrorNoOperator},
	{engine.ErrNoCalendar, locales.ErrorNoCalendar},
	{skill.ErrContent, locales.ErrorSkillContent},
	{skill.ErrNameTaken, locales.ErrorSkillName},
	{skill.ErrSource, locales.ErrorSkillSource},
	{skill.ErrDraftState, locales.ErrorDraftState},
	{skill.ErrChanged, locales.ErrorSkillChanged},
	{skill.ErrNotFound, locales.ErrorSkillGone},
	{connector.ErrSecretLeft, locales.ErrorSecretLeft},
	{connector.ErrPlainSecret, locales.ErrorPlainSecret},
	{connector.ErrInsecure, locales.ErrorInsecure},
	{connector.ErrDefinition, locales.ErrorDefinition},
	{connector.ErrSecretNotFound, locales.ErrorNoSecret},
	{connector.ErrNameTaken, locales.ErrorConnectorName},
	{connector.ErrChanged, locales.ErrorConnectorChanged},
	{connector.ErrNotFound, locales.ErrorConnectorGone},
	{connector.ErrAllOff, locales.ErrorToolsAllOff},
	{engine.ErrTaskOver, locales.ErrorTaskOver},
	{engine.ErrTaskFolderGone, locales.ErrorTaskFolderGone},
	{engine.ErrTaskAtWork, locales.ErrorPutBackAtWork},
	{engine.ErrNothingKept, locales.ErrorPutBackGone},
	{engine.ErrFolderGone, locales.ErrorPutBackFolder},
	{engine.ErrNotLookedYet, locales.ErrorPutBackOpen},
	{engine.ErrTaskCopyGone, locales.ErrorTaskCopyGone},
	{engine.ErrTooManyTasks, locales.ErrorTooManyTasks},
	{engine.ErrTaskEnding, locales.ErrorTaskEnding},
	{engine.ErrOverLimit, locales.ErrorOverLimit},
	{engine.ErrLimits, locales.ErrorLimits},
	{task.ErrNotFound, locales.ErrorTaskGone},
	{routine.ErrNotFound, locales.ErrorRoutineGone},
	{routine.ErrEmpty, locales.ErrorRoutineEmpty},
	{routine.ErrTimezone, locales.ErrorZone},
	{routine.ErrTrigger, locales.ErrorTrigger},
	{routine.ErrWatchOnly, locales.ErrorTrigger},
	{routine.ErrReminder, locales.ErrorReminder},
	{routine.ErrCron, locales.ErrorCron},
	{routine.ErrTooOften, locales.ErrorTooOften},
	{routine.ErrPast, locales.ErrorPast},
	{routine.ErrTokenCap, locales.ErrorCap},
	{routine.ErrStaleAfter, locales.ErrorStale},
	{routine.ErrTooMany, locales.ErrorTooMany},
	{routine.ErrOfferNotFound, locales.ErrorRoutineGone},
	{routine.ErrOfferClosed, locales.ErrorDecided},
	{routine.ErrRunActive, locales.ErrorRunActive},
	{routine.ErrTrialActive, locales.ErrorTrialActive},
	{whale.ErrNameTaken, locales.ErrorWhaleName},
	{whale.ErrEmptyName, locales.ErrorWhaleNameless},
	{whale.ErrNameTooLong, locales.OneThingNameTooLong},
	{engine.ErrAtWork, locales.OneThingAtWork},
	{engine.ErrMovedOn, locales.OneThingMovedOn},
	{whale.ErrWhaleNotFound, locales.ErrorWhaleGone},
	{whale.ErrMessageNotFound, locales.ErrorMessageGone},
	{whale.ErrBadState, locales.ErrorNoResend},
	{approval.ErrDecided, locales.ErrorDecided},
	{approval.ErrNotFound, locales.ErrorAskGone},
	{engine.ErrAskOver, locales.ErrorAskOver},
	{engine.ErrLookFirst, locales.ErrorLookFirst},
	{approval.ErrNoAnswer, locales.ErrorNoAnswer},
	{approval.ErrReapproved, locales.ErrorReapproved},
	{memory.ErrOverBudget, locales.ErrorMindFull},
	{memory.ErrExternal, locales.ErrorMindOutside},
	{memory.ErrUnconfirmed, locales.ErrorMindUnconfirmed},
	{memory.ErrSuperseded, locales.ErrorSuperseded},
	{memory.ErrConflict, locales.ErrorConflict},
	{memory.ErrFullTooLong, locales.ErrorWayLong},
	{memory.ErrOfferClosed, locales.ErrorDecided},
	{memory.ErrOfferNotFound, locales.ErrorDecided},
	{memory.ErrEmptyContent, locales.ErrorEmpty},
	{memory.ErrNotFound, locales.ErrorMemoryGone},
	{memory.ErrDeleted, locales.ErrorForgotten},
}

// plain 把引擎的错换成用户看得懂的。没有现成说法的原样说，不藏。
func plain(err error) error {
	if err == nil {
		return nil
	}
	for _, s := range said {
		if errors.Is(err, s.err) {
			return told{s.text, err}
		}
	}
	if busy := (*engine.FolderBusy)(nil); errors.As(err, &busy) {
		return told{func() string { return locales.ErrorPutBackBusy(busy.Title) }, err}
	}
	return err
}

// stays 是什么都接的那头不能删、不能归档的说法。界面上不出现「主鲸鱼」这个词，叫它的名字。
// 别的错照旧。
func (l *Live) stays(id int64, err error) error {
	name := func() string { return l.names()[id] }
	switch {
	case errors.Is(err, whale.ErrPrimaryWhale):
		return told{func() string { return locales.ErrorMainWhale(name()) }, err}
	case errors.Is(err, whale.ErrPrimaryStays):
		return told{func() string { return locales.OneThingMainStays(name()) }, err}
	}
	return err
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// bare 去掉一行里的 Markdown 记号，给列表用。
func bare(s string) string {
	s = strings.TrimLeft(strings.NewReplacer("**", "", "`", "").Replace(s), "#> ")
	return oneLine(s)
}

// heldBy 是做成了却没归档，是被什么留下的。
var heldBy = map[engine.BusyWith]func() string{
	engine.BusyAnswering: locales.ReachedWhyAnswering, engine.BusyTask: locales.ReachedWhyTask, engine.BusyTrial: locales.ReachedWhyTrial,
	engine.BusyAsking: locales.ReachedWhyAsking, engine.BusyHandoff: locales.ReachedWhyHandoff,
}
