package live

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/liustack/mywhale/app/approvals"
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
	here   lists[skills.Installed] // 装着的都在 0 名下，存下的、草稿和连接器也是
	root   lists[skills.Root]      // 只有一份
	skills lists[skills.Skill]
	drafts lists[skills.Draft]
	shelf  lists[skills.Shelf] // 每头鲸鱼一份
	uses   lists[skills.Use]   // 按技能

	plugs   lists[connectors.Connector]
	sockets lists[connectors.Use]      // 按鲸鱼
	control lists[computer.Use]        // 只有一份，在 0 名下
	diaries lists[connectors.DiaryUse] // 也只有一份，照 connectors.Kept 排
}

func (x *extras) init(l *Live) {
	x.here, x.root = newLists(l, "installed skills", locales.ReadSkills, l.readInstalled), newLists(l, "folder of skills", locales.ReadSkills, l.readRoot)
	x.skills, x.drafts = newLists(l, "skills", locales.ReadSkills, l.readSkills), newLists(l, "skill drafts", locales.ReadSkillDrafts, l.readSkillDrafts)
	x.shelf, x.uses = newLists(l, "its skills", locales.ReadItsSkills, l.readShelf), newLists(l, "skill uses", locales.ReadSkillUsers, l.readUses)
	x.plugs, x.sockets = newLists(l, "connectors", locales.ReadConnectors, l.readConnectors), newLists(l, "its connectors", locales.ReadItsConnectors, l.readSockets)
	x.control = newLists(l, "computer", locales.ReadComputer, l.readControl)
	x.diaries = newLists(l, "calendars", locales.ReadDiaries, l.readDiaries)
}

func (x *extras) refreshSkills() error {
	return errors.Join(x.here.refresh(anyone), x.root.refresh(anyone), x.skills.refresh(anyone), x.drafts.refresh(anyone), x.shelf.refresh(anyone), x.uses.refresh(anyone))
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
func (b library) Skills() []skills.Skill        { return b.l.extras.skills.of(0) }
func (b library) Drafts() []skills.Draft        { return b.l.extras.drafts.of(0) }

func (b library) Root() skills.Root {
	if r := b.l.extras.root.of(0); len(r) > 0 {
		return r[0]
	}
	return skills.Root{}
}

func (b library) Again() error {
	return b.l.using(func() error { return b.l.eng.TryAgain(b.l.ctx, engine.SkillMissing) })
}

func (l *Live) readRoot(int64) ([]skills.Root, error) {
	at, unread := l.eng.SkillsFolder()
	return []skills.Root{{Path: at, Place: homely(at), Unread: unread}}, nil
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
	return together(fn, &x.here.signal, &x.root.signal, &x.skills.signal, &x.drafts.signal, &x.shelf.signal, &x.uses.signal)
}

func (b library) OfWhale(whaleID int64) skills.Shelf {
	if s := b.l.extras.shelf.of(whaleID); len(s) > 0 {
		return s[0]
	}
	return skills.Shelf{}
}

func (b library) Uses(id int64) []skills.Use { return b.l.extras.uses.of(id) }

func skillOf(k engine.SkillItem) skills.Skill {
	return skills.Skill{ID: k.ID, Name: k.Name, Title: k.Title, When: k.Description, Everyone: k.Everyone, Files: k.Files, Changed: k.UpdatedAt,
		From: skills.Place{Whale: k.Source.WhaleID, From: k.Source.FromID, To: k.Source.ToID}}
}

func (l *Live) readSkills(int64) ([]skills.Skill, error) { return skillsOf(l.eng.Skills(l.ctx)) }

func skillsOf(all []engine.SkillItem, err error) ([]skills.Skill, error) {
	out := make([]skills.Skill, len(all))
	for i, k := range all {
		out[i] = skillOf(k)
	}
	return out, err
}

func (b library) Search(query string) []skills.Skill {
	if strings.TrimSpace(query) == "" {
		return b.Skills()
	}
	out, err := skillsOf(b.l.eng.SearchSkills(b.l.ctx, query))
	if err != nil {
		b.l.faults.tell(plain(reading(locales.ReadSkills, err)))
	}
	return out
}

func textOf(c engine.SkillContent) skills.Text {
	t := skills.Text{Name: c.Name, Title: c.Title, When: c.Description, Body: c.Body}
	for _, f := range c.Files {
		t.Files = append(t.Files, skills.File{Path: f.Path, Content: f.Content})
	}
	return t
}

func contentOf(t skills.Text) engine.SkillContent {
	c := engine.SkillContent{Name: t.Name, Title: t.Title, Description: t.When, Body: t.Body}
	for _, f := range t.Files {
		c.Files = append(c.Files, engine.SkillFile{Path: f.Path, Content: f.Content})
	}
	return c
}

var shortName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

var errShortName = &saying{locales.ErrorShortName}

// check 先说清最常见的几种没填好，说得比引擎细。别的由引擎拦。
func check(t skills.Text) error {
	switch {
	case strings.TrimSpace(t.Title) == "":
		return &saying{locales.ErrorWhaleNameless}
	case strings.TrimSpace(t.When) == "":
		return &saying{locales.ErrorSkillWhen}
	case strings.TrimSpace(t.Body) == "":
		return &saying{locales.ErrorSkillHow}
	case len(t.Body) > skill.MaxBody:
		return &saying{locales.ErrorSkillLong}
	}
	return nil
}

func (b library) Text(id int64) (skills.Text, error) {
	k, err := b.l.eng.Skill(b.l.ctx, id)
	return textOf(k.Content), plain(err)
}

func (b library) Update(id int64, t skills.Text) error {
	if err := check(t); err != nil {
		return err
	}
	return b.l.using(func() error {
		_, err := b.l.eng.UpdateSkill(b.l.ctx, id, contentOf(t))
		return err
	})
}

var skillStates = map[engine.SkillState]skills.State{
	engine.SkillOff: skills.Off, engine.SkillWaiting: skills.Waiting, engine.SkillInForce: skills.InForce, engine.SkillFailed: skills.Failed,
}

// missed 是开着的技能为什么没到鲸鱼手上。
var missed = map[engine.SkillCause]func() string{
	engine.SkillNotWritten: locales.MissedNotWritten,
	engine.SkillTampered:   locales.MissedTampered,
	engine.SkillNotTaken:   locales.MissedNotTaken,
}

func useOf(u engine.SkillUse) skills.Use {
	out := skills.Use{Skill: u.SkillID, Whale: u.WhaleID, Own: u.Own, State: skillStates[u.State], Detail: u.Detail}
	if u.Cause != "" {
		out.Why = say(missed, u.Cause, locales.ProblemUnknown)
	}
	if u.Cause == engine.SkillNotTaken && out.Detail == "" { // dsh 只是没列出它，没有给原话
		out.Detail = locales.MissedNotTakenDetail()
	}
	return out
}

func (l *Live) readShelf(whaleID int64) ([]skills.Shelf, error) {
	s, err := l.eng.WhaleSkills(l.ctx, whaleID)
	if err != nil {
		return nil, gone(err)
	}
	out := skills.Shelf{Strangers: s.Unknown, Dir: s.Dir}
	for _, u := range s.Uses {
		out.Uses = append(out.Uses, useOf(u))
	}
	return []skills.Shelf{out}, nil
}

// readUses 是一个技能在界面列着的每头鲸鱼那里怎么样。
func (l *Live) readUses(id int64) ([]skills.Use, error) {
	all, err := l.eng.SkillUses(l.ctx, id)
	if errors.Is(err, skill.ErrNotFound) {
		return nil, nil // 刚删掉
	}
	shown := l.names()
	var out []skills.Use
	for _, u := range all {
		if _, ok := shown[u.WhaleID]; ok {
			out = append(out, useOf(u))
		}
	}
	return out, err
}

// 草稿。

var phases = map[skill.DraftState]skills.Phase{skill.DraftWriting: skills.Writing, skill.DraftReady: skills.Ready, skill.DraftFailed: skills.Unformed}

var unformed = map[string]func() string{
	engine.DraftInterrupted: locales.DraftWhyQuit, engine.DraftNotSent: locales.DraftWhyNotSent, engine.DraftNotWritten: locales.DraftWhyNothing,
}

func (l *Live) readSkillDrafts(int64) ([]skills.Draft, error) {
	all, err := l.eng.SkillDrafts(l.ctx)
	out := make([]skills.Draft, len(all))
	for i, d := range all {
		out[i] = skills.Draft{
			ID: d.ID, Whale: d.Source.WhaleID, From: d.Source.FromID, To: d.Source.ToID, Hint: d.Hint, Improves: d.SkillID,
			Phase: phases[d.State], Text: textOf(d.Content), At: d.CreatedAt, Edited: d.UpdatedAt,
		}
		if d.Problem != "" {
			out[i].Why = say(unformed, d.Problem, locales.ProblemUnknown)
		}
	}
	return out, err
}

func (b library) Ask(whaleID, from, to int64, hint string, improves int64) error {
	done, err := b.l.work.begin()
	if err != nil {
		return err
	}
	defer done()
	_, err = b.l.eng.AskForSkill(b.l.ctx, whaleID, engine.SkillAsk{From: from, To: to, Hint: hint, Improves: improves})
	return plain(err)
}

func (b library) Drop(draft int64) error {
	return b.l.using(func() error { return b.l.eng.DropSkillDraft(b.l.ctx, draft) })
}

// laySkill 是一份技能草稿的卡片：全文都摊开，你看到什么，点头的就是什么。
// now 是它要改的技能原来的样子，空的就只要标题。
func (l *Live) laySkill(r *approvals.Request, a engine.Ask, now *still) {
	var p engine.SkillProposal
	if json.Unmarshal(a.Args, &p) != nil {
		r.Title, r.Raw = locales.DraftTitlePlain(), string(a.Args)
		return
	}
	r.Skill = p.DraftID
	r.Title = locales.DraftTitleNew(p.Title)
	r.Why = locales.DraftWhenIs(p.Description)
	if p.Improves != 0 {
		r.Title = locales.DraftTitleOld(p.Title)
	}
	if now == nil {
		return
	}
	was := map[string]string{}
	if p.Improves != 0 {
		if now.skill == nil {
			k, err := l.eng.Skill(l.ctx, p.Improves)
			now.skill = &oldSkill{k, err}
		}
		switch old, err := now.skill.Skill, now.skill.err; {
		case err == nil:
			was["SKILL.md"] = old.Body
			for _, f := range old.Files {
				was[f.Path] = string(f.Content)
			}
		case !errors.Is(err, skill.ErrNotFound):
			r.Raw = locales.DraftOldUnreadable(err.Error())
		}
	}
	put := func(path, text string) {
		before, had := was[path]
		delete(was, path)
		if !had || before != text {
			r.Changes = append(r.Changes, approvals.Change{Path: path, Before: before, After: text, New: !had})
		}
	}
	put("SKILL.md", p.Body)
	for _, f := range p.Files {
		put(f.Path, f.Text)
	}
	for _, path := range slices.Sorted(maps.Keys(was)) {
		r.Changes = append(r.Changes, approvals.Change{Path: path, Before: was[path], Removed: true})
	}
}
