package live_test

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/skill"
)

func weekly(body string) skills.Text {
	return skills.Text{Name: "weekly", Title: "周报", When: "写周报时用", Body: body}
}

// skill 是以前存下的一个。界面上已经不能这样存了，所以走引擎。
func (r *rig) skill(t skills.Text, everyone bool) int64 {
	r.T.Helper()
	c := engine.SkillContent{Name: t.Name, Title: t.Title, Description: t.When, Body: t.Body}
	for _, f := range t.Files {
		c.Files = append(c.Files, engine.SkillFile{Path: f.Path, Content: f.Content})
	}
	k, err := r.Engine.CreateSkill(context.Background(), engine.NewSkill{Content: c, Everyone: everyone})
	r.must(err)
	r.Settle()
	return k.ID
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
		r.must(r.Engine.DeleteSkill(context.Background(), k))
		k = r.skill(in, false)
		if all := r.sv.Skills.Skills(); len(all) != 1 || all[0].Title != "周报" || all[0].Files != 1 || all[0].Everyone {
			t.Errorf("库里是 %+v", all)
		}
		if got, err := r.sv.Skills.Text(k); err != nil || got.Body != in.Body || string(got.Files[0].Content) != "# 周报" {
			t.Errorf("全文是 %+v，%v", got, err)
		}
		if u := r.use(id, k); u.State != skills.Off {
			t.Errorf("没开的是 %+v", u)
		}
		before := told.Load()
		r.must(r.Engine.SetSkillForWhale(context.Background(), k, id, true))
		r.Settle()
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
		r.must(r.Engine.DeleteSkill(context.Background(), k))
		r.Settle()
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
		r.Dsh.Do(func(f *enginetest.Faults) { f.SkillsDrop = []string{"weekly"} })
		k := r.skill(weekly("先列要点"), true)
		r.Sleep(time.Minute)
		if u := r.use(id, k); u.State != skills.Failed || u.Why != "没装上" || u.Detail == "" {
			t.Errorf("得到 %+v", u)
		}
		if p := r.sv.Health.Problem(); p != health.NoSkill || !p.Alone() || health.Short(p) == "" {
			t.Errorf("问题是 %q", p)
		}
		r.Dsh.Do(func(f *enginetest.Faults) { f.SkillsDrop = nil })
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

// 技能记得从哪段对话里来。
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
	})
}

// 装着的技能原样给界面看，别的工具动了那个文件夹，界面跟着变。坏的说得出原因。
func TestInstalledSkillsAreShown(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".agents", "skills")
	install := func(name, text string) {
		at := filepath.Join(dir, name)
		if err := errors.Join(os.MkdirAll(at, 0o755), os.WriteFile(filepath.Join(at, "SKILL.md"), []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	install("coding", "---\nname: coding\ndescription: 写代码时用\nallowed-tools: Bash\n---\n先看一眼。\n")
	run(t, func(r *rig) {
		id, other := r.NewWhale("小鲸", ""), r.NewWhale("阿白", "")
		r.send(id, "在吗")
		r.Sleep(time.Minute)
		all := r.sv.Skills.Installed()
		if len(all) != 1 || all[0].Name != "coding" || all[0].When != "写代码时用" || all[0].Body != "先看一眼。\n" || all[0].Path != filepath.Join(dir, "coding") || all[0].ID != skills.InstalledID("coding") {
			t.Fatalf("装着 %+v", all)
		}
		if all[0].Why != "" || !slices.Equal(all[0].Waiting, []int64{other}) {
			t.Errorf("一头拿到了，一头还没说过话：%+v", all[0])
		}
		if at := r.sv.Skills.Root(); at.Path != dir || at.Unread != "" {
			t.Errorf("那个文件夹是 %+v", at)
		}

		var told atomic.Int32
		defer r.sv.Skills.Watch(func() { told.Add(1) })()
		install("broken", "没有开头")
		install("later", "---\nname: later\ndescription: 以后用\n---\n先问。\n")
		r.must(os.WriteFile(filepath.Join(dir, "later", "run.sh"), []byte("#!/bin/sh\n"), 0o700))
		r.Dsh.Do(func(f *enginetest.Faults) { f.SkillsDrop = []string{"later"} })
		r.Sleep(time.Minute)
		all = r.sv.Skills.Installed()
		if len(all) != 3 || told.Load() == 0 {
			t.Fatalf("又装了两个，看到 %+v，叫了 %d 声", all, told.Load())
		}
		if k := all[0]; k.Name != "broken" || k.Why != "SKILL.md 开头那几行写得不对，鲸鱼用不了" || k.Detail == "" || k.Fixable {
			t.Errorf("写坏了的是 %+v", k)
		}
		if k := all[2]; k.Why != "没装上" || !k.Fixable || !slices.Equal(k.Missed, []int64{id}) || len(k.Files) != 1 || !k.Files[0].Script {
			t.Errorf("没列出来的是 %+v", k)
		}
		if here, kept := skills.Search(r.sv.Skills, "先看"); len(here) != 1 || here[0].Name != "coding" || len(kept) != 0 {
			t.Errorf("搜到 %+v %+v", here, kept)
		}
		r.Dsh.Do(func(f *enginetest.Faults) { f.SkillsDrop = nil })
		r.must(r.sv.Skills.Again())
		r.Sleep(time.Minute)
		if k := r.sv.Skills.Installed()[2]; k.Why != "" {
			t.Errorf("再试以后 %+v", k)
		}

		r.must(os.Chmod(dir, 0))
		defer os.Chmod(dir, 0o755)
		r.Sleep(time.Minute)
		r.Logged() // 引擎记了一笔，就该记
		if r.sv.Skills.Root().Unread == "" || len(r.sv.Skills.Installed()) != 3 {
			t.Errorf("读不出来的时候：%+v，%d 个", r.sv.Skills.Root(), len(r.sv.Skills.Installed()))
		}
	}, func(c *engine.Config) { c.Skills = dir })
}

// 每一种没生效的原因都有话说。
func TestEveryCauseHasWords(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "skills")
	put := func(name, text string) {
		if err := errors.Join(os.MkdirAll(filepath.Join(dir, name), 0o755), os.WriteFile(filepath.Join(dir, name, "SKILL.md"), []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	good := "---\nname: one\ndescription: x\n---\nx\n"
	put("a-one", good)
	put("b-same", good)
	put("d-locked", good)
	if err := errors.Join(os.Mkdir(filepath.Join(dir, "c-empty"), 0o755), os.Symlink(filepath.Join(dir, "nowhere"), filepath.Join(dir, "e-link")),
		os.Chmod(filepath.Join(dir, "d-locked", "SKILL.md"), 0)); err != nil {
		t.Fatal(err)
	}
	run(t, func(r *rig) {
		r.Sleep(time.Minute)
		got := map[string]string{}
		for _, k := range r.sv.Skills.Installed() {
			got[filepath.Base(k.Path)] = k.Why
		}
		want := map[string]string{"a-one": "", "b-same": "和另一个技能重名，鲸鱼用的是那一个", "c-empty": "它的文件夹里没有 SKILL.md", "d-locked": "它的文件读不出来", "e-link": "它是个链接，指着的文件夹不在了"}
		if !maps.Equal(got, want) {
			t.Errorf("原因是 %q", got)
		}
	}, func(c *engine.Config) { c.Skills = dir })
}
