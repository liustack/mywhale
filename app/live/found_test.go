package live

import (
	"reflect"
	"strings"
	"testing"

	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/task"
)

// 证据没过的每个原因、PR 的每种样子都说得出来，两种语言都是，不说成一样。
func TestEveryPieceOfEvidenceHasWords(t *testing.T) {
	for _, tag := range apptest.Languages {
		apptest.In(t, tag)
		for name, words := range map[string]func(code string) string{
			"Reason": func(code string) string {
				return (&Live{}).proof(engine.TaskEvidence{Kind: task.EvidenceFile, Path: "/a.md", Reason: task.Reason(code)}, "/").Detail
			},
			"PullState": func(code string) string { return pullState(task.PullState(code)) },
		} {
			seen := map[string]string{}
			for _, code := range enginetest.CodesOf(t, "task", name) {
				got := words(code)
				if strings.TrimSpace(got) == "" || got == words(later) || seen[got] != "" || tag == "en" && han.MatchString(got) {
					t.Errorf("%s：%s 的 %q 说成 %q", tag, name, code, got)
				}
				seen[got] = code
			}
			if got := words(later); !strings.Contains(got, later) || got == later {
				t.Errorf("%s：不认识的 %s 说成 %q", tag, name, got)
			}
		}
	}
}

// 应用自己找到的几样怎么写：数字是它数出来的，数不出来就照实说。
func TestWhatTheAppFoundInWords(t *testing.T) {
	apptest.In(t, "zh-Hans")
	tests := func(n task.Tests, ok bool) engine.TaskEvidence {
		e := engine.TaskEvidence{Kind: task.EvidenceTests, Excerpt: "npm test\n", Tests: &n, Verified: ok}
		if !ok {
			e.Reason = task.ReasonTestsFailed
		}
		return e
	}
	for _, c := range []struct {
		e    engine.TaskEvidence
		want tasks.Evidence
	}{
		{tests(task.Tests{Passed: 12}, true), tasks.Evidence{Kind: tasks.Tests, Title: "npm test", Detail: "12 项过了", State: "过了", Verified: true}},
		{tests(task.Tests{Passed: 10, Failed: 2, Skipped: 1}, false), tasks.Evidence{Kind: tasks.Tests, Title: "npm test", Detail: "2 项没过，10 项过了，跳过 1 项", State: "没过"}},
		{tests(task.Tests{Passed: 40, Packages: true, Stale: true}, true), tasks.Evidence{Kind: tasks.Tests, Title: "npm test", Detail: "40 个包过了，之后又改过文件", State: "过了", Verified: true}},
		{tests(task.Tests{}, false), tasks.Evidence{Kind: tasks.Tests, Title: "npm test", Detail: "没跑出结果", State: "没过"}},
		{engine.TaskEvidence{Kind: task.EvidencePull, URL: "https://github.com/me/app/pull/4", Pull: &task.Pull{Number: 4, State: task.PullOpen}, Verified: true},
			tasks.Evidence{Kind: tasks.Pull, Title: "PR #4", Detail: "me/app", State: "做完时还开着", URL: "https://github.com/me/app/pull/4", Verified: true}},
		{engine.TaskEvidence{Kind: task.EvidenceCommits, Commits: []task.Commit{{Hash: "4f1c2ab99", Subject: "fix login"}, {Hash: "0", Subject: "add tests"}}, Verified: true},
			tasks.Evidence{Kind: tasks.Commits, Title: "2 个提交", Detail: "fix login、add tests", State: "4f1c2ab", Verified: true}},
	} {
		if got := (&Live{}).proof(c.e, "/"); !reflect.DeepEqual(got, c.want) {
			t.Errorf("写成 %+v\n应当 %+v", got, c.want)
		}
	}
}

// 卡片上 PR 在最前，再是交出来的东西，测试和提交在后面。
func TestTheOrderOfEvidence(t *testing.T) {
	got := (&Live{}).proofs([]engine.TaskEvidence{
		{Kind: task.EvidenceTests, Tests: &task.Tests{Passed: 1}, Verified: true}, {Kind: task.EvidenceFile, Path: "/a.md", Verified: true}, {Kind: task.EvidenceCommand, Excerpt: "make", Verified: true},
		{Kind: task.EvidenceCommits, Commits: []task.Commit{{Hash: "4f1c2ab99"}}, Verified: true}, {Kind: task.EvidencePull, Pull: &task.Pull{Number: 4}, Verified: true}}, "/")
	var kinds []string
	for _, e := range got {
		kinds = append(kinds, e.Kind)
	}
	if want := "pull_request file command tests commits"; strings.Join(kinds, " ") != want {
		t.Errorf("次序是 %q，应当是 %q", kinds, want)
	}
}
