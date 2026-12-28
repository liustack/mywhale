package live

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/liustack/mywhale/app/computer"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/skill"
)

// extras 是给鲸鱼添的本事：技能、连接器、操作电脑、日历。界面看过的才留着，变了重读。
type extras struct {
	here lists[skills.Installed] // 装着的都在 0 名下，连接器也是
	root lists[skills.Root]      // 只有一份

	plugs   lists[connectors.Connector]
	sockets lists[connectors.Use]      // 按鲸鱼
	control lists[computer.Use]        // 只有一份，在 0 名下
	diaries lists[connectors.DiaryUse] // 也只有一份，照 connectors.Kept 排
}

func (x *extras) init(l *Live) {
	x.here, x.root = newLists(l, "installed skills", locales.ReadSkills, l.readInstalled), newLists(l, "folder of skills", locales.ReadSkills, l.readRoot)
	x.plugs, x.sockets = newLists(l, "connectors", locales.ReadConnectors, l.readConnectors), newLists(l, "its connectors", locales.ReadItsConnectors, l.readSockets)
	x.control = newLists(l, "computer", locales.ReadComputer, l.readControl)
	x.diaries = newLists(l, "calendars", locales.ReadDiaries, l.readDiaries)
}

func (x *extras) refreshSkills() error {
	return errors.Join(x.here.refresh(anyone), x.root.refresh(anyone))
}

func (x *extras) refreshPlugs() error {
	return errors.Join(x.plugs.refresh(anyone), x.sockets.refresh(anyone), x.control.refresh(anyone), x.diaries.refresh(anyone))
}

// together 把几份列表的变化并成一处来看。
func together(fn func(), of ...*signal) (stop func()) {
	var stops []func()
	for _, s := range of {
		stops = append(stops, s.watch(fn))
	}
	return func() {
		for _, stop := range stops {
			stop()
		}
	}
}

// 技能。

type library struct{ l *Live }

func (b library) Installed() []skills.Installed { return b.l.extras.here.of(0) }

func (b library) Root() skills.Root {
	if r := b.l.extras.root.of(0); len(r) > 0 {
		return r[0]
	}
	return skills.Root{}
}

func (b library) Again() error {
	return b.l.using(func() error { return b.l.eng.TryAgain(b.l.ctx, engine.SkillMissing) })
}

// readRoot 也看那个文件夹在不在：别的工具还没建它时，什么都没装，在访达里也显示不了它。
func (l *Live) readRoot(int64) ([]skills.Root, error) {
	at, unread := l.eng.SkillsFolder()
	_, err := os.Stat(at)
	return []skills.Root{{Path: at, Place: homely(at), Unread: unread, Absent: errors.Is(err, fs.ErrNotExist)}}, nil
}

// readInstalled 只算界面列着的那几头鲸鱼。
func (l *Live) readInstalled(int64) ([]skills.Installed, error) {
	shown := l.names()
	of := func(ids []int64) []int64 {
		return slices.DeleteFunc(slices.Clone(ids), func(id int64) bool { _, ok := shown[id]; return !ok })
	}
	all := l.eng.InstalledSkills()
	out := make([]skills.Installed, len(all))
	for i, k := range all {
		out[i] = skills.Installed{
			ID: skills.InstalledID(k.Folder), Name: k.Name, When: k.Description, Body: k.Body, ByName: k.ByName, Left: k.Left,
			Path: k.Path, Place: homely(k.Path), Changed: k.Changed, Missed: of(k.Missed), Waiting: of(k.Waiting),
		}
		for _, f := range k.Files {
			out[i].Files = append(out[i].Files, skills.Carried(f))
		}
		if k.Cause == "" {
			continue
		}
		out[i].Why, out[i].Detail = say(uninstalled, k.Cause, locales.ProblemUnknown), k.Why
		switch k.Cause {
		case engine.SkillNotTaken:
			out[i].Detail, out[i].Fixable = locales.MissedNotTakenDetail(), true
		case engine.SkillNotWritten, engine.SkillUnreadable:
			out[i].Fixable = true
		}
	}
	return out, nil
}

// uninstalled 是装着的技能为什么没到鲸鱼手上。
var uninstalled = map[engine.SkillCause]func() string{
	engine.SkillNoText: locales.MissedNoText, engine.SkillLostLink: locales.MissedLostLink, engine.SkillBadHead: locales.MissedBadHead,
	engine.SkillSameName: locales.MissedSameName, engine.SkillUnreadable: locales.MissedUnreadable, engine.SkillNoRoom: locales.MissedNoRoom,
	engine.SkillTooBig: func() string {
		return locales.MissedTooBig(kit.Count1(skill.MaxInstalledFiles), kit.Bytes(skill.MaxInstalledBytes))
	},
	engine.SkillNotWritten: locales.MissedNotCopied, engine.SkillNotTaken: locales.MissedNotTaken,
}

// homely 把用户的文件夹写成 ~。
func homely(path string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	if rest, ok := strings.CutPrefix(path, home+"/"); ok {
		return "~/" + rest
	}
	return path
}

func (b library) Watch(fn func()) (stop func()) {
	x := &b.l.extras
	return together(fn, &x.here.signal, &x.root.signal)
}
