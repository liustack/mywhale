package live

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/engine"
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

// verbs 是每个工具做的是哪一类事。
var verbs = map[string]chat.Deed{
	"bash": chat.DeedRun, "read": chat.DeedRead, "read_image": chat.DeedLook, "write": chat.DeedWrite, "edit": chat.DeedChange, "apply_patch": chat.DeedChange,
	"grep": chat.DeedSearch, "glob": chat.DeedFind, "web_fetch": chat.DeedOpen, "web_search": chat.DeedWeb,
	"job_output": chat.DeedJobs, "job_list": chat.DeedJobs, "job_kill": chat.DeedKill,
	ours + "memory_search": chat.DeedRecall, ours + "memory_write": chat.DeedRemember, ours + "memory_update": chat.DeedCorrect,
	ours + "history_search": chat.DeedHistory, ours + "history_read": chat.DeedHistory,
	ours + "task_start": chat.DeedTask, ours + "task_list": chat.DeedTasks, ours + "task_progress": chat.DeedProgress, ours + "task_finish": chat.DeedFinish,
	ours + "routine_create": chat.DeedRoutineNew, ours + "routine_list": chat.DeedRoutines, ours + "routine_update": chat.DeedRoutineChange,
	ours + "routine_run_now": chat.DeedRoutineRun, ours + "routine_delete": chat.DeedRoutineDelete,
	ours + "whale_list": chat.DeedWhales, ours + "whale_ask": chat.DeedAskWhale, ours + "whale_propose": chat.DeedPropose,
	ours + "present": chat.DeedPresent, ours + "folder_request": chat.DeedFolder,
	"skill": chat.DeedSkill, ours + "skill_list": chat.DeedSkills, ours + "skill_draft": chat.DeedDraft, "cua_run_code": chat.DeedComputer,
}

// deedOf 是一步工具动作是哪一类事、对着什么。不认识的工具照它的名字说，不猜。
func deedOf(tool, summary string, args json.RawMessage) (do chat.Deed, object string) {
	if tool == "apply_patch" {
		if files := patched(args); len(files) > 0 {
			summary = strings.Join(files, "、")
		}
	}
	if v, ok := verbs[tool]; ok {
		return v, summary
	}
	return chat.DeedUse, strings.TrimSpace(plug(tool) + " " + summary)
}

// plug 把外面的工具在 dsh 里的名字写成谁的哪一个，不是外面的照旧。
func plug(tool string) string {
	rest, ok := strings.CutPrefix(tool, "mcp__")
	server, name, split := strings.Cut(rest, "__")
	if !ok || !split {
		return tool
	}
	if server == "browser" { // 和设置里叫一样的名字，才知道去改哪一个
		server = "浏览器"
		if title := connectors.BrowserTool(name); title != name {
			name = "「" + title + "」"
		}
	}
	return server + " 里的 " + name
}

// deed 把引擎写成「工具: 摘要」的一句话换成界面的说法。后台命令没有工具名，原样。
func deed(s string) string {
	tool, rest, _ := strings.Cut(s, ": ")
	if v, ok := verbs[tool]; ok {
		return strings.TrimSpace(v.Word() + " " + rest)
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

// deeds 把做过的几步串成一句，when 是什么时候之前。多了只说最后几步。
func deeds(when string, list []string) string {
	if len(list) > maxDeeds {
		when, list = when+"最后几步", list[len(list)-maxDeeds:]
	}
	out := make([]string, len(list))
	for i, s := range list {
		tool, rest, _ := strings.Cut(s, ": ")
		switch tool {
		case "read", "read_image", "write", "edit":
			s = tool + ": " + filepath.Base(rest)
		}
		out[i] = deed(s)
		if r := []rune(out[i]); len(r) > deedRunes {
			out[i] = string(r[:deedRunes]) + "…"
		}
	}
	return when + "：" + strings.Join(out, "、")
}

// notice 是应用自己说的话。认得的配上界面的样子，不认得的原样说出来。
func notice(e *chat.Entry, m engine.Message) {
	n := m.Notice
	e.Kind, e.Notice, e.Text = chat.Notice, chat.NoticeInfo, m.Text
	switch n.Kind {
	case engine.NoticeStopped:
		e.Notice, e.Text, e.Detail = chat.NoticeStopped, "已停", "停之前还没动手"
		if len(n.Did) > 0 {
			e.Detail = deeds("停之前", n.Did)
		}
	case engine.NoticeNotStopped:
		e.Notice = chat.NoticeError
		if len(n.Did) > 0 {
			e.Detail = deeds("叫停之前", n.Did)
		}
	case engine.NoticeCutOff, engine.NoticeUndelivered, engine.NoticeUnsure:
		e.Notice = chat.NoticeError
	case engine.NoticeFailed:
		e.Notice = chat.NoticeError
		switch n.Problem {
		case engine.Offline:
			e.Notice = chat.NoticeOffline
		case engine.TooLong:
			e.Notice, e.Text, e.Cut = chat.NoticeInfo, "写到长度上限，停在这里了", true
		}
	case engine.NoticeOverruled:
		e.Notice, e.Text, e.Detail = chat.NoticeAlarm, "你批准了，DeepSeek Harness 却没让它做", deed(n.Detail)
	case engine.NoticeUnapproved:
		e.Notice, e.Text, e.Detail = chat.NoticeAlarm, "没经你同意就动手了，已经叫停", deed(n.Detail)
	case engine.NoticeOverLimit, engine.NoticeWatchLost, engine.NoticeWatchLoop:
		e.Notice = chat.NoticeError
	case engine.NoticePreApproved:
		e.Text = "你批准过一模一样的动作，直接放行了：" + deed(n.Detail)
	case engine.NoticeMemory:
		if n.Memory.Quote != "" {
			e.Detail = "「" + n.Memory.Quote + "」"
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

// told 是说给用户听的错，原来的错还在里面。
type told struct {
	text string
	err  error
}

func (t told) Error() string { return t.text }
func (t told) Unwrap() error { return t.err }

// said 是用户自己能明白、能改正的那些错的说法。
var said = []struct {
	err  error
	text string
}{
	{engine.ErrClosed, "还没准备好，稍等一下再试"},
	{engine.ErrNotLast, "只有最后一句能改"},
	{engine.ErrEmpty, "还没写字"},
	{engine.ErrStillRunning, "它起的命令停不掉，先别删"},
	{engine.ErrOwnFolder, "这个文件夹里有应用自己的记录，换个小一点的"},
	{engine.ErrFolder, "找不到这个文件夹"},
	{engine.ErrOneAnswer, "这个问题只能选一个"},
	{engine.ErrTaskGoesOn, "这件事还在做，不用再批准"},
	{engine.ErrNoThread, "这一条下面不能另开一串"},
	{engine.ErrRootUnfinished, "等它写完再在下面说"},
	{engine.ErrOldSystem, "要 macOS 14 或更新，才能让它操作电脑"},
	{skill.ErrContent, "有一格填得不对，或者内容太长"},
	{skill.ErrNameTaken, "已经有一个技能用这个短名了"},
	{skill.ErrSource, "要从同一条对话里挑"},
	{skill.ErrDraftState, "这份草稿已经定过了，或者还没写好"},
	{skill.ErrChanged, "那个技能后来又改过，这份草稿对不上了"},
	{skill.ErrNotFound, "这个技能不在了"},
	{connector.ErrSecretLeft, "已经做好了，只是旧密钥没能从钥匙串里删掉"},
	{connector.ErrPlainSecret, "密钥要单独放一格，勾上「密钥」，不能写在命令、网址或普通的格子里"},
	{connector.ErrInsecure, "密钥只发给 https 的网址，或者这台电脑自己"},
	{connector.ErrDefinition, "有一格填得不对，检查一下名字、地址和每一格的名称"},
	{connector.ErrSecretNotFound, "有一格密钥还没填"},
	{connector.ErrNameTaken, "已经有一个连接器用这个短名了"},
	{connector.ErrChanged, "试的时候它又改了，再试一次"},
	{connector.ErrNotFound, "这个连接器或工具不在了"},
	{engine.ErrTaskOver, "这件长活已经结束了"},
	{engine.ErrOverLimit, "花到上限了，放宽一点再接着做"},
	{engine.ErrLimits, "上限要大于 0"},
	{task.ErrNotFound, "这件长活不在了"},
	{routine.ErrNotFound, "这件例行任务不在了"},
	{routine.ErrEmpty, "名字和要做的事都要写"},
	{routine.ErrTimezone, "不认识这个时区"},
	{routine.ErrTrigger, "什么时候做，选一样填好"},
	{routine.ErrCron, "看不懂这个时间"},
	{routine.ErrTooOften, "太勤了，至少隔 5 分钟"},
	{routine.ErrPast, "这个时间已经过了"},
	{routine.ErrTokenCap, "上限不能小于 0"},
	{routine.ErrStaleAfter, "至少过 1 分钟才算过期"},
	{routine.ErrTooMany, "它已经有 50 件例行任务了，先删几件"},
	{routine.ErrRunActive, "上一次还没做完"},
	{whale.ErrNameTaken, "已经有一头叫这个名字了"},
	{whale.ErrEmptyName, "还没起名字"},
	{whale.ErrPrimaryWhale, "主鲸鱼不能删"},
	{whale.ErrWhaleNotFound, "这头鲸鱼不在了"},
	{whale.ErrMessageNotFound, "这一条不在了"},
	{whale.ErrBadState, "这一条现在不用重发"},
	{approval.ErrDecided, "已经定过了"},
	{approval.ErrNotFound, "这件事不在了"},
	{approval.ErrNoAnswer, "还没写回答"},
	{approval.ErrReapproved, "已经再批准过了"},
	{memory.ErrOverBudget, "时时记着的放不下了，先去掉几条"},
	{memory.ErrExternal, "从外面的内容里记下的，不能时时记着"},
	{memory.ErrUnconfirmed, "它自己推断的，先确认再让它时时记着"},
	{memory.ErrSuperseded, "这条已经换成新的了"},
	{memory.ErrConflict, "后来又改过，撤销不了"},
	{memory.ErrEmptyContent, "还没写字"},
	{memory.ErrNotFound, "这条记忆不在了"},
	{memory.ErrDeleted, "这条已经忘掉了"},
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
