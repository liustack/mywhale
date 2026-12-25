package fake_test

import (
	"testing"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/whales"
)

func world(t *testing.T) *fake.World {
	t.Helper()
	return fake.New(func() time.Time { return time.Date(2026, 12, 25, 10, 24, 0, 0, time.UTC) }, 1000)
}

func last(w *fake.World, whale int64) chat.Entry {
	es := w.Services().Conversations.Entries(whale, 0, 1)
	return es[0]
}

func TestSendIsShownAtOnceThenDeliveredThenAnswered(t *testing.T) {
	w := world(t)
	if err := w.Services().Conversations.Send(fake.Newborn, chat.Draft{Text: "你好"}); err != nil {
		t.Fatal(err)
	}
	if e := last(w, fake.Newborn); e.Text != "你好" || e.Delivery != chat.Sending {
		t.Fatalf("刚发出去：得到 %q %q，期望「你好」 sending", e.Text, e.Delivery)
	}
	for range 2000 {
		w.Step()
	}
	es := w.Services().Conversations.Entries(fake.Newborn, 0, 10)
	if len(es) != 2 || es[0].Delivery != chat.Sent || es[1].Kind != chat.Whale || es[1].Writing {
		t.Fatalf("期望一句已送达的话和一条写完的回复，得到 %+v", es)
	}
}

func TestRefusedMessageStaysAndCanBeRetried(t *testing.T) {
	w := world(t)
	w.RefuseNext()
	c := w.Services().Conversations
	c.Send(fake.Newborn, chat.Draft{Text: "你好"})
	for range 30 {
		w.Step()
	}
	e := last(w, fake.Newborn)
	if e.Delivery != chat.Unsent {
		t.Fatalf("期望没发出去，得到 %q", e.Delivery)
	}
	c.Retry(fake.Newborn, e.ID)
	for range 30 {
		w.Step()
	}
	if got := c.Entries(fake.Newborn, 0, 10)[0].Delivery; got != chat.Sent {
		t.Fatalf("重试后期望已送达，得到 %q", got)
	}
}

func TestStopGoesThroughStopping(t *testing.T) {
	w := world(t)
	c := w.Services().Conversations
	w.Reply(fake.Builds, "一二三四五六七八九十一二三四五六七八九十")
	for range 24 {
		w.Step()
	}
	c.Stop(fake.Builds)
	if p := w.Pace(fake.Builds); p != chat.Stopping {
		t.Fatalf("按下停止后期望正在停，得到 %q", p)
	}
	for range 40 {
		w.Step()
	}
	if p := w.Pace(fake.Builds); p != chat.Resting {
		t.Fatalf("期望已经停下，得到 %q", p)
	}
	if e := last(w, fake.Builds); e.Notice != chat.NoticeStopped {
		t.Fatalf("期望最后一条说已停，得到 %+v", e)
	}
}

func TestDecidingEmptiesTheTray(t *testing.T) {
	w := world(t)
	s := w.Services()
	before := len(s.Pending.Items())
	if err := s.Desk.Deny(601); err != nil {
		t.Fatal(err)
	}
	if err := s.Desk.Answer(701, []int{0}, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.Desk.Approve(611); err != nil { // 后台任务里问的
		t.Fatal(err)
	}
	if got := len(s.Pending.Items()); got != before-3 {
		t.Fatalf("处理了三件，期望剩 %d，得到 %d", before-3, got)
	}
	if k, _ := s.Tasks.Task(fake.TaskAsking); k.Phase != tasks.Running || len(k.Requests) != 0 {
		t.Fatalf("期望接着做，得到 %q，还有 %d 件", k.Phase, len(k.Requests))
	}
	for _, e := range s.Conversations.Entries(fake.Main, 0, 20) {
		if e.Request != nil && e.Request.Verdict != approvals.Denied {
			t.Fatalf("期望已拒绝，得到 %q", e.Request.Verdict)
		}
	}
}

func TestEveryStateIsOnShow(t *testing.T) {
	seen := map[whales.State]bool{}
	for _, k := range world(t).Services().Whales.Whales() {
		seen[k.State] = true
	}
	for _, st := range []whales.State{whales.Idle, whales.Working, whales.Waiting, whales.Blocked, whales.Done} {
		if !seen[st] {
			t.Errorf("没有一头鲸鱼处在 %s", st)
		}
	}
}

func TestForgottenMemoryComesBackToItsPlace(t *testing.T) {
	b := world(t).Services().Memories
	was := b.Memories(fake.Main)
	b.Forget(was[1].ID)
	if len(b.Memories(fake.Main)) != len(was)-1 {
		t.Fatal("忘掉之后应当少一条")
	}
	b.Restore(was[1].ID)
	if got := b.Memories(fake.Main); got[1].ID != was[1].ID {
		t.Fatalf("撤销后应当回到原位，得到第二条 %+v", got[1])
	}
}

func TestSettingADuty(t *testing.T) {
	pod := world(t).Services().Whales
	if err := pod.SetDuty(fake.Main, " 管账本 "); err != nil || pod.Whales()[0].Duty != "管账本" {
		t.Errorf("目标是 %q，%v", pod.Whales()[0].Duty, err)
	}
	if pod.SetDuty(99, "管账本") == nil {
		t.Error("没有这头鲸鱼也说改好了")
	}
}
