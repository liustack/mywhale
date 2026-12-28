package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/liustack/mywhale/cmd/mywhale/demo"
	"github.com/liustack/mywhale/computer"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// lived 是一个用户的家：数据在家目录里，鲸鱼干活的地方在外面。
type lived struct {
	home   string
	data   folder
	shared string
}

func livesIn(t *testing.T) lived {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "Shared"), 0o777); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "xiaoming")
	return lived{home, folder(filepath.Join(home, "Library", "Application Support", "mywhale")), filepath.Join(root, "Shared", "mywhale")}
}

func (l lived) plan(t *testing.T, h engine.Harness, work *folder) plan {
	p := planned(t, l.data, h)
	p.shared, p.skills = l.shared, filepath.Join(l.home, ".agents", "skills")
	p.harness = func(at folder, _ *computer.Helper) engine.Harness { *work = at; return h }
	return p
}

// 发给模型的话里，不管是聊天、支线还是自动化，都不带用户的家目录。家目录里有用户名。
func TestWhatTheModelIsToldHoldsNoHomeFolder(t *testing.T) {
	l := livesIn(t)
	installed := filepath.Join(l.home, ".agents", "skills", "coding")
	if err := os.MkdirAll(installed, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(installed, "SKILL.md"), []byte("---\nname: coding\ndescription: 写代码时用\n---\n先看\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dsh := enginetest.NewHarness(t, enginetest.NewDisk(), nil)
	var work folder
	h, sv := moved(t, l.plan(t, dsh, &work))
	defer h.close()
	k := whaleOf(t, sv)
	stuck := func(t *enginetest.Turn) { t.Say("还没做完") } // 会被催一次
	dsh.PlayTask(k.ID, stuck, stuck, stuck, stuck)
	dsh.Play(k.ID, func(turn *enginetest.Turn) {
		if answer, refused := turn.Ours("task_start", map[string]any{"title": "整理", "brief": "整理发票"}); refused {
			t.Errorf("task_start: %s", answer)
		}
	})
	says(t, sv, k.ID, "整理发票，放后台")
	until(t, "支线交代完，也催过了", func() bool { return len(dsh.TaskChat(k.ID)) == 2 })
	r, err := h.engine.CreateRoutine(t.Context(), k.ID, engine.RoutineSpec{Title: "早报", Prompt: "写早报", Trigger: engine.RoutineTrigger{Cron: "0 9 * * *"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.engine.RunRoutine(t.Context(), r.ID); err != nil {
		t.Fatal(err)
	}
	until(t, "自动化也交代完，也催过了", func() bool { return len(dsh.TaskChat(k.ID)) == 4 })
	says(t, sv, k.ID, "怎么样了")
	until(t, "第二句也发出去", func() bool { return len(dsh.Chat(k.ID)) == 2 })

	if all := h.engine.InstalledSkills(); len(all) != 1 || all[0].Cause != "" {
		t.Errorf("装着的技能：%+v", all)
	}
	told := map[string]string{"dsh 的数据文件夹": work.dsh()} // 用户发来的文件存在里面
	starts := dsh.Starts()
	for _, p := range starts[len(starts)-1].Presets {
		told["人设"], told["常驻资料"], told["工作文件夹"], told["技能文件夹"] = p.Persona, p.Resident, p.Dir, strings.Join(p.SkillDirs, "\n")
	}
	for _, p := range dsh.Prompts() {
		told["第 "+p.RequestID+" 句"], told[p.RequestID+" 的工作文件夹"] = p.Text, dsh.Dir(p.Session)
	}
	places := 0
	for what, text := range told {
		if strings.Contains(text, l.home) || strings.Contains(text, filepath.Base(l.home)) {
			t.Errorf("%s里有用户的家目录：\n%s", what, text)
		}
		if strings.Contains(text, l.shared) {
			places++
		}
	}
	if places < 6 {
		t.Errorf("只有 %d 处写着鲸鱼在哪干活，这个测试没看对地方：%v", places, told)
	}
}

// 名字第一次随机起，记在数据库里，再开还是那一个。别人进不去。
func TestWhalesKeepTheirPlace(t *testing.T) {
	l := livesIn(t)
	var first, second folder
	for _, at := range []*folder{&first, &second} {
		h, err := open(t.Context(), l.plan(t, demo.New(), at))
		if err != nil {
			t.Fatal(err)
		}
		if err := h.close(); err != nil {
			t.Fatal(err)
		}
	}
	if filepath.Dir(string(first)) != l.shared || len(filepath.Base(string(first))) < 8 {
		t.Errorf("鲸鱼在 %s 干活，应当在 %s 下面一个随机名字的文件夹里", first, l.shared)
	}
	if first != second {
		t.Errorf("再开换了地方：%s，%s", first, second)
	}
	info, err := os.Stat(string(first))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("文件夹的权限是 %o，应当是 700", info.Mode().Perm())
	}
	// 这台电脑上的另一个用户也能在旁边建一个自己的，但动不了这一个。
	if info, err = os.Stat(l.shared); err != nil {
		t.Fatal(err)
	}
	if info.Mode()&(os.ModePerm|os.ModeSticky) != 0o777|os.ModeSticky {
		t.Errorf("外面那层的权限是 %v", info.Mode())
	}

	other := livesIn(t)
	other.shared = l.shared
	var third folder
	h, err := open(t.Context(), other.plan(t, demo.New(), &third))
	if err != nil {
		t.Fatal(err)
	}
	h.close()
	if third == first {
		t.Error("两份数据用了同一个文件夹")
	}
}

// 另给了数据文件夹，鲸鱼就在那里面干活。
func TestWhalesOfAnotherDataFolderStayInIt(t *testing.T) {
	data := folder(filepath.Join(t.TempDir(), "data"))
	var work folder
	p := planned(t, data, nil)
	p.harness = func(at folder, _ *computer.Helper) engine.Harness { work = at; return demo.New() }
	h, err := open(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	h.close()
	if work != data {
		t.Errorf("鲸鱼在 %s 干活，应当在 %s", work, data)
	}
}

// 不是我们的，或者根本不是文件夹，就不用它。
func TestAPlaceThatIsNotOursIsRefused(t *testing.T) {
	l := livesIn(t)
	var work folder
	h, err := open(t.Context(), l.plan(t, demo.New(), &work))
	if err != nil {
		t.Fatal(err)
	}
	h.close()
	if err := os.RemoveAll(string(work)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(l.home, string(work)); err != nil {
		t.Fatal(err)
	}
	if h, err := open(t.Context(), l.plan(t, demo.New(), &work)); err == nil {
		h.close()
		t.Error("在一个链接指着的地方干活")
	}
}

func TestOldWhaleFoldersAreNotMoved(t *testing.T) {
	l := livesIn(t)
	old := []string{filepath.Join(string(l.data), "whales"), filepath.Join(string(l.data), "dsh"), filepath.Join(string(l.data), "skills"), filepath.Join(string(l.data), "connectors")}
	for _, dir := range old {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	var work folder
	_, err := open(t.Context(), l.plan(t, demo.New(), &work))
	var at *misplaced
	if !errors.As(err, &at) || !slices.Equal(at.old, old) {
		t.Fatalf("旧文件夹还在时：%v", err)
	}
	for _, dir := range old {
		if !strings.Contains(err.Error(), dir) {
			t.Errorf("没说是 %s：%v", dir, err)
		}
		if err := os.Remove(dir); err != nil {
			t.Fatal(err) // 也说明没动过它
		}
	}
	h, err := open(t.Context(), l.plan(t, demo.New(), &work))
	if err != nil {
		t.Fatalf("移走以后：%v", err)
	}
	h.close()
}

// 应用放数据的地方不交给鲸鱼，鲸鱼搬出去以后也一样。
func TestTheRecordsAreNotHandedToAWhale(t *testing.T) {
	l := livesIn(t)
	var work folder
	h, sv := moved(t, l.plan(t, demo.New(), &work))
	defer h.close()
	k := whaleOf(t, sv)
	for _, dir := range []string{l.home, string(l.data), l.data.backups(), l.shared, string(work)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := h.engine.UpdateWhale(t.Context(), k.ID, engine.WhaleUpdate{Folders: &[]string{dir}}); !errors.Is(err, engine.ErrOwnFolder) {
			t.Errorf("交出 %s：%v，应当不让", dir, err)
		}
	}
}
