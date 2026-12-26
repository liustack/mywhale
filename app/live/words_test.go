package live

import (
	"testing"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/tools/toolname"
)

// 给鲸鱼的每一个工具都要有说法。加了工具忘了配，原名就会漏到界面上。
func TestEveryToolOfAWhaleHasWords(t *testing.T) {
	names := append([]string(nil), harness.Tools...)
	for _, set := range tools.Sets {
		for _, name := range tools.Names(set) {
			names = append(names, toolname.In(string(set), name))
		}
	}
	for _, name := range names {
		if _, ok := verbOf(name); !ok {
			t.Errorf("工具 %s 没有说法", name)
		}
	}
}

// 停下以后说做过什么，不把工具在 dsh 里的名字端给用户。认不出的也一样。
func TestStepsBeforeAStopNameNoTool(t *testing.T) {
	for _, c := range []struct {
		name   string
		did    []string
		zh, en string
	}{
		{"asked", []string{"ask_user_question", "ask_user_question"}, "在这之前：问你、问你", "Before that: Ask you, Ask you"},
		{"unknown", []string{"present_plan", "present_plan: a.md"}, "在这之前：用别的工具、用别的工具 a.md", "Before that: Use another tool, Use another tool a.md"},
	} {
		o := engine.Outcome{Title: "T", Phase: task.Interrupted, Why: &engine.Notice{Kind: engine.NoticeFailed, Problem: engine.Offline, Did: c.did}}
		both(t, c.name, func() string {
			var e chat.Entry
			outcome(&e, o)
			return e.Detail
		}, c.zh, c.en)
	}
}

// 认得的工具，审批卡片的标题也说成话。
func TestApprovalCardSaysWhatAKnownToolDoes(t *testing.T) {
	l := &Live{}
	both(t, "web_fetch", func() string { return l.lay(engine.Ask{Tool: "web_fetch"}, false).Title }, "打开", "Open")
}
