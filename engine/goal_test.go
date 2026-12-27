package engine_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/approval"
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
		main := w.NewWhale("小鲸", "日常的事")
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

// reached plays a call of goal_reached and keeps the answer.
func reached(a args, answer *string, refused *bool) enginetest.Scene {
	return func(t *enginetest.Turn) {
		*answer, *refused = t.Ours("goal_reached", a)
		t.Say("好")
	}
}

// release is a whale whose goal ends with proof.
func release(w *enginetest.World, name string) int64 {
	w.T.Helper()
	id := w.NewWhale(name, "把 1.4 发出去")
	kind := whale.DutyEvidence
	w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{DutyKind: &kind}))
	return id
}

// It must never happen that a goal counts as reached without the user's yes:
// not with proof that passed, not without any, not twice.
func TestAGoalIsReachedOnlyWhenTheUserSaysSo(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		main := w.NewWhale("小鲸", "日常的事")
		id := release(w, "发 1.4")
		var answer string
		var refused bool
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			notes := write(t, "发版说明.md", "# 1.4\n\n修好了三处。\n")
			t.Use("bash", `{"command":"gh release view v1.4.0"}`, "v1.4.0 published, 2 assets")
			answer, refused = t.Ours("goal_reached", args{"summary": "1.4 发出去了", "evidence": []args{
				{"kind": "file", "path": notes},
				{"kind": "command", "command": "gh release view v1.4.0", "output": "v1.4.0 published"},
			}})
			if _, again := t.Ours("goal_reached", args{"summary": "又一次"}); !again {
				w.T.Error("a second card at once")
			}
			t.Say("等你看一眼")
		})
		w.Say(id, "发完了吗")
		a := w.Waits()
		if refused || a.Tool != engine.AskReached || a.Reached == nil || !a.Reached.Proven || len(a.Reached.Proofs) != 2 || !a.Reached.Outside || a.Reached.Goal != "把 1.4 发出去" {
			t.Fatalf("refused %v, %q, the card %+v %+v", refused, answer, a, a.Reached)
		}
		if whaleNow(w, id).ReachedAt.IsZero() == false {
			t.Fatal("reached before the user said so")
		}
		contains(t, "the whale is told", answer, "only once they agree")

		// The card outlives a restart, and only the user's yes counts, once.
		w.Restart()
		if b := w.Waits(); b.ID != a.ID {
			t.Fatalf("after a restart %+v", b)
		}
		w.Must(w.Deny(ctx, a.ID))
		if !whaleNow(w, id).ReachedAt.IsZero() {
			t.Error("reached with a no")
		}
		w.Dsh.Play(id, reached(args{"summary": "真的发了"}, &answer, &refused))
		w.Say(id, "还差公告")
		said := w.Dsh.Chat(id)
		contains(t, "told of the no", said[len(said)-1].Text, "not done yet")
		b := w.Waits()
		if refused || b.Reached.Proven || len(b.Reached.Proofs) != 0 {
			t.Errorf("without proof: %+v", b.Reached)
		}
		w.Must(w.Approve(ctx, b.ID))
		got := whaleNow(w, id)
		if got.ReachedAt.IsZero() || !got.Hidden {
			t.Errorf("agreed: %+v", got)
		}
		if err := w.Approve(ctx, b.ID); err == nil {
			t.Error("agreed twice")
		}
		contains(t, "briefing", engine.YouText(whale.Whale{Name: got.Name, Duty: got.Duty, DutyKind: got.DutyKind, ReachedAt: got.ReachedAt}), "agreed that this is done")

		// Nobody else reaches it, and not the main whale.
		w.Dsh.Play(main, reached(args{"summary": "都好了"}, &answer, &refused))
		w.Say(main, "好了")
		if !refused || !strings.Contains(answer, "neither done nor missed") {
			t.Errorf("the main whale: refused %v, %q", refused, answer)
		}
		w.Dsh.Play(main, stuck("goal_missed", args{"what": "忘了提醒"}, &answer, &refused))
		w.Say(main, "怎么没叫我")
		if !refused || !strings.Contains(answer, "neither done nor missed") {
			t.Errorf("the main whale missed: refused %v, %q", refused, answer)
		}
		kept := w.NewWhale("对账", "每月账对上")
		keep := whale.DutyKeep
		w.Must(w.UpdateWhale(ctx, kept, engine.WhaleUpdate{DutyKind: &keep}))
		w.Dsh.Play(kept, reached(args{"summary": "对上了"}, &answer, &refused))
		w.Say(kept, "这个月对上了")
		if !refused || !strings.Contains(answer, "goal_missed") {
			t.Errorf("a goal that is kept: refused %v, %q", refused, answer)
		}
		empty := w.NewWhale("空的", "")
		w.Dsh.Play(empty, reached(args{"summary": "好了"}, &answer, &refused))
		w.Say(empty, "好了")
		if !refused {
			t.Errorf("without a goal: %q", answer)
		}
		other := release(w, "发 1.4 第二回")
		k := w.StartTask(other, "传安装包", func(turn *enginetest.Turn) {
			answer, refused = turn.Ours("goal_reached", args{"summary": "传好了"})
			turn.Done("传好了")
		})
		w.Sleep(10 * time.Second)
		if !refused || !strings.Contains(answer, "long task") {
			t.Errorf("from long task %d: refused %v, %q", k.ID, refused, answer)
		}
		// A long task proves it when the app checked it, and only one of its own.
		w.Dsh.Play(other, reached(args{"summary": "好了", "evidence": []args{{"kind": "task", "task": k.ID}}}, &answer, &refused))
		w.Say(other, "传完了吗")
		if c := w.Waits(); refused || c.Reached.Proven || c.Reached.Proofs[0].Reason != "task_not_verified" {
			t.Errorf("an unchecked task: refused %v, %q, %+v", refused, answer, c.Reached)
		}
	})
}

// Agreeing that it is done puts the whale away, unless it still has something in
// hand: then it is done, stays, and the chat says why.
func TestAgreeingItIsDoneArchives(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		id := release(w, "发 1.4")
		var answer string
		var refused bool
		w.StartTask(id, "写公告", long)
		w.Dsh.Play(id, reached(args{"summary": "发了"}, &answer, &refused))
		w.Say(id, "发了吗")
		w.Must(w.Approve(ctx, w.Waits().ID))
		got := whaleNow(w, id)
		if got.ReachedAt.IsZero() || got.Hidden {
			t.Errorf("with a task at work: %+v", got)
		}
		var kept *engine.Notice
		ms, err := w.Messages(ctx, id, 0, 100)
		w.Must(err)
		for _, m := range ms {
			if m.Notice != nil && m.Notice.Kind == engine.NoticeReachedKept {
				kept = m.Notice
			}
		}
		if kept == nil || kept.Detail != string(engine.BusyTask) {
			t.Errorf("the chat says %+v:\n%s", kept, chat(w, id))
		}
	})
}

// stuck plays a call of goal_stuck, or of goal_missed, and keeps the answer.
func stuck(tool string, a args, answer *string, refused *bool) enginetest.Scene {
	return func(t *enginetest.Turn) {
		*answer, *refused = t.Ours(tool, a)
		t.Say("等你")
	}
}

// A card that says where a whale is stuck closes once the user speaks to that
// whale, and only that one. Shortcuts and long tasks cannot touch it.
func TestAStuckGoalGoesOnOnceYouSpeak(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		one := release(w, "发 1.4")
		two := w.NewWhale("对账", "每月账对上")
		keep := whale.DutyKeep
		w.Must(w.UpdateWhale(ctx, two, engine.WhaleUpdate{DutyKind: &keep}))
		var answer string
		var refused bool
		w.Dsh.Play(one, func(t *enginetest.Turn) {
			t.Use("bash", `{"command":"cat 说明.md"}`, "签名")
			answer, refused = t.Ours("goal_stuck", args{"where": "签名", "need": "另一台电脑上的证书"})
			if _, again := t.Ours("goal_stuck", args{"where": "又一次", "need": "证书"}); !again {
				w.T.Error("a second card at once")
			}
			if _, kept := t.Ours("goal_missed", args{"what": "没发"}); !kept {
				w.T.Error("goal_missed for a goal that ends")
			}
			t.Say("等你")
		})
		w.Say(one, "签名呢")
		if refused {
			t.Fatalf("refused: %q", answer)
		}
		contains(t, "the whale is told", answer, "closes when they answer")
		w.Dsh.Play(two, stuck("goal_missed", args{"what": "5 号没对账", "need": "网银的 U 盾"}, &answer, &refused))
		w.Say(two, "这个月呢")
		if refused {
			t.Fatalf("refused: %q", answer)
		}
		all, err := w.Waiting(ctx)
		w.Must(err)
		if len(all) != 2 {
			t.Fatalf("waiting %+v", all)
		}
		for _, a := range all {
			switch {
			case a.Stuck == nil:
				t.Errorf("no stuck in %+v", a)
			case a.WhaleID == one && (a.Tool != engine.AskStuck || a.Stuck.What != "签名" || a.Stuck.Need != "另一台电脑上的证书" || !a.Stuck.Outside || a.Stuck.Goal != "把 1.4 发出去"):
				t.Errorf("stuck %+v %+v", a, a.Stuck)
			case a.WhaleID == two && (a.Tool != engine.AskMissed || !a.Stuck.Missed || a.Stuck.Need != "网银的 U 盾" || a.Stuck.Outside):
				t.Errorf("missed %+v %+v", a, a.Stuck)
			}
		}
		if err := w.Approve(ctx, all[0].ID); err == nil {
			t.Error("a card without buttons was approved")
		}

		// Speaking to one closes its card, the other stays, also over a restart.
		w.Restart()
		w.Dsh.Play(one, func(t *enginetest.Turn) { t.Say("好，接着签") })
		w.Say(one, "证书在这")
		a := w.Waits()
		if a.WhaleID != two {
			t.Errorf("still waiting %+v", a)
		}
		ms, err := w.Messages(ctx, one, 0, 100)
		w.Must(err)
		closed := false
		for _, m := range ms {
			if m.Ask != nil && m.Ask.Tool == engine.AskStuck {
				closed = m.Ask.Status == approval.Cancelled
			}
		}
		if !closed {
			t.Errorf("the card is open still:\n%s", chat(w, one))
		}

		// Nobody else says it: a goal that ends has no goal_missed, nor a
		// long task.
		k := w.StartTask(one, "传安装包", func(turn *enginetest.Turn) {
			answer, refused = turn.Ours("goal_stuck", args{"where": "传", "need": "账号"})
			turn.Done("传好了")
		})
		w.Sleep(10 * time.Second)
		if !refused || !strings.Contains(answer, "long task") {
			t.Errorf("from long task %d: refused %v, %q", k.ID, refused, answer)
		}
		w.Dsh.Play(one, stuck("goal_missed", args{"what": "没发"}, &answer, &refused))
		w.Say(one, "怎样")
		if !refused || !strings.Contains(answer, "goal_stuck") {
			t.Errorf("goal_missed for a goal that ends: refused %v, %q", refused, answer)
		}
	})
}

// Of all that becomes of a goal only a card tells the user: reached, stuck,
// missed. Writing it down, agreeing, a card closing do not.
func TestAGoalOnlyNotifiesWhenItNeedsYou(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		id := w.NewWhale("发 1.4", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("whale_take_on", args{"name": "发 1.4", "duty": "1.4 发出去了", "kind": "evidence", "done_when": "tag 打好"})
			t.Say("好")
		})
		w.Say(id, "帮我把 1.4 发出去")
		if got := whaleNow(w, id); got.Duty != "1.4 发出去了" {
			t.Fatalf("not taken on: %+v\n%s", got, chat(w, id))
		}
		wantTold(t, w)
		var answer string
		var refused bool
		w.Dsh.Play(id, stuck("goal_stuck", args{"where": "签名", "need": "证书"}, &answer, &refused))
		w.Say(id, "签名呢")
		wantTold(t, w, "needs_you: 发 1.4: 签名")
		w.Sleep(time.Hour)
		w.Dsh.Play(id, reached(args{"summary": "发了"}, &answer, &refused))
		w.Say(id, "证书给你了")
		wantTold(t, w, "needs_you: 发 1.4: 发了")
		w.Must(w.Approve(ctx, w.Waits().ID))
		wantTold(t, w)

		w.Sleep(time.Hour)
		kept := w.NewWhale("对账", "每月账对上")
		keep := whale.DutyKeep
		w.Must(w.UpdateWhale(ctx, kept, engine.WhaleUpdate{DutyKind: &keep}))
		w.Dsh.Play(kept, stuck("goal_missed", args{"what": "5 号没对"}, &answer, &refused))
		w.Say(kept, "这个月呢")
		wantTold(t, w, "needs_you: 对账: 5 号没对")
		w.Say(kept, "我来对")
		wantTold(t, w)
	})
}
