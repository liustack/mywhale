package live_test

import (
	"errors"
	"testing"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/engine/enginetest"
)

const (
	weekLine  = "周报先写结论，再写数字"
	weekSteps = "1. 先写结论\n2. 再写三件事"
)

// noted 是鲸鱼把周报怎么写记下来，quote 是引的哪句话。
func noted(quote string, more map[string]any) map[string]any {
	a := map[string]any{"kind": "agreement", "job": "周报", "content": weekLine, "full": weekSteps, "quote": quote}
	for k, v := range more {
		a[k] = v
	}
	return a
}

func (r *rig) last(whale int64) chat.Entry {
	es := r.sv.Conversations.Entries(whale, 0, 100)
	return es[len(es)-1]
}

// 点「以后都照这样做」：替你说一句，它写下来就记住了，对话里一行，能看能撤销。
func TestAlwaysLikeThisGoesIntoItsMemory(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.send(id, "写这周的周报")
		es := r.sv.Conversations.Entries(id, 0, 100)
		const say = "以后都照这样做。"
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Ours("memory_write", noted(say, nil)) })
		b := r.sv.Memories
		r.must(b.Keep(id, es[len(es)-1].ID, say))
		line := r.last(id)
		if line.Kind != chat.Notice || line.Text != "记住了「周报」怎么做" || !line.Undo || line.Recalls == 0 || line.Detail != "「"+say+"」" {
			t.Fatalf("对话里的那一行是 %+v", line)
		}
		if n := len(r.sv.Pending.Items()); n != 0 {
			t.Errorf("有 %d 件等你定", n)
		}
		m, ok := b.Find(id, line.Recalls)
		if !ok || m.Job != "周报" || m.Full != weekSteps || m.Source != say || m.Origin != memories.Said || !m.Resident {
			t.Fatalf("记住的是 %+v", m)
		}
		r.must(r.sv.Conversations.Undo(id, line.ID))
		if now := r.last(id); now.Undo || now.Text != "记住了「周报」怎么做" || now.Detail != line.Detail {
			t.Errorf("撤销以后那一行是 %+v", now)
		}
		if _, ok := b.Find(id, m.ID); ok {
			t.Error("撤销了还找得到")
		}
	})
}

// 你改一篇，它也在改，不盖掉。它换成了新的一条，从旧的那行点过来看到的是新的。每一版都在，谁写的分得清。
func TestAWayHasItsVersions(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		const say, more = "以后周报都这样写", "以后每次都附上数字"
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Ours("memory_write", noted(say, nil)) })
		r.send(id, say)
		b, first := r.sv.Memories, r.last(id).Recalls
		was, _ := b.Find(id, first)
		r.must(b.Rewrite(was, weekLine, weekSteps+"\n3. 念一遍"))
		if err := b.Rewrite(was, weekLine, "别的"); !errors.Is(err, memories.Changed{}) {
			t.Errorf("照旧的样子改，得到 %v", err)
		}
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("memory_write", noted(more, map[string]any{"replaces": first, "full": weekSteps + "\n3. 附上数字"}))
		})
		r.send(id, more)
		if line := r.last(id); line.Text != "改了「周报」的做法" || line.Recalls == 0 {
			t.Errorf("对话里的那一行是 %+v", line)
		}
		now, ok := b.Find(id, first)
		if !ok || now.Full != weekSteps+"\n3. 附上数字" || len(b.Memories(id)) != 1 {
			t.Fatalf("从旧的找到 %+v，一共 %+v", now, b.Memories(id))
		}
		vs, err := b.Versions(now.ID)
		r.must(err)
		var mine []bool
		for _, v := range vs {
			mine = append(mine, v.Mine)
		}
		if len(vs) != 3 || mine[0] || !mine[1] || mine[2] || vs[1].Full != weekSteps+"\n3. 念一遍" || vs[2].Full != weekSteps {
			t.Errorf("先后是 %+v", vs)
		}
	})
}

// 它自己提的只是一句问话，不算「需要你的」。点了才记，能撤销。
func TestAskingToAlwaysDoItLikeThis(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		wonder := func(more map[string]any) *memories.Offer {
			r.Dsh.Play(id, func(t *enginetest.Turn) { t.Ours("memory_write", noted("", more)) })
			r.send(id, "写这周的周报")
			e := r.last(id)
			if e.Kind != chat.Way || e.Way == nil {
				t.Fatalf("最后一条是 %+v", e)
			}
			return e.Way
		}
		o := wonder(nil)
		if o.Status != memories.OfferOpen || o.Text != weekLine || o.Full != weekSteps || o.Title() != "以后「周报」都照这次来？" {
			t.Errorf("卡片是 %+v", o)
		}
		if k := r.sv.Whales.Whales()[0]; len(r.sv.Pending.Items()) != 0 || k.Waiting != 0 || len(r.sv.Memories.Memories(id)) != 0 {
			t.Errorf("等你定的 %d 件，左栏说 %d 件，记着 %+v", len(r.sv.Pending.Items()), k.Waiting, r.sv.Memories.Memories(id))
		}
		r.must(r.sv.Memories.Take(o.ID))
		ms := r.sv.Memories.Memories(id)
		if e := r.last(id); len(ms) != 1 || ms[0].Origin != memories.Inferred || !ms[0].Confirmed || e.Way.Status != memories.OfferTaken || e.Way.Memory != ms[0].ID {
			t.Fatalf("收下以后记着 %+v，卡片是 %+v", ms, e.Way)
		}
		if err := r.sv.Memories.Decline(o.ID); err == nil || err.Error() != "已经定过了。" {
			t.Errorf("定过再定得到 %v", err)
		}
		r.must(r.sv.Memories.TakeBack(o.ID))
		if e := r.last(id); len(r.sv.Memories.Memories(id)) != 0 || e.Way.Status != memories.OfferUndone {
			t.Errorf("撤销以后是 %+v", e.Way)
		}
		o = wonder(map[string]any{"not_like": []int64{o.ID}, "job": "月报", "content": "月报先写三件大事", "full": "1. 先写三件大事"})
		r.must(r.sv.Memories.Decline(o.ID))
		if e := r.last(id); e.Way.Status != memories.OfferDeclined {
			t.Errorf("只这一次以后是 %+v", e.Way)
		}
	})
}

// about 是对话里说周报怎么做的行：卡片，和记忆改动的那一行。
func (r *rig) about(whale int64) (out []chat.Entry) {
	for _, e := range r.sv.Conversations.Entries(whale, 0, 100) {
		if e.Kind == chat.Way || e.Kind == chat.Notice && e.Notice == chat.NoticeMemory {
			out = append(out, e)
		}
	}
	return out
}

// once 查说这件事的恰好一行，再聊一轮、关掉重开也还是这一行。
func (r *rig) once(whale int64, is func(chat.Entry) bool) {
	r.T.Helper()
	check := func(when string) {
		r.T.Helper()
		if es := r.about(whale); len(es) != 1 || !is(es[0]) {
			r.T.Fatalf("%s，说这件事的有 %d 行：%+v", when, len(es), es)
		}
	}
	check("刚定下")
	r.send(whale, "好的")
	check("又聊了一轮")
	r.again(r.Restart)
	check("关掉重开")
}

// 鲸鱼问以后都照这次来，你点「以后都这样」：卡片收成记住了的那一行，没有再多出一行。
func TestTakingAWayIsOneLine(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Ours("memory_write", noted("", nil)) })
		r.send(id, "写这周的周报")
		o := r.last(id).Way
		if o == nil {
			t.Fatalf("没有卡片：%+v", r.last(id))
		}
		r.must(r.sv.Memories.Take(o.ID))
		r.once(id, func(e chat.Entry) bool { return e.Kind == chat.Way && e.Way.Status == memories.OfferTaken })
	})
}

// 你亲口说以后都这么做，它直接记下：对话里一行。
func TestSayingAWayIsOneLine(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		const say = "以后周报都这么做"
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Ours("memory_write", noted(say, nil)) })
		r.send(id, say)
		r.once(id, func(e chat.Entry) bool {
			return e.Notice == chat.NoticeMemory && e.Text == "记住了「周报」怎么做" && e.Undo
		})
	})
}
