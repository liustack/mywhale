package live_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/skill"
)

func weekly(body string) skills.Text {
	return skills.Text{Name: "weekly", Title: "周报", When: "写周报时用", Body: body}
}

func (r *rig) skill(t skills.Text, everyone bool) int64 {
	r.T.Helper()
	id, err := r.sv.Skills.Restore(skills.Skill{Everyone: everyone}, t)
	r.must(err)
	return id
}

// use 是一个技能在一头鲸鱼那里怎么样，从鲸鱼和从技能两边看要一样。
func (r *rig) use(whale, id int64) skills.Use {
	r.T.Helper()
	find := func(all []skills.Use, what string) (out skills.Use) {
		for _, u := range all {
			if u.Whale == whale && u.Skill == id {
				return u
			}
		}
		r.T.Fatalf("%s里没有", what)
		return out
	}
	a, b := find(r.sv.Skills.OfWhale(whale).Uses, "它的技能"), find(r.sv.Skills.Uses(id), "谁有这个技能")
	if a != b {
		r.T.Errorf("从鲸鱼看是 %+v，从技能看是 %+v", a, b)
	}
	return a
}

func TestSkillsAreKeptAndSwitched(t *testing.T) {
	run(t, func(r *rig) {
		id, other := r.NewWhale("小鲸", ""), r.NewWhale("阿白", "")
		if len(r.sv.Skills.Skills()) != 0 {
			t.Fatal("一开始就有技能")
		}
		var told atomic.Int32
		defer r.sv.Skills.Watch(func() { told.Add(1) })()
		k := r.skill(skills.Text{Title: "草稿", When: "x", Body: "x"}, false)
		for _, c := range []struct {
			in   skills.Text
			want string
		}{
			{skills.Text{When: "x", Body: "x"}, "还没起名字"}, {skills.Text{Title: "x", Body: "x"}, "还没写什么时候用它"}, {skills.Text{Title: "x", When: "x"}, "还没写怎么做"},
			{skills.Text{Title: "x", When: "x", Body: strings.Repeat("长", skill.MaxBody)}, "写得太长了，留下要紧的几步"},
			{skills.Text{Name: "office", Title: "x", When: "x", Body: "x"}, "有的地方写得不对，或者太长"},
		} {
			if err := r.sv.Skills.Update(k, c.in); err == nil || err.Error() != c.want {
				t.Errorf("%+v 得到 %v，期望 %s", c.in.Title, err, c.want)
			}
		}
		in := weekly("先列要点")
		in.Files = []skills.File{{Path: "模板.md", Content: []byte("# 周报")}}
		r.must(r.sv.Skills.Delete(k))
		k = r.skill(in, false)
		if all := r.sv.Skills.Skills(); len(all) != 1 || all[0].Title != "周报" || all[0].Files != 1 || all[0].Everyone {
			t.Errorf("库里是 %+v", all)
		}
		if got, err := r.sv.Skills.Text(k); err != nil || got.Body != in.Body || string(got.Files[0].Content) != "# 周报" {
			t.Errorf("全文是 %+v，%v", got, err)
		}
		if _, err := r.sv.Skills.Restore(skills.Skill{}, weekly("另一个")); !errors.Is(err, skill.ErrNameTaken) {
			t.Errorf("重名得到 %v", err)
		}
		if u := r.use(id, k); u.State != skills.Off {
			t.Errorf("没开的是 %+v", u)
		}
		before := told.Load()
		r.must(r.sv.Skills.SetForWhale(k, id, true))
		if u := r.use(id, k); u.State != skills.Waiting {
			t.Errorf("刚开、它还没开口：%+v", u)
		}
		r.send(id, "在吗")
		r.Sleep(3 * time.Second)
		if u, o := r.use(id, k), r.use(other, k); u.State != skills.InForce || o.State != skills.Off || told.Load() == before {
			t.Errorf("它 %+v，另一头 %+v", u, o)
		}
		r.must(r.sv.Skills.Update(k, weekly("先问重点")))
		if got := r.sv.Skills.Search("重点"); len(got) != 1 {
			t.Errorf("搜到 %+v", got)
		}
		// 删掉一头看过技能的鲸鱼，不能说出错。
		r.must(r.sv.Whales.Delete(other))
		r.Sleep(5 * time.Second)
		if n := len(r.sv.Skills.Uses(k)); n != 1 {
			t.Errorf("还说有 %d 头鲸鱼", n)
		}
		r.must(r.sv.Skills.Delete(k))
		if len(r.sv.Skills.Skills()) != 0 || len(r.sv.Skills.OfWhale(id).Uses) != 0 || len(r.sv.Skills.Uses(k)) != 0 {
			t.Error("删了还在")
		}
	})
}

// 开着却没到鲸鱼手上的，不能显示成在用，还要说是哪个、为什么。
func TestASkillThatIsNotThereSaysSo(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.send(id, "在吗")
		r.Dsh.Faults.SkillsDrop = []string{"weekly"}
		k := r.skill(weekly("先列要点"), true)
		r.Sleep(time.Minute)
		if u := r.use(id, k); u.State != skills.Failed || u.Why != "没装上" || u.Detail == "" {
			t.Errorf("得到 %+v", u)
		}
		if p := r.sv.Health.Problem(); p != health.NoSkill || !p.Alone() || health.Short(p) == "" {
			t.Errorf("问题是 %q", p)
		}
		r.Dsh.Faults.SkillsDrop = nil
		r.must(r.sv.Health.Fix(health.NoSkill))
		r.Sleep(time.Minute)
		if u := r.use(id, k); u.State != skills.InForce || r.sv.Health.Problem() != health.None {
			t.Errorf("修好以后 %+v，%q", u, r.sv.Health.Problem())
		}
		r.must(os.WriteFile(filepath.Join(r.sv.Skills.OfWhale(id).Dir, "weekly", "SKILL.md"), []byte("别人写的"), 0o600))
		r.must(r.sv.Whales.Rename(id, "大鲸"))
		if u := r.use(id, k); u.State != skills.Failed || u.Why != "它的文件被别处改过，再试一次会改回来" {
			t.Errorf("得到 %+v", u)
		}
	})
}

func draft(body string) map[string]any {
	return map[string]any{"title": "周报", "name": "weekly", "description": "写周报时用", "body": body}
}

// 草稿摊开全文等你点头，点头以前哪头鲸鱼都没有它。点了头和手写的一样给所有鲸鱼，以后新建的也有。
func TestADraftIsAgreedToOnItsCard(t *testing.T) {
	run(t, func(r *rig) {
		id, other := r.NewWhale("小鲸", ""), r.NewWhale("阿白", "")
		v := r.watch(id, 100)
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Ours("skill_draft", draft("先列要点")); t.Say("写好了") })
		r.send(id, "存成技能")
		v.want("你 sent: 存成技能", "做了: 写一份技能 周报", "审批 pending: 存成技能：周报", "它: 写好了")
		q := r.sv.Pending.Items()[0].Request
		want := approvals.Change{Path: "SKILL.md", After: "先列要点", New: true}
		if len(q.Changes) != 1 || q.Changes[0] != want || !strings.Contains(q.Why, "写周报时用") || q.Raw != "" || q.Skill == 0 {
			t.Errorf("卡片是 %+v", q)
		}
		if ds := r.sv.Skills.Drafts(); len(ds) != 1 || ds[0].ID != q.Skill || ds[0].Phase != skills.Ready || ds[0].Text.Body != "先列要点" {
			t.Errorf("草稿是 %+v", ds)
		}
		if len(r.sv.Skills.Skills()) != 0 {
			t.Error("还没点头就有了")
		}
		r.must(r.sv.Desk.Approve(q.ID))
		all := r.sv.Skills.Skills()
		if len(all) != 1 || r.use(id, all[0].ID).State == skills.Off || len(r.sv.Skills.Drafts()) != 0 {
			t.Fatalf("点头以后 %+v", all)
		}
		if !all[0].Everyone || r.use(other, all[0].ID).State == skills.Off {
			t.Errorf("点头以后只有写它的那头有：%+v", all[0])
		}

		// 改进的那份，卡片上看得到改了哪里。
		improve := draft("先问重点")
		improve["improves"] = all[0].ID
		improve["files"] = []map[string]any{{"path": "a.md", "text": "例子"}}
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Ours("skill_draft", improve) })
		r.send(id, "改一改")
		q = r.sv.Pending.Items()[0].Request
		if q.Title != "改技能：周报" || len(q.Changes) != 2 || q.Changes[0].Before != "先列要点" || q.Changes[0].New || !q.Changes[1].New {
			t.Errorf("卡片是 %+v", q)
		}
		r.must(r.sv.Desk.Approve(q.ID))
		if got, _ := r.sv.Skills.Text(all[0].ID); got.Body != "先问重点" || len(r.sv.Pending.Items()) != 0 {
			t.Errorf("收下以后 %+v", got)
		}
	})
}

// 让它把一段对话写成技能，没写成也说得出来。
func TestAskingForASkill(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.send(id, "周报先列要点")
		from := r.sv.Conversations.Entries(id, 0, 100)[0].ID
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Pause(time.Minute); t.Say("想不出") })
		r.must(r.sv.Skills.Ask(id, from, from, "写周报", 0))
		if ds := r.sv.Skills.Drafts(); len(ds) != 1 || ds[0].Phase != skills.Writing || ds[0].Hint != "写周报" {
			t.Fatalf("草稿是 %+v", ds)
		}
		r.Sleep(2 * time.Minute)
		ds := r.sv.Skills.Drafts()
		if ds[0].Phase != skills.Unformed || ds[0].Why != "它没写出来" {
			t.Fatalf("草稿是 %+v", ds)
		}
		r.must(r.sv.Skills.Drop(ds[0].ID))
		if len(r.sv.Skills.Drafts()) != 0 {
			t.Error("丢了还在")
		}
	})
}

// 单独关过的，拨回和大家一样，就又跟着大家了：以后大家怎么变，它也怎么变。
func TestASkillFollowsEveryoneAgain(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		k := r.skill(weekly("先列要点"), true)
		r.must(r.sv.Skills.SetForWhale(k, id, false))
		if u := r.use(id, k); !u.Own || u.State != skills.Off {
			t.Errorf("单独关掉的是 %+v", u)
		}
		if u := r.sv.Skills.Uses(k); len(u) != 1 || !u[0].Own {
			t.Errorf("单独关掉的是 %+v", u)
		}
		r.must(r.sv.Skills.SetForWhale(k, id, true))
		if u := r.use(id, k); u.Own || u.State == skills.Off {
			t.Errorf("拨回来以后是 %+v", u)
		}
		r.must(r.sv.Skills.SetForEveryone(k, false))
		if u := r.use(id, k); u.State != skills.Off {
			t.Errorf("大家都关了，它是 %+v", u)
		}
		r.must(r.sv.Skills.SetForWhale(k, id, true))
		if u := r.use(id, k); !u.Own || u.State == skills.Off {
			t.Errorf("只开给它，它是 %+v", u)
		}
	})
}

// 技能记得从哪段对话里来，删掉再放回来也还记得。那头鲸鱼删了，号还在，界面找不到它就不说。
func TestASkillKnowsTheChatItCameFrom(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Ours("skill_draft", draft("先列要点")); t.Say("写好了") })
		r.send(id, "存成技能")
		r.must(r.sv.Desk.Approve(r.sv.Pending.Items()[0].Request.ID))
		k := r.sv.Skills.Skills()[0]
		said := r.sv.Conversations.Entries(id, 0, 100)[0]
		if said.Text != "存成技能" || k.From.Whale != id || k.From.From != said.ID {
			t.Fatalf("从 %+v 来的，那句话是 %+v", k.From, said)
		}
		text, err := r.sv.Skills.Text(k.ID)
		r.must(err)
		r.must(r.sv.Skills.Delete(k.ID))
		back, err := r.sv.Skills.Restore(k, text)
		r.must(err)
		now := r.sv.Skills.Skills()[0]
		if now.ID != back || now.From != k.From || now.Everyone != k.Everyone || now.Name != k.Name {
			t.Errorf("放回来是 %+v，原来是 %+v", now, k)
		}
	})
}

// 教的一件事说给主鲸鱼，在它的对话里看得见这句话。没交出去就说，再交一次不会说两遍。
func TestTeachingGoesToTheFirstWhale(t *testing.T) {
	run(t, func(r *rig) {
		r.NewWhale("阿白", "")
		id := r.NewWhale("小鲸", "")
		r.must(r.Engine.SetPrimary(context.Background(), id))
		r.Sleep(time.Minute)
		at, err := r.sv.Skills.Teach("周报先写结论")
		r.must(err)
		all := r.sv.Conversations.Entries(id, 0, 100)
		i := slices.IndexFunc(all, func(e chat.Entry) bool { return e.ID == at.From })
		if at.Whale != id || i < 0 || all[i].Kind != chat.User || all[i].Text != "周报先写结论" {
			t.Errorf("说在 %+v，它的对话是 %+v", at, all)
		}
		if len(r.sv.Skills.Skills()) != 0 {
			t.Error("还没写、没点头就有了")
		}
	})
}
