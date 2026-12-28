package live_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// installAt 把一个技能放进 dir，像别的工具装的那样。
func installAt(t *testing.T, dir, name, text string) {
	t.Helper()
	at := filepath.Join(dir, name)
	if err := errors.Join(os.MkdirAll(at, 0o755), os.WriteFile(filepath.Join(at, "SKILL.md"), []byte(text), 0o600)); err != nil {
		t.Fatal(err)
	}
}

// 装着却没到鲸鱼手上的，不能显示成在用，还要说是哪个、为什么。修好了就不说了。
func TestASkillThatIsNotThereSaysSo(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".agents", "skills")
	installAt(t, dir, "weekly", "---\nname: weekly\ndescription: 写周报时用\n---\n先列要点。\n")
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.Dsh.Do(func(f *enginetest.Faults) { f.SkillsDrop = []string{"weekly"} })
		r.send(id, "在吗")
		r.Sleep(time.Minute)
		if k := r.sv.Skills.Installed()[0]; k.Why != "没装上" || k.Detail == "" || !slices.Equal(k.Missed, []int64{id}) {
			t.Errorf("得到 %+v", k)
		}
		if p := r.sv.Health.Problem(); p != health.NoSkill || !p.Alone() || health.Short(p) == "" {
			t.Errorf("问题是 %q", p)
		}
		r.Dsh.Do(func(f *enginetest.Faults) { f.SkillsDrop = nil })
		r.must(r.sv.Health.Fix(health.NoSkill))
		r.Sleep(time.Minute)
		if k := r.sv.Skills.Installed()[0]; k.Why != "" || len(k.Missed) != 0 || r.sv.Health.Problem() != health.None {
			t.Errorf("修好以后 %+v，%q", k, r.sv.Health.Problem())
		}
	}, func(c *engine.Config) { c.Skills = dir })
}

// 装着的技能原样给界面看，别的工具动了那个文件夹，界面跟着变。坏的说得出原因。
func TestInstalledSkillsAreShown(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".agents", "skills")
	install := func(name, text string) { installAt(t, dir, name, text) }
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
		if here := skills.Search(r.sv.Skills, "先看"); len(here) != 1 || here[0].Name != "coding" {
			t.Errorf("搜到 %+v", here)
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

// 还没有装技能的那个文件夹，界面要知道，在访达里显示不了它。别的工具建了它，界面跟着知道。
func TestAFolderOfSkillsThatIsNotThereIsSaid(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".agents", "skills")
	run(t, func(r *rig) {
		if at := r.sv.Skills.Root(); !at.Absent || at.Unread != "" || len(r.sv.Skills.Installed()) != 0 {
			t.Errorf("没有那个文件夹时是 %+v", at)
		}
		installAt(t, dir, "weekly", "---\nname: weekly\ndescription: 写周报时用\n---\n先列要点。\n")
		r.Sleep(time.Minute)
		if at := r.sv.Skills.Root(); at.Absent || len(r.sv.Skills.Installed()) != 1 {
			t.Errorf("建了以后是 %+v", at)
		}
	}, func(c *engine.Config) { c.Skills = dir })
}

// 没生效的原因换了语言也跟着换，原话不动。开窗口之前就换好的，和开着窗口换的，一样。
func TestWhyASkillIsNotInForceFollowsTheLanguage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".agents", "skills")
	good := "---\nname: one\ndescription: x\n---\nx\n"
	installAt(t, dir, "a-one", good)
	installAt(t, dir, "b-same", good)
	installAt(t, dir, "broken", "没有开头")
	installAt(t, dir, "later", "---\nname: later\ndescription: 以后用\n---\n先问。\n")
	if err := errors.Join(os.Mkdir(filepath.Join(dir, "c-empty"), 0o755), os.Symlink(filepath.Join(dir, "nowhere"), filepath.Join(dir, "e-link"))); err != nil {
		t.Fatal(err)
	}
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.Dsh.Do(func(f *enginetest.Faults) { f.SkillsDrop = []string{"later"} })
		r.send(id, "在吗")
		r.Sleep(time.Minute)
		said := func() (out []string) {
			for _, k := range r.sv.Skills.Installed() {
				if k.Why != "" {
					out = append(out, k.Why, k.Detail)
				}
			}
			return out
		}
		if zh := said(); len(zh) != 10 || !han.MatchString(zh[0]) {
			t.Fatalf("中文的时候说的是 %q", zh)
		}
		apptest.In(t, "en")
		r.live.Reworded()
		r.Settle()
		for _, s := range said() {
			if han.MatchString(s) {
				t.Errorf("换成英文以后还写着 %q", s)
			}
		}
	}, func(c *engine.Config) { c.Skills = dir })
}
