package live_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/engine/enginetest"
)

// 支线改了你的文件夹：卡片知道改了几个，单子列得出，后来又变过的不点名就不动，放回和撤销都落到盘上。
func TestFilesAThreadChangedArePutBack(t *testing.T) {
	run(t, func(r *rig) {
		at, err := filepath.EvalSymlinks(t.TempDir())
		r.must(err)
		dir := filepath.Join(at, "报告")
		write := func(name, text string) {
			t.Helper()
			r.must(os.MkdirAll(dir, 0o755))
			r.must(os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644))
		}
		has := func(name, want string) {
			t.Helper()
			if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != want {
				t.Errorf("%s 里是 %q（%v），应当是 %q", name, b, err, want)
			}
		}
		write("a.txt", "原来的 a")
		write("b.txt", "原来的 b")
		id := r.NewWhale("小鲸", "")
		r.must(r.sv.Folders.Add(id, dir))
		b := r.board(id)
		r.Dsh.PlayTask(id, func(t *enginetest.Turn) {
			write("a.txt", "支线改的 a")
			write("b.txt", "支线改的 b")
			t.Done("改好了")
		})
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			if answer, refused := t.Ours("task_start", map[string]any{"title": "改两处", "brief": "改两处", "folder": dir}); refused {
				r.T.Errorf("task_start：%s", answer)
			}
			t.Say("放后台了")
		})
		r.Say(id, "改两处")
		r.Sleep(5 * time.Second)
		got := b.one()
		k := got
		if len(got.Rounds) != 1 || got.Rounds[0].Files != 2 || got.Rounds[0].Back != 0 || !got.Rounds[0].Until.Equal(got.Rounds[0].Ended.Add(30*24*time.Hour)) {
			t.Fatalf("改了哪些是 %+v", got.Rounds)
		}
		n := got.Rounds[0].Number
		write("b.txt", "你后来写的 b")
		plan, err := r.sv.Tasks.PutBackPlan(k.ID, n)
		r.must(err)
		if len(plan) != 2 || plan[0].Path != "a.txt" || plan[0].Kind != tasks.FileChanged || plan[0].Since || !plan[1].Since {
			t.Fatalf("单子是 %+v", plan)
		}
		done, err := r.sv.Tasks.PutBack(k.ID, n, []string{"a.txt", "b.txt"}, nil)
		r.must(err)
		if done.Files != 1 || len(done.Left) != 1 || done.Left[0] != (tasks.Left{Path: "b.txt", Why: "后来又变过，没动它"}) {
			t.Errorf("放完说 %+v", done)
		}
		has("a.txt", "原来的 a")
		has("b.txt", "你后来写的 b")
		if got := b.one(); got.Rounds[0].Back != 1 {
			t.Errorf("卡片上放回了 %d 个", got.Rounds[0].Back)
		}
		done, err = r.sv.Tasks.UndoPutBack(k.ID, n)
		r.must(err)
		if done.Files != 1 || len(done.Left) != 0 {
			t.Errorf("撤销完说 %+v", done)
		}
		has("a.txt", "支线改的 a")
		b.same()
	})
}
