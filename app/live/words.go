package live

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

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
	"github.com/liustack/mywhale/whale"
)

// askTool 是 dsh 里提问的那个工具，ours 是我们自己的工具在 dsh 里的名字开头。
const (
	askTool = "ask_user_question"
	ours    = "mcp__mywhale__"
)

// verbs 是每个工具在界面上的说法。
var verbs = map[string]string{
	"bash": "运行", "read": "读", "read_image": "看", "write": "写", "edit": "改", "apply_patch": "改",
	"grep": "搜索", "glob": "找", "web_fetch": "打开", "web_search": "上网搜",
	"job_output": "看后台命令", "job_list": "看后台命令", "job_kill": "停后台命令",
	ours + "memory_search": "查记忆", ours + "memory_write": "记", ours + "memory_update": "改记忆",
	ours + "history_search": "翻旧话", ours + "history_read": "翻旧话",
	ours + "task_start": "开始长活", ours + "task_list": "看手上的长活", ours + "task_progress": "报进度", ours + "task_finish": "收尾",
	ours + "routine_create": "定例行任务", ours + "routine_list": "看例行任务", ours + "routine_update": "改例行任务",
	ours + "routine_run_now": "现在就跑例行任务", ours + "routine_delete": "删例行任务",
	ours + "whale_list": "看有哪些鲸鱼", ours + "whale_ask": "问别的鲸鱼", ours + "whale_propose": "提议新建鲸鱼",
	ours + "present": "交出文件", ours + "folder_request": "要一个文件夹",
	"skill": "翻开技能", ours + "skill_list": "看有哪些技能", ours + "skill_draft": "写一份技能", "cua_run_code": "操作电脑",
}

// deedOf 是一步工具动作的说法。不认识的工具照它的名字说，不猜。
func deedOf(tool, summary string, args json.RawMessage) (verb, object string) {
	if tool == "apply_patch" {
		if files := patched(args); len(files) > 0 {
			summary = kit.List(files...)
		}
	}
	if v, ok := verbs[tool]; ok {
		return v, summary
	}
	return "用", strings.TrimSpace(plug(tool) + " " + summary)
}

// plug 把外面的工具在 dsh 里的名字写成谁的哪一个，不是外面的照旧。
func plug(tool string) string {
	rest, ok := strings.CutPrefix(tool, "mcp__")
	server, name, split := strings.Cut(rest, "__")
	if !ok || !split {
		return tool
	}
	if server == "browser" { // 和设置里叫一样的名字，才知道去改哪一个
		server = locales.SettingsBrowser()
		if title := connectors.BrowserTool(name); title != name {
			name = locales.Quoted(title)
		}
	}
	return locales.StepToolOf(name, server)
}

// deed 把引擎写成「工具: 摘要」的一句话换成界面的说法。后台命令没有工具名，原样。
func deed(s string) string {
	tool, rest, _ := strings.Cut(s, ": ")
	if v, ok := verbs[tool]; ok {
		return strings.TrimSpace(v + " " + rest)
	}
	if strings.HasPrefix(tool, "mcp__") {
		return strings.TrimSpace("用 " + plug(tool) + " " + rest)
	}
	return s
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

// notice 是应用自己说的话，配上界面的样子。
func notice(e *chat.Entry, n engine.Notice) {
	e.Kind, e.Notice, e.Text = chat.Notice, chat.NoticeInfo, sentence(n)
	switch n.Kind {
	case engine.NoticeStopped:
		e.Notice, e.Detail = chat.NoticeStopped, locales.NoticeStoppedNothing()
		if len(n.Did) > 0 {
			e.Detail = deeds(n.Did, locales.NoticeStoppedDid, locales.NoticeStoppedDidLast)
		}
	case engine.NoticeNotStopped:
		e.Notice = chat.NoticeError
		if len(n.Did) > 0 {
			e.Detail = deeds(n.Did, locales.NoticeNotStoppedDid, locales.NoticeNotStoppedDidLast)
		}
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
	case engine.NoticeOverLimit, engine.NoticeWatchLost, engine.NoticeWatchLoop:
		e.Notice = chat.NoticeError
	case engine.NoticeMemory:
		if n.Memory == nil {
			break
		}
		if n.Memory.Quote != "" {
			e.Detail = locales.Quoted(n.Memory.Quote)
		}
		e.Undo = !n.Memory.Undone
	}
}

// problems 是引擎说的毛病在界面上叫什么。
var problems = map[engine.Problem]health.Problem{
	engine.NotInstalled: health.Missing, engine.UnknownVersion: health.Unfamiliar, engine.Broken: health.Broken,
	engine.SignedOut: health.SignedOut, engine.OutOfCredit: health.OutOfCredit, engine.Offline: health.Offline,
	engine.NoMemory: health.NoMemory, engine.ModelError: health.ModelError,
	engine.RateLimited: health.RateLimited, engine.ServerError: health.ServerError, engine.WhaleBroken: health.WhaleBroken,
	engine.LogUploaded: health.Uploaded, engine.NoWebSearch: health.NoSearch,
	engine.SkillMissing: health.NoSkill, engine.ConnectorMissing: health.NoConnector,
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
	{engine.ErrNoThread, locales.ErrorNoThread},
	{engine.ErrRootUnfinished, locales.ErrorUnfinished},
	{engine.ErrOldSystem, locales.ErrorOldSystem},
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
	{engine.ErrTaskOver, locales.ErrorTaskOver},
	{engine.ErrOverLimit, locales.ErrorOverLimit},
	{engine.ErrLimits, locales.ErrorLimits},
	{task.ErrNotFound, locales.ErrorTaskGone},
	{routine.ErrNotFound, locales.ErrorRoutineGone},
	{routine.ErrEmpty, locales.ErrorRoutineEmpty},
	{routine.ErrTimezone, locales.ErrorZone},
	{routine.ErrTrigger, locales.ErrorTrigger},
	{routine.ErrCron, locales.ErrorCron},
	{routine.ErrTooOften, locales.ErrorTooOften},
	{routine.ErrPast, locales.ErrorPast},
	{routine.ErrTokenCap, locales.ErrorCap},
	{routine.ErrStaleAfter, locales.ErrorStale},
	{routine.ErrTooMany, locales.ErrorTooMany},
	{routine.ErrRunActive, locales.ErrorRunActive},
	{whale.ErrNameTaken, locales.ErrorWhaleName},
	{whale.ErrEmptyName, locales.ErrorWhaleNameless},
	{whale.ErrPrimaryWhale, locales.ErrorMainWhale},
	{whale.ErrWhaleNotFound, locales.ErrorWhaleGone},
	{whale.ErrMessageNotFound, locales.ErrorMessageGone},
	{whale.ErrBadState, locales.ErrorNoResend},
	{approval.ErrDecided, locales.ErrorDecided},
	{approval.ErrNotFound, locales.ErrorAskGone},
	{approval.ErrNoAnswer, locales.ErrorNoAnswer},
	{approval.ErrReapproved, locales.ErrorReapproved},
	{memory.ErrOverBudget, locales.ErrorMindFull},
	{memory.ErrExternal, locales.ErrorMindOutside},
	{memory.ErrUnconfirmed, locales.ErrorMindUnconfirmed},
	{memory.ErrSuperseded, locales.ErrorSuperseded},
	{memory.ErrConflict, locales.ErrorConflict},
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
	return err
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// bare 去掉一行里的 Markdown 记号，给列表用。
func bare(s string) string {
	s = strings.TrimLeft(strings.NewReplacer("**", "", "`", "").Replace(s), "#> ")
	return oneLine(s)
}
