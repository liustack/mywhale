package engine_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/task"
)

// gitFolder is a repository that a test commits in.
type gitFolder string

func (w gitFolder) env(at time.Time) []string {
	stamp := strconv.FormatInt(at.Unix(), 10) + " +0000"
	return append(os.Environ(), "GIT_COMMITTER_DATE="+stamp, "GIT_AUTHOR_DATE="+stamp)
}

func (w gitFolder) commit(at time.Time, subject string) {
	cmd := exec.Command("git", "-C", string(w), "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", subject)
	cmd.Env = w.env(at)
	if out, err := cmd.CombinedOutput(); err != nil {
		panic(string(out))
	}
}

// bash has a task run a command, and do is what that comes to.
func bash(t *enginetest.Turn, command string, do func(), output string, ok bool) {
	raw, err := json.Marshal(args{"command": command})
	if err != nil {
		panic(err)
	}
	call := t.Call("bash", string(raw))
	do()
	if ok {
		t.Return(call, output)
	} else {
		t.ReturnUnproven(call, output)
	}
}

func kinds(k engine.Task) string {
	var out []string
	for _, e := range k.Evidence {
		s := string(e.Kind)
		if !e.Verified {
			s += "!"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// What a task in a repository did shows with its result, as the application saw
// it. What it only says it did does not.
func TestWhatATaskDidInARepositoryIsShown(t *testing.T) {
	nothing := func() {}
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		code := repo(t)
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{code}}))
		git := gitFolder(code)
		k := startIn(w, id, "修登录", code, func(t *enginetest.Turn) {
			bash(t, "git commit -m fix", func() { t.Pause(2 * time.Second); git.commit(time.Now(), "fix login"); t.Pause(time.Second) }, "", true)
			t.Pause(time.Minute)
			git.commit(time.Now(), "by the user meanwhile")
			t.Pause(time.Minute)
			bash(t, "go test ./...", nothing, "ok  \ta\t0.1s\nok  \tb\t0.1s\n", true)
			bash(t, "gh pr create --fill", nothing, "https://github.com/me/app/pull/4\n", true)
			t.Done("提交了 5 次，测试过了 300 个，PR 也合了", evidence{"kind": "command", "command": "go test ./...", "output": "ok"})
		}, func(t *enginetest.Turn) {
			bash(t, "npm test", nothing, "Tests:       1 failed, 2 passed, 3 total\n[exit code: 1]", false)
			t.Done("也好了", evidence{"kind": "file", "path": write(t, "b.txt", "x")})
		})
		w.Sleep(time.Hour)
		k = phase(t, w, k.ID, engine.TaskVerified)
		if kinds(k) != "tests pull_request commits" {
			t.Fatalf("evidence: %s\n%s", kinds(k), strings.Join(w.TaskLines(k.ID), "\n"))
		}
		if e := k.Evidence; e[0].Tests.Passed != 2 || e[0].Found || e[1].Pull.Number != 4 || !e[1].Found || len(e[2].Commits) != 1 || e[2].Commits[0].Subject != "fix login" {
			t.Errorf("evidence: %+v %+v %+v", e[0], e[1], e[2])
		}

		// Tests that failed at the end keep the next round from being called done.
		_, err := w.TellTask(ctx, k.ID, engine.Outgoing{Key: "more", Text: "还有前端"})
		w.Must(err)
		w.Sleep(time.Hour)
		k = phase(t, w, k.ID, engine.TaskClaimed)
		if kinds(k) != "file pull_request tests!" || k.Evidence[2].Reason != task.ReasonTestsFailed {
			t.Errorf("evidence of the next round: %s %+v", kinds(k), k.Evidence)
		}
		w.Say(id, "怎么样")
		told := w.Dsh.Chat(id)
		contains(t, "what the whale is told", told[len(told)-1].Text, "npm test (tests failed)")
	})
}
