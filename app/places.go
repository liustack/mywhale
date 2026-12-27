package app

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/chat"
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
func (w *Window) things(q string) []spot {
	now := w.sv.Now()
	var papers, works, chores []spot
	add := func(to *[]spot, sp spot, at time.Time) {
		if len(*to) < jumpEach {
			if when := kit.When(at, now); when != "" {
				sp.detail += " · " + when
			}
			sp.said = true
			*to = append(*to, sp)
		}
	}
	for _, k := range w.Roster.Everyone() {
		for _, f := range w.sv.Artifacts.Search(k.ID, q) {
			it := f.Look(func(entry int64) { w.jump.open.Set(false); w.show(k.ID, entry) })
			all := func() []files.File { return artifacts.Looks(w.sv.Artifacts.Files(k.ID)) }
			add(&papers, spot{id: "file-" + kit.Count1(int(f.ID)), icon: chat.FileIcon(f.Name), title: f.Name, detail: k.Name,
				do: func() { w.Peek.Look(it, all(), ui.Element{}) }, file: &it, all: all}, f.At)
		}
		for _, t := range w.sv.Tasks.Tasks(k.ID) {
			if hit(q, t.Title) {
				add(&works, spot{id: "task-" + kit.Count1(int(t.ID)), icon: kit.Task, title: t.Title, detail: k.Name + " · " + t.Word(), do: func() { w.toTask(t) }}, time.Time{})
			}
		}
		for _, r := range w.sv.Routines.Routines(k.ID) {
			if hit(q, r.Title, r.Spec.Prompt) {
				add(&chores, spot{id: "chore-" + kit.Count1(int(r.ID)), icon: kit.Routine, title: r.Title, detail: k.Name + " · " + r.When, do: func() {
					w.Go(k.ID)
					w.turn(leaf{kind: choreLeaf, id: r.ID})
				}}, time.Time{})
			}
		}
	}
	return slices.Concat(papers, works, chores)
}

// known 是技能、连接器和记忆里提到 q 的。技能和连接器去各自的窗口里看，记忆去记着它的那头鲸鱼那里。
func (w *Window) known(q string) []spot {
	var out, facts []spot
	if w.Skills != nil {
		for _, k := range w.sv.Skills.Search(q) {
			if len(out) == jumpEach {
				break
			}
			out = append(out, spot{id: "skill-" + kit.Count1(int(k.ID)), icon: kit.Skill, title: k.Title, detail: k.When, do: func() { w.toSkills(skills.At{ID: k.ID}) }})
		}
	}
	out = append(out, w.plugged(q)...)
	seen := map[int64]bool{} // 我的资料每头鲸鱼都有一份，只列一次
	for _, k := range w.Roster.Everyone() {
		for _, m := range w.sv.Memories.Memories(k.ID) {
			if len(facts) == jumpEach || seen[m.ID] || !hit(q, m.Text, m.Source) {
				continue
			}
			seen[m.ID] = true
			facts = append(facts, spot{id: "memory-" + kit.Count1(int(m.ID)), icon: kit.Memory, title: around(m.Text, q), detail: k.Name, said: true, do: func() {
				w.Go(k.ID)
				w.turn(leaf{kind: bookLeaf, id: m.ID})
			}})
		}
	}
	return append(out, facts...)
}

// plugged 是连接器里叫这个名字的，浏览器和操作电脑没开过也找得到。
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
	for _, c := range w.sv.Connectors.Connectors() {
		if !c.Browser {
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
