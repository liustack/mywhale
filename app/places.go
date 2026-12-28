package app

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/locales"
)

// 搜索里除了鲸鱼、说过的话和命令，还找得到的东西。每一样最多列几条，多了就该再多打几个字。
const jumpEach = 4

// things 是文件、后台任务和例行任务里提到 q 的。文件点了就地看，另外两样去看它。
func (w *Window) things(q string, c scope) []spot {
	now := w.sv.Now()
	var papers, works, chores []spot
	add := func(to *[]spot, sp spot, at time.Time) {
		if len(*to) < c.most(jumpEach) {
			if when := kit.When(at, now); when != "" {
				sp.detail += " · " + when
			}
			sp.said = true
			*to = append(*to, sp)
		}
	}
	for _, k := range w.among(c) {
		if c.takes(findFiles) {
			for _, f := range w.sv.Artifacts.Search(k.ID, q) {
				if !c.within(f.At, f.At, now) {
					continue
				}
				it := f.Look(func(entry int64) { w.jump.open.Set(false); w.show(k.ID, entry) })
				all := func() []files.File { return artifacts.Looks(w.sv.Artifacts.Files(k.ID)) }
				add(&papers, spot{id: "file-" + kit.Count1(int(f.ID)), icon: kit.FileIcon(f.Name), title: f.Name, detail: k.Name,
					do: func() { w.Peek.Look(it, all(), ui.Element{}) }, file: &it, all: all}, f.At)
			}
		}
		if c.takes(findTasks) {
			for _, t := range w.sv.Tasks.Tasks(k.ID) {
				ended := t.Ended
				if ended.IsZero() { // 还没完，到这会儿都算
					ended = now
				}
				if hit(q, t.Title) && c.within(t.Started, ended, now) {
					add(&works, spot{id: "task-" + kit.Count1(int(t.ID)), icon: kit.Task, title: t.Title, detail: k.Name + " · " + t.Word(), do: func() { w.toTask(t) }}, time.Time{})
				}
			}
		}
		if c.takes(findRoutines) {
			for _, r := range w.sv.Routines.Routines(k.ID) {
				if hit(q, r.Title, r.Spec.Prompt) && c.within(r.Ran, r.Ran, now) {
					add(&chores, spot{id: "chore-" + kit.Count1(int(r.ID)), icon: kit.Routine, title: r.Title, detail: k.Name + " · " + r.When, do: func() {
						w.Go(k.ID)
						w.turn(leaf{kind: choreLeaf, id: r.ID})
					}}, time.Time{})
				}
			}
		}
	}
	return slices.Concat(papers, works, chores)
}

// known 是技能、连接器和记忆里提到 q 的。技能和连接器去各自的窗口里看，记忆去记着它的那头鲸鱼那里。
func (w *Window) known(q string, c scope) []spot {
	now := w.sv.Now()
	var out, facts []spot
	if w.Skills != nil && c.takes(findSkills) {
		owned := w.owns(c)
		here, kept := skills.Search(w.sv.Skills, q)
		for _, k := range here { // 每头鲸鱼都有
			if len(out) == c.most(jumpEach) {
				break
			}
			if c.within(k.Changed, k.Changed, now) {
				out = append(out, spot{id: "skill-" + kit.Count1(int(k.ID)), icon: kit.Skill, title: k.Name, detail: k.When, do: func() { w.toSkills(skills.At{ID: k.ID}) }})
			}
		}
		for _, k := range kept {
			if len(out) == c.most(jumpEach) {
				break
			}
			if owned(k.ID) && c.within(k.Changed, k.Changed, now) {
				out = append(out, spot{id: "skill-" + kit.Count1(int(k.ID)), icon: kit.Skill, title: k.Title, detail: k.When, do: func() { w.toSkills(skills.At{ID: k.ID}) }})
			}
		}
	}
	if !c.on() {
		out = append(out, w.plugged(q)...)
	}
	if !c.takes(findMemories) {
		return out
	}
	seen := map[int64]bool{} // 我的资料每头鲸鱼都有一份，只列一次
	for _, k := range w.among(c) {
		for _, m := range w.sv.Memories.Memories(k.ID) {
			if len(facts) == c.most(jumpEach) || seen[m.ID] || !hit(q, m.Text, m.Source, m.Full) || !c.within(m.At, m.At, now) {
				continue
			}
			seen[m.ID] = true
			facts = append(facts, spot{id: "memory-" + kit.Count1(int(m.ID)), icon: kit.Memory, title: around(m.Text, q), detail: k.Name, said: true, do: func() {
				w.Go(k.ID)
				if m.Full != "" {
					w.recall(k.ID, m.ID)
					return
				}
				w.turn(leaf{kind: bookLeaf, id: m.ID})
			}})
		}
	}
	return append(out, facts...)
}

// plugged 是连接器里叫这个名字的，自带的没开过也找得到。
func (w *Window) plugged(q string) (out []spot) {
	if w.Connectors == nil {
		return nil
	}
	add := func(id int64, title string) {
		if len(out) < jumpEach && hit(q, title) {
			out = append(out, spot{id: "connector-" + kit.Count1(int(id)), icon: kit.Plug, title: title, detail: locales.SettingsConnectors(), do: func() { w.toConnectors(connectors.At{ID: id}) }})
		}
	}
	add(connectors.BrowserID, locales.SettingsBrowser())
	add(connectors.ComputerID, locales.SettingsComputer())
	for _, d := range connectors.Kept {
		add(d.ID(), d.Title())
	}
	for _, c := range w.sv.Connectors.Connectors() {
		if !c.Built() {
			add(c.ID, c.Title)
		}
	}
	return out
}

// hit 报告几段字里有没有提到 q，不分大小写。
func hit(q string, in ...string) bool {
	return strings.Contains(strings.ToLower(strings.Join(in, "\n")), strings.ToLower(q))
}

// toTask 去一个任务：对话停在它那一行，再推进来它自己的那一页。
func (w *Window) toTask(t tasks.Task) {
	w.show(t.Whale, cmp.Or(t.Card, w.threadOf(t.Whale).EntryOf(t.ID)))
	w.openWork(t.ID)
}
