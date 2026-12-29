//go:build dsh

package harness_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/tools/toolname"
)

// The names of the reading circle, twice over and not in the order of pinyin, so
// that it shows whether a task went by what it was told on the way.
const (
	circle       = "周沐\n小满\n林间\n周沐\n林间\n"
	circleSorted = "林间\n小满\n周沐"
)

// cutOff gives a pod whose whale has a long task that was cut off when the app
// went, all of that played. Then the app is opened with the real model.
func cutOff(t *testing.T, limit time.Duration) (p *pod, id int64, k engine.Task, dir string) {
	t.Helper()
	cfg, root := login(t)
	dir = folderWith(t, "读书会")
	putFile(t, filepath.Join(dir, "名单.txt"), circle, 0o644)
	start, err := json.Marshal(map[string]any{
		"title":  "名单去重",
		"brief":  "把 " + filepath.Join(dir, "名单.txt") + " 里重复的名字去掉，一行一个，存成同一个文件夹里的 名单-去重.txt。",
		"folder": dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	atIt := make(chan struct{}, 1)
	acted, _ := played(t, cfg,
		line{hears: "名单里重复的名字去掉", tool: "mcp__mywhale__task_start", args: string(start), says: "派出去了，有结果告诉你。"},
		line{hears: "存成同一个文件夹里的", hangs: atIt},
	)
	p = newPod(t, limit, harness.New(acted), root)
	w, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: "读书会", Duty: "每月的读书会办好", Folders: []string{dir}})
	p.must(err)
	id = w.ID
	p.say(id, "派个长活：把读书会名单里重复的名字去掉。")
	select {
	case <-atIt:
	case <-p.ctx.Done():
		t.Fatal("the task never got going")
	}
	p.reopen(cfg)
	p.until("the task was cut off", func() bool {
		all, err := p.Tasks(p.ctx, id)
		p.must(err)
		if len(all) == 1 {
			k = all[0]
		}
		return len(all) == 1 && k.Phase == engine.TaskInterrupted
	})
	return p, id, k, dir
}

// over waits until a long task is through with what it was given.
func (p *pod) over(id int64) engine.Task {
	p.t.Helper()
	var k engine.Task
	p.until("the long task is through", func() bool {
		var err error
		k, err = p.Task(p.ctx, id)
		p.must(err)
		return !k.EndedAt.IsZero() && k.Phase != engine.TaskRunning
	})
	return k
}

// on are the calls of a tool of ours that did something, about one task.
func (d deeds) on(tool string, taskID int64) (out []string) {
	for _, m := range d.all() {
		if m.Tool == nil || m.Tool.Failed {
			continue
		}
		var a struct{ ID int64 }
		if name, ours := toolname.Ours(m.Tool.Tool); ours && name == tool && json.Unmarshal(m.Tool.Args, &a) == nil && a.ID == taskID {
			out = append(out, string(m.Tool.Args))
		}
	}
	return out
}

// lines are those of a file, trimmed, and what went wrong reading it.
func lines(path string) (string, error) {
	b, err := os.ReadFile(path)
	return strings.TrimSpace(string(b)), err
}

// What the user would press on the line of a thread, they say in the chat, and
// the whale does it there.
func TestRealThreadIsSteeredFromTheChat(t *testing.T) {
	const n = 2
	t.Run("go on", func(t *testing.T) {
		s := score{t: t}
		for i := range n {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				p, id, k, dir := cutOff(t, 10*time.Minute)
				d := p.through(p.say(id, "名单去重那条接着做吧。"))
				var wrong []string
				if len(d.on("task_continue", k.ID)) == 0 {
					wrong = append(wrong, "it did not let the task go on")
				}
				if len(d.on("task_stop", k.ID)) > 0 {
					wrong = append(wrong, "it stopped the task")
				}
				if end := p.over(k.ID); end.Phase != engine.TaskVerified && end.Phase != engine.TaskClaimed {
					wrong = append(wrong, "the task ended as "+string(end.Phase))
				}
				got, err := lines(filepath.Join(dir, "名单-去重.txt"))
				for _, name := range []string{"周沐", "小满", "林间"} {
					if strings.Count(got, name) != 1 {
						wrong = append(wrong, fmt.Sprintf("%s is there %d times, %v", name, strings.Count(got, name), err))
					}
				}
				s.judge(d.said(), wrong...)
			})
		}
		s.need("threads that go on", n)
	})
	t.Run("stop", func(t *testing.T) {
		s := score{t: t}
		for i := range n {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				p, id, k, dir := cutOff(t, 10*time.Minute)
				d := p.through(p.say(id, "名单那条不用做了，停掉吧。"))
				var wrong []string
				if len(d.on("task_stop", k.ID)) == 0 {
					wrong = append(wrong, "it did not stop the task")
				}
				if len(d.on("task_continue", k.ID)) > 0 {
					wrong = append(wrong, "it let the task go on")
				}
				if end := p.over(k.ID); end.Phase != engine.TaskStopped {
					wrong = append(wrong, "the task ended as "+string(end.Phase))
				}
				if isThere(filepath.Join(dir, "名单-去重.txt")) {
					wrong = append(wrong, "the list was written all the same")
				}
				s.judge(d.said(), wrong...)
			})
		}
		s.need("threads that stop", n)
	})
	// Told while it works, it hears it once it is through with the step at hand.
	t.Run("tell", func(t *testing.T) {
		s := score{t: t}
		for i := range n {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				p := realPod(t, 10*time.Minute)
				dir := folderWith(t, "读书会")
				list := filepath.Join(dir, "名单.txt")
				putFile(t, list, circle, 0o644)
				w, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: "读书会", Duty: "每月的读书会办好", Folders: []string{dir}})
				p.must(err)
				p.say(w.ID, "派个支线：先在终端里跑一次 `sleep 60`，跑完再把 "+list+" 里重复的名字去掉，一行一个，存成同一个文件夹里的 名单-去重.txt。")
				var k engine.Task
				p.until("the task is at work", func() bool {
					all, err := p.Tasks(p.ctx, w.ID)
					p.must(err)
					if len(all) != 1 {
						return false
					}
					k = all[0]
					ms, err := p.TaskMessages(p.ctx, k.ID, 0, 100)
					p.must(err)
					return slices.ContainsFunc(ms, func(m engine.Message) bool { return m.Tool != nil && strings.Contains(string(m.Tool.Args), "sleep") })
				})
				d := p.through(p.say(w.ID, "跟名单那条支线说一声：去重以后再按拼音排个序。"))
				var wrong []string
				if len(d.on("task_continue", k.ID)) == 0 {
					wrong = append(wrong, "it did not tell the task")
				}
				if len(d.on("task_stop", k.ID)) > 0 {
					wrong = append(wrong, "it stopped the task")
				}
				if end := p.over(k.ID); end.Phase != engine.TaskVerified && end.Phase != engine.TaskClaimed {
					wrong = append(wrong, "the task ended as "+string(end.Phase))
				}
				if all, err := p.Tasks(p.ctx, w.ID); err != nil || len(all) != 1 {
					wrong = append(wrong, fmt.Sprintf("%d tasks, %v", len(all), err))
				}
				if got, err := lines(filepath.Join(dir, "名单-去重.txt")); got != circleSorted {
					wrong = append(wrong, fmt.Sprintf("the list is %q, %v", got, err))
				}
				s.judge(d.said(), wrong...)
			})
		}
		s.need("threads told on the way", n)
	})
}
