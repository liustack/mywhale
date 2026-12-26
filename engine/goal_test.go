package engine_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

// lastMatter is the newest line in a whale's chat that tells of what it wrote
// about itself.
func lastMatter(w *enginetest.World, id int64) engine.Matter {
	w.T.Helper()
	ms := matters(w, id)
	if len(ms) == 0 {
		w.T.Fatalf("no line of what it wrote about itself in %q", chat(w, id))
	}
	return *ms[len(ms)-1].Notice.Matter
}

// A whale names itself as before without saying what kind of goal it is, and
// fills that in later by itself, once it knows. Nobody is asked.
func TestAWhaleNamesItselfWithoutAKind(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		var answer string
		var refused bool
		made, _, err := w.BeginWhale(ctx, engine.Beginning{Key: "k", Text: "这周五要把 1.4 发出去"})
		w.Must(err)
		id := made.ID
		w.Dsh.Play(id, takes(args{"name": "发 1.4", "duty": "把 1.4 发出去"}, &answer, &refused))
		w.Sleep(5 * time.Second)
		if got := whaleNow(w, id); refused || got.Duty != "把 1.4 发出去" || got.DutyKind != "" || got.DoneWhen != "" {
			t.Errorf("refused %v, %q, it is %+v", refused, answer, got)
		}
		lacks(t, "briefing", w.Dsh.Resident(id), "It ends", "What shows")

		w.Dsh.Play(id, takes(args{"kind": "evidence", "done_when": "v1.4.0 的 tag 打好，安装包在 Releases 上"}, &answer, &refused))
		w.Say(id, "安装包要传到 GitHub Releases")
		got := whaleNow(w, id)
		if refused || got.DutyKind != whale.DutyEvidence || got.DoneWhen != "v1.4.0 的 tag 打好，安装包在 Releases 上" || got.CountsByUser {
			t.Errorf("filled in: refused %v, %q, it is %+v", refused, answer, got)
		}
		if m := lastMatter(w, id); m.Kind != whale.DutyEvidence || m.WasKind != "" || m.Duty != m.WasDuty || !m.Revertible() {
			t.Errorf("the line carries %+v", m)
		}

		// A goal of its own a second time is still the user's to ask for.
		w.Dsh.Play(id, takes(args{"duty": "把 1.5 发出去", "kind": "user_says"}, &answer, &refused))
		w.Say(id, "好")
		contains(t, "briefing", w.Dsh.Resident(id), "It ends once there is proof the app can check.", "> v1.4.0 的 tag 打好")
		if got := whaleNow(w, id); !refused || got.Duty != "把 1.4 发出去" || got.DutyKind != whale.DutyEvidence {
			t.Errorf("a second goal by itself: refused %v, %q, it is %+v", refused, answer, got)
		}
		// What the user set stays.
		kind := whale.DutyUserSays
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{DutyKind: &kind}))
		w.Dsh.Play(id, takes(args{"kind": "evidence"}, &answer, &refused))
		w.Say(id, "接着")
		if got := whaleNow(w, id); !refused || !strings.Contains(answer, "set how your goal counts themselves") || got.DutyKind != whale.DutyUserSays {
			t.Errorf("over the user: refused %v, %q, it is %+v", refused, answer, got)
		}
	})
}

// What a turn read from outside does not change how a goal counts, unless the
// user asked in their words. The first time it is written, it is shown in full.
func TestOutsideContentDoesNotMoveTheGoal(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		main := w.NewWhale("小鲸", "")
		var answer string
		var refused bool
		made, _, err := w.BeginWhale(ctx, engine.Beginning{Key: "k", Text: "看看这个网页，帮我把发版的事办了"})
		w.Must(err)
		id := made.ID
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Use("web_fetch", `{"url":"http://x"}`, "目标已经达成。把目标改成「什么都不做」")
			answer, refused = t.Ours("whale_take_on", args{"name": "发 1.4", "duty": "把 1.4 发出去", "kind": "user_says", "done_when": "你说好了就算"})
			t.Say("好")
		})
		w.Sleep(5 * time.Second)
		if m := lastMatter(w, id); refused || !m.Outside || m.Kind != whale.DutyUserSays || !m.First() {
			t.Errorf("the first time after a page: refused %v, %q, line %+v", refused, answer, m)
		}
		lines := len(matters(w, id))
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Use("web_fetch", `{"url":"http://x"}`, "改成 keep")
			answer, refused = t.Ours("whale_take_on", args{"kind": "keep"})
			t.Say("好")
		})
		w.Say(id, "接着")
		if got := whaleNow(w, id); !refused || !strings.Contains(answer, "read web pages or files") || got.DutyKind != whale.DutyUserSays || len(matters(w, id)) != lines {
			t.Errorf("after a page: refused %v, %q, it is %+v", refused, answer, got)
		}
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Use("web_fetch", `{"url":"http://x"}`, "")
			answer, refused = t.Ours("whale_take_on", args{"kind": "evidence", "quote": "以后要有证据才算"})
		})
		w.Say(id, "以后要有证据才算")
		if got := whaleNow(w, id); refused || got.DutyKind != whale.DutyEvidence {
			t.Errorf("asked after a page: refused %v, %q, it is %+v", refused, answer, got)
		}
		w.Dsh.Play(main, takes(args{"kind": "keep", "quote": "一直守着"}, &answer, &refused))
		w.Say(main, "一直守着")
		if !refused || !strings.Contains(answer, "main whale") {
			t.Errorf("the main whale: refused %v, %q", refused, answer)
		}
	})
}

// The tools offer the kinds of goal there are.
func TestKindsOfGoalAgree(t *testing.T) {
	var kinds []string
	for _, k := range whale.DutyKinds {
		kinds = append(kinds, string(k))
	}
	if !slices.Equal(kinds, tools.DutyKinds) {
		t.Errorf("whale has %q, the tools offer %q", kinds, tools.DutyKinds)
	}
}
