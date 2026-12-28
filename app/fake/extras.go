package fake

import (
	"cmp"
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/computer"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/skills"
	"github.com/liustack/mywhale/locales"
)

// extras 是技能、连接器和操作电脑的开关。
type extras struct {
	installed []skills.Installed
	unread    string // 装技能的文件夹读不出来，这是原话
	skills    []skill
	drafts    []skills.Draft
	steps     string             // 草稿里的做法，空的就是平常那几条
	foreign   map[int64][]string // 别人放进鲸鱼技能文件夹里的
	plugs     []connectors.Connector
	switched  map[[2]int64]bool             // 连接器在哪头鲸鱼那里单独开了关了
	sockets   map[[2]int64]connectors.State // 开着的在哪头鲸鱼那里还不能用，没有就是能用
	control   computer.Use
	at        computer.At // 谁在用电脑
	seen      image.Image // 它看到的画面
	diaries   map[connectors.Diary]connectors.DiaryUse
	prefs     prefs
	oldLogins bool
}

type skill struct {
	skills.Skill
	text     skills.Text
	switched map[int64]bool
	state    map[int64]skills.Use // 开着的在哪头鲸鱼那里还没拿到，没有就是在用
}

func (k skill) use(whale int64) skills.Use {
	on, own := k.switched[whale]
	switch u, odd := k.state[whale]; {
	case own && !on || !own && !k.Everyone:
		return skills.Use{Skill: k.ID, Whale: whale, Own: own, State: skills.Off}
	case odd:
		u.Skill, u.Whale, u.Own = k.ID, whale, own
		return u
	}
	return skills.Use{Skill: k.ID, Whale: whale, Own: own, State: skills.InForce}
}

// 技能。

type library struct{ w *World }

// Installed 照文件夹的名字排。
func (b library) Installed() []skills.Installed {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	return slices.Clone(b.w.extras.installed)
}

func (b library) Root() skills.Root {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	return skills.Root{Path: skillsPath, Place: skillsPath, Unread: b.w.extras.unread}
}

// skillsPath 是演的那个文件夹，这台电脑上没有它也不要紧。
const skillsPath = "~/.agents/skills"

// Again 过一会儿就都到手了，读不出来的文件夹也好了。
func (b library) Again() error {
	b.w.after(50, func() {
		b.w.mu.Lock()
		for i := range b.w.extras.installed {
			if k := &b.w.extras.installed[i]; k.Fixable {
				k.Why, k.Detail, k.Fixable, k.Missed = "", "", false, nil
			}
		}
		for _, k := range b.w.extras.skills {
			clear(k.state)
		}
		b.w.extras.unread = ""
		b.w.mu.Unlock()
		b.w.changed()
	})
	return nil
}

// Install 装上一个，像你用别的工具装的那样。同名的换掉。
func (w *World) Install(k skills.Installed) {
	k.ID = skills.InstalledID(k.Name)
	k.Path = skillsPath + "/" + k.Name
	k.Place = k.Path
	w.mu.Lock()
	all := slices.DeleteFunc(slices.Clone(w.extras.installed), func(x skills.Installed) bool { return x.ID == k.ID })
	w.extras.installed = append(all, k)
	slices.SortFunc(w.extras.installed, func(a, b skills.Installed) int { return cmp.Compare(a.Name, b.Name) })
	w.mu.Unlock()
	w.changed()
}

// Uninstall 把一个从那个文件夹里拿走。
func (w *World) Uninstall(name string) {
	w.mu.Lock()
	w.extras.installed = slices.DeleteFunc(slices.Clone(w.extras.installed), func(x skills.Installed) bool { return x.Name == name })
	w.mu.Unlock()
	w.changed()
}

// LoseSkills 让那个文件夹读不出来。
func (w *World) LoseSkills(why string) {
	w.mu.Lock()
	w.extras.unread = why
	w.mu.Unlock()
	w.changed()
}

func (b library) Skills() []skills.Skill {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	out := []skills.Skill{}
	for _, k := range b.w.extras.skills {
		out = append(out, k.Skill)
	}
	slices.SortFunc(out, func(a, b skills.Skill) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

func (b library) Search(query string) []skills.Skill {
	return slices.DeleteFunc(b.Skills(), func(k skills.Skill) bool {
		return !strings.Contains(strings.ToLower(k.Title+k.Name+k.When), strings.ToLower(query))
	})
}

func (b library) Watch(fn func()) func() { return b.w.watch(fn) }

// edit 改一个技能，f 拿着锁。
func (b library) edit(id int64, f func(k *skill)) error {
	b.w.mu.Lock()
	i := slices.IndexFunc(b.w.extras.skills, func(k skill) bool { return k.ID == id })
	if i < 0 {
		b.w.mu.Unlock()
		return errNotFound
	}
	f(&b.w.extras.skills[i])
	b.w.mu.Unlock()
	b.w.changed()
	return nil
}

func (b library) Text(id int64) (t skills.Text, err error) {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	for _, k := range b.w.extras.skills {
		if k.ID == id {
			return k.text, nil
		}
	}
	return t, errNotFound
}

// add 存下一个新的。
func (b library) add(was skills.Skill, t skills.Text) (int64, error) {
	b.w.mu.Lock()
	k := skill{Skill: skills.Skill{ID: b.w.id(), Everyone: was.Everyone, From: was.From}, switched: map[int64]bool{}, state: map[int64]skills.Use{}}
	k.fill(t, b.w.now())
	b.w.extras.skills = append(b.w.extras.skills, k)
	b.w.mu.Unlock()
	b.w.changed()
	return k.ID, nil
}

func (k *skill) fill(t skills.Text, now time.Time) {
	t.Name = cmp.Or(t.Name, fmt.Sprintf("skill-%d", k.ID))
	k.Name, k.Title, k.When, k.Files, k.Changed, k.text = t.Name, t.Title, t.When, len(t.Files), now, t
}

func (b library) Update(id int64, t skills.Text) error {
	return b.edit(id, func(k *skill) { k.fill(t, b.w.now()) })
}

// setForWhale 刚打开时要等一会儿，dsh 说它拿到了才算在用。
func (b library) setForWhale(id, whale int64, on bool) error {
	if on {
		b.w.after(50, func() { b.edit(id, func(k *skill) { delete(k.state, whale) }) })
	}
	return b.edit(id, func(k *skill) {
		if k.switched[whale] = on; k.Everyone == on {
			delete(k.switched, whale)
		}
		k.state[whale] = skills.Use{State: skills.Waiting}
	})
}

func (b library) OfWhale(whale int64) skills.Shelf {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	out := skills.Shelf{Dir: fmt.Sprintf("~/Library/Application Support/mywhale/skills/%d", whale)}
	for _, k := range b.w.extras.skills {
		out.Uses = append(out.Uses, k.use(whale))
	}
	out.Strangers = slices.Clone(b.w.extras.foreign[whale])
	return out
}

func (b library) Uses(id int64) []skills.Use {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	var out []skills.Use
	for _, k := range b.w.extras.skills {
		for _, w := range b.w.whales {
			if k.ID == id {
				out = append(out, k.use(w.ID))
			}
		}
	}
	return out
}

func (b library) Drafts() []skills.Draft {
	b.w.mu.Lock()
	defer b.w.mu.Unlock()
	return slices.Clone(b.w.extras.drafts)
}

// Steps 定下以后写的草稿里做法是什么。
func (w *World) Steps(body string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.extras.steps = body
}

// Ask 是没写成的草稿再来一次，和真的一样，记进记忆。
func (b library) Ask(whale, _, to int64, hint string, _ int64) error {
	return book(b).Keep(whale, to, locales.WayKeepSayOf(hint))
}

// OldDraft 演示老版本的鲸鱼写的一份技能草稿：写一会儿就写好，对话里多一张卡片。现在的鲸鱼不写草稿了，
// 从前写的还等着你收下。
func (w *World) OldDraft(whale, from, to int64, hint string, improves int64) {
	w.mu.Lock()
	d := skills.Draft{ID: w.id(), Whale: whale, From: from, To: to, Hint: hint, Improves: improves, Phase: skills.Writing, At: w.now(), Edited: w.now()}
	w.extras.drafts = slices.Insert(w.extras.drafts, 0, d)
	w.mu.Unlock()
	w.changed()
	w.after(60, func() {
		text := skills.Text{Name: "from-chat", Title: cmp.Or(hint, "刚才这套做法"), When: "再碰到同样的事时用", Body: "1. 先列要点。\n2. 每一点配一个数字，数字都来自原始资料。\n3. 写完念一遍，念不顺的改短。"}
		w.mu.Lock()
		text.Body = cmp.Or(w.extras.steps, text.Body)
		i := slices.IndexFunc(w.extras.drafts, func(x skills.Draft) bool { return x.ID == d.ID })
		if i < 0 {
			w.mu.Unlock()
			return
		}
		title, change := "存成技能：", approvals.Change{Path: "SKILL.md", New: true}
		if j := slices.IndexFunc(w.extras.skills, func(k skill) bool { return k.ID == improves }); j >= 0 { // 照原来的改
			was := w.extras.skills[j].text
			text.Name, text.Title, text.When, text.Files = was.Name, was.Title, was.When, was.Files
			text.Body = was.Body + "\n4. 写完念一遍，念不顺的改短。"
			title, change.New, change.Before = "改技能：", false, was.Body
		}
		change.After = text.Body
		w.extras.drafts[i].Phase, w.extras.drafts[i].Text = skills.Ready, text
		e := w.add(whale, chat.Entry{Kind: chat.Approval, Request: &approvals.Request{
			ID: w.id(), Whale: whale, Skill: d.ID, Title: title + text.Title, Why: "什么时候用：" + text.When, Verdict: approvals.Pending, At: w.now(),
			Changes: []approvals.Change{change},
		}})
		w.mu.Unlock()
		w.emit(whale, chat.Event{What: chat.Added, Entry: e})
		w.changed()
	})
}

// settle 定下一份草稿的卡片。
func (b library) settle(draft int64, v approvals.Verdict) {
	b.w.mu.Lock()
	b.w.extras.drafts = slices.DeleteFunc(b.w.extras.drafts, func(d skills.Draft) bool { return d.ID == draft })
	b.w.mu.Unlock()
	b.w.changed()
	desk(b).touch(func(e *chat.Entry) bool {
		return e.Request != nil && e.Request.Skill == draft && e.Request.Verdict == approvals.Pending
	}, func(e *chat.Entry) {
		r := *e.Request
		r.Verdict = v
		e.Request = &r
	})
}

// accept 收下一份草稿，照卡片上的样子。
func (b library) accept(draft int64) error {
	b.w.mu.Lock()
	i := slices.IndexFunc(b.w.extras.drafts, func(d skills.Draft) bool { return d.ID == draft && d.Phase == skills.Ready })
	var d skills.Draft
	if i >= 0 {
		d = b.w.extras.drafts[i]
	}
	b.w.mu.Unlock()
	if i < 0 {
		return errNotFound
	}
	id, err := d.Improves, error(nil)
	if id != 0 {
		err = b.Update(id, d.Text)
	} else {
		id, err = b.add(skills.Skill{Everyone: true, From: skills.Place{Whale: d.Whale, From: d.From, To: d.To}}, d.Text)
	}
	if err != nil {
		return err
	}
	b.settle(draft, approvals.Approved)
	return b.setForWhale(id, d.Whale, true)
}

func (b library) Drop(draft int64) error {
	b.settle(draft, approvals.Denied)
	return nil
}

// decided 是在卡片上点了头或者没点头。
func (w *World) decided(draft int64, v approvals.Verdict) error {
	b := library{w}
	if v != approvals.Approved {
		return b.Drop(draft)
	}
	return b.accept(draft)
}

// 连接器。

type rack struct{ w *World }

func (k rack) Connectors() []connectors.Connector {
	k.w.mu.Lock()
	defer k.w.mu.Unlock()
	out := slices.Clone(k.w.extras.plugs)
	for i := range out {
		out[i].Tools, out[i].Values = slices.Clone(out[i].Tools), slices.Clone(out[i].Values)
	}
	slices.SortFunc(out, func(a, b connectors.Connector) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

func (k rack) Watch(fn func()) func() { return k.w.watch(fn) }

func (k rack) edit(id int64, f func(c *connectors.Connector)) error {
	k.w.mu.Lock()
	i := slices.IndexFunc(k.w.extras.plugs, func(c connectors.Connector) bool { return c.ID == id })
	if i < 0 {
		k.w.mu.Unlock()
		return errNotFound
	}
	f(&k.w.extras.plugs[i])
	k.w.mu.Unlock()
	k.w.changed()
	return nil
}

// hide 收下密钥就不再给出来。
func hide(d connectors.Definition) connectors.Definition {
	d.Values = slices.Clone(d.Values)
	for i := range d.Values {
		if d.Values[i].Secret {
			d.Values[i].Value = ""
		}
	}
	return d
}

func (k rack) Add(d connectors.Definition, everyone bool) (int64, error) {
	if d.Title == "" || d.Command == "" && d.URL == "" {
		return 0, errors.New("名字和怎么连都要写")
	}
	k.w.mu.Lock()
	c := connectors.Connector{ID: k.w.id(), Definition: hide(d), Everyone: everyone, Trial: connectors.Untried}
	c.Name = cmp.Or(c.Name, fmt.Sprintf("tools-%d", c.ID))
	k.w.extras.plugs = append(k.w.extras.plugs, c)
	k.w.mu.Unlock()
	k.w.changed()
	return c.ID, k.Try(c.ID)
}

func (k rack) Update(id int64, d connectors.Definition) error {
	if err := k.edit(id, func(c *connectors.Connector) { c.Definition = hide(d) }); err != nil {
		return err
	}
	return k.Try(id)
}

func (k rack) Delete(id int64) error {
	k.w.mu.Lock()
	k.w.extras.plugs = slices.DeleteFunc(k.w.extras.plugs, func(c connectors.Connector) bool { return c.ID == id })
	k.w.mu.Unlock()
	k.w.changed()
	return nil
}

// Try 过一会儿就有结果。地址或命令里带 bad 的连不上。
func (k rack) Try(id int64) error {
	k.w.after(50, func() {
		k.edit(id, func(c *connectors.Connector) {
			for at, odd := range k.w.extras.sockets { // 试的是同一个，连上了大家都连上
				if at[0] == id && (odd == connectors.Lost || odd == connectors.Partly) {
					delete(k.w.extras.sockets, at)
				}
			}
			c.Tried = k.w.now()
			if strings.Contains(c.URL+c.Command, "bad") {
				c.Trial, c.Why, c.Detail = connectors.Broken, "没连上", "dial tcp: connection refused"
				return
			}
			c.Trial, c.Why, c.Detail = connectors.Works, "", ""
			if len(c.Tools) == 0 {
				c.Tools = []connectors.Tool{{Name: "search", Detail: "Search", ReadOnly: true, Tier: connectors.ToolDirect}, {Name: "write", Detail: "Write", Tier: connectors.ToolAsk}}
			}
		})
	})
	return k.edit(id, func(c *connectors.Connector) { c.Trial = connectors.Trying })
}

func (k rack) SetTool(id int64, tool string, tier connectors.Tier) error {
	return k.edit(id, func(c *connectors.Connector) {
		c.Tools = slices.Clone(c.Tools)
		for i := range c.Tools {
			if c.Tools[i].Name == tool {
				c.Tools[i].Tier, c.Tools[i].Aside = tier, false
			}
		}
	})
}

func (k rack) SetTools(id int64, reads bool, tier connectors.Tier) (err error) {
	missing := k.edit(id, func(c *connectors.Connector) {
		c.Tools = slices.Clone(c.Tools)
		var on, aside []*connectors.Tool
		for i := range c.Tools {
			switch t := &c.Tools[i]; {
			case t.Alone || t.ReadOnly != reads:
			case t.Tier != connectors.ToolOff:
				on = append(on, t)
			case t.Aside:
				aside = append(aside, t)
			}
		}
		if len(on) == 0 && tier != connectors.ToolOff {
			if on = aside; len(on) == 0 || tier == connectors.ToolDirect {
				err = errors.New("这一组都关着，先改成先问我")
				return
			}
		}
		for _, t := range on {
			t.Tier, t.Aside = tier, tier == connectors.ToolOff
		}
	})
	return cmp.Or(missing, err)
}

func (k rack) SetForEveryone(id int64, on bool) error {
	return k.edit(id, func(c *connectors.Connector) { c.Everyone = on })
}

func (k rack) SetForWhale(id, whale int64, on bool) error {
	at := [2]int64{id, whale}
	k.w.after(50, func() {
		k.w.mu.Lock()
		delete(k.w.extras.sockets, at)
		k.w.mu.Unlock()
		k.w.changed()
	})
	k.w.mu.Lock()
	k.w.extras.switched[at], k.w.extras.sockets[at] = on, connectors.Waiting
	if slices.ContainsFunc(k.w.extras.plugs, func(c connectors.Connector) bool { return c.ID == id && c.Everyone == on }) {
		delete(k.w.extras.switched, at)
	}
	k.w.mu.Unlock()
	k.w.changed()
	return nil
}

func (k rack) Follow(id, whale int64) error {
	k.w.mu.Lock()
	delete(k.w.extras.switched, [2]int64{id, whale})
	k.w.mu.Unlock()
	k.w.changed()
	return nil
}

func (k rack) OfWhale(whale int64) []connectors.Use {
	all := k.Connectors()
	k.w.mu.Lock()
	defer k.w.mu.Unlock()
	out := make([]connectors.Use, len(all))
	for i, c := range all {
		u := connectors.Use{Connector: c.ID, Whale: whale, State: connectors.Ready}
		var allowed []string
		for _, t := range c.Tools {
			if t.Tier != connectors.ToolOff {
				allowed = append(allowed, t.Name)
			}
		}
		at := [2]int64{c.ID, whale}
		on, own := k.w.extras.switched[at]
		u.Own = own
		switch odd, ok := k.w.extras.sockets[at]; {
		case c.Off, own && !on, !own && !c.Everyone:
			u.State = connectors.Off
		case c.Trial != connectors.Works:
			u.State, u.Why, u.Detail = connectors.Held, c.Why, c.Detail
		case len(allowed) == 0:
			u.State = connectors.Empty
		case ok && odd == connectors.Partly:
			u.State, u.Tools, u.Missing = odd, allowed[1:], allowed[:1]
		case ok && odd == connectors.Lost:
			u.State, u.Missing = odd, allowed
		case ok:
			u.State = odd
		default:
			u.Tools = allowed
		}
		out[i] = u
	}
	return out
}

func (k rack) Browser(whale int64) connectors.Browser {
	b := connectors.Browser{State: connectors.Off, OwnProfile: true, StaysSigned: true}
	for _, c := range k.Connectors() {
		if !c.Browser {
			continue
		}
		b.Trying, b.Why, b.NoChrome = c.Trial == connectors.Trying, c.Why, c.Why == noChrome
		for _, t := range c.Tools {
			switch {
			case t.Tier == connectors.ToolOff:
				b.Blocked = append(b.Blocked, t.Name)
			case t.Tier == connectors.ToolDirect && !t.ReadOnly:
				b.Unasked = append(b.Unasked, t.Name)
			}
		}
		for _, u := range k.OfWhale(whale) {
			if u.Connector == c.ID {
				b.State, b.On = u.State, u.State != connectors.Off
			}
		}
	}
	return b
}

func (k rack) OldLogins() bool {
	k.w.mu.Lock()
	defer k.w.mu.Unlock()
	return k.w.extras.oldLogins
}

func (k rack) TrashOldLogins() error { k.w.LeaveLogins(false); return nil }

// LeaveLogins 是还有没有以前每头鲸鱼各登各的那几份登录。
func (w *World) LeaveLogins(there bool) {
	w.mu.Lock()
	w.extras.oldLogins = there
	w.mu.Unlock()
	w.changed()
}

func (k rack) SetBrowser(on bool) error {
	for _, c := range k.Connectors() {
		if c.Browser {
			return k.edit(c.ID, func(c *connectors.Connector) { c.Off = !on })
		}
	}
	if !on {
		return nil
	}
	k.w.mu.Lock() // 头一次打开才有它
	k.w.extras.plugs = append(k.w.extras.plugs, browserPlug())
	k.w.mu.Unlock()
	if err := k.SetForEveryone(browserID, true); err != nil {
		return err
	}
	return k.Try(browserID)
}

const noChrome = "这台电脑没装 Google Chrome 或 Microsoft Edge"

// LoseChrome 演示没装 Google Chrome。
func (w *World) LoseChrome() {
	k := rack{w}
	for _, c := range k.Connectors() {
		if c.Browser {
			k.edit(c.ID, func(c *connectors.Connector) { c.Trial, c.Why = connectors.Broken, noChrome })
		}
	}
}

// 操作电脑。

type control struct{ w *World }

func (c control) Computer() computer.Use {
	c.w.mu.Lock()
	defer c.w.mu.Unlock()
	u := c.w.extras.control
	u.Except, u.Only, u.Apps, u.Supported, u.Needs = slices.Clone(u.Except), slices.Clone(u.Only), slices.Clone(u.Apps), !c.w.extras.prefs.old, "14"
	return u
}

func (c control) Watch(fn func()) func() { return c.w.watch(fn) }
func (c control) Look(fn func()) func()  { return c.w.watch(fn) }

func (c control) edit(fn func(u *computer.Use)) {
	c.w.mu.Lock()
	fn(&c.w.extras.control)
	c.w.mu.Unlock()
	c.w.changed()
}

// settle 改一下，过一会儿才生效，和真的一样。
func (c control) settle(fn func(u *computer.Use)) error {
	c.edit(func(u *computer.Use) { fn(u); u.Pending = true })
	c.w.after(50, func() { c.edit(func(u *computer.Use) { u.Pending = false }) })
	return nil
}

func (c control) Set(on bool) error { return c.settle(func(u *computer.Use) { u.On = on }) }

func (c control) SetEveryone(everyone bool) error {
	return c.settle(func(u *computer.Use) { u.Everyone = everyone })
}

func (c control) LetWhale(whale int64, may bool) error {
	return c.settle(func(u *computer.Use) {
		apart, is := &u.Except, !may
		if !u.Everyone {
			apart, is = &u.Only, may
		}
		*apart = slices.DeleteFunc(slices.Clone(*apart), func(id int64) bool { return id == whale })
		if is {
			*apart = append(*apart, whale)
		}
	})
}

// Allow 假装你在系统设置里点完了。
func (c control) Allow(p computer.Permission, _ string) error {
	c.w.after(50, func() {
		c.edit(func(u *computer.Use) {
			if p == computer.Screen {
				u.Screen = computer.All
			} else {
				u.Control = computer.All
			}
		})
	})
	return nil
}

func (c control) TakeBack(app int64) error {
	c.edit(func(u *computer.Use) {
		u.Apps = slices.DeleteFunc(slices.Clone(u.Apps), func(a computer.App) bool { return a.ID == app })
	})
	return nil
}

// Operate 摆好操作电脑的样子，给要看某一种状态的地方用。
func (w *World) Operate(fn func(u *computer.Use)) { control{w}.edit(fn) }

type screen struct{ w *World }

func (s screen) At() computer.At {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	return s.w.extras.at
}

func (s screen) Picture(int64) (image.Image, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	return s.w.extras.seen, nil
}

func (s screen) Watch(fn func()) func() { return s.w.watch(fn) }

// Hands 演示一头鲸鱼在用电脑，零值是用完了。seen 是它看到的画面，没有就是 nil。
func (w *World) Hands(at computer.At, seen image.Image) {
	w.mu.Lock()
	w.extras.at, w.extras.seen = at, seen
	w.mu.Unlock()
	w.changed()
}

// 日历和提醒事项。

type diaries struct{ w *World }

func (d diaries) Watch(fn func()) func() { return d.w.watch(fn) }
func (d diaries) Look(fn func()) func()  { return d.w.watch(fn) }

func (d diaries) Diary(k connectors.Diary) connectors.DiaryUse {
	d.w.mu.Lock()
	defer d.w.mu.Unlock()
	u := d.w.extras.diaries[k]
	u.Supported, u.Needs = !d.w.extras.prefs.old, "14"
	if i := slices.IndexFunc(d.w.extras.plugs, func(c connectors.Connector) bool { return c.Diary == k }); i >= 0 {
		u.Connector, u.On = d.w.extras.plugs[i].ID, !d.w.extras.plugs[i].Off
	}
	return u
}

func (d diaries) edit(k connectors.Diary, fn func(u *connectors.DiaryUse)) {
	d.w.mu.Lock()
	u := d.w.extras.diaries[k]
	fn(&u)
	d.w.extras.diaries[k] = u
	d.w.mu.Unlock()
	d.w.changed()
}

func (d diaries) Set(k connectors.Diary, on bool) error {
	r := rack{d.w}
	id := d.Diary(k).Connector
	if id == 0 {
		if !on {
			return nil
		}
		c := diaryPlug(k)
		c.Tried, id = d.w.now(), c.ID
		d.w.mu.Lock() // 头一次打开才有它
		d.w.extras.plugs = append(d.w.extras.plugs, c)
		d.w.mu.Unlock()
	}
	if err := r.edit(id, func(c *connectors.Connector) { c.Off = !on }); err != nil || !on {
		return err
	}
	return d.Ask(k)
}

// Ask 假装系统问了你，你过一会儿点了允许。答过的不再问。
func (d diaries) Ask(k connectors.Diary) error {
	if d.Diary(k).Leave != connectors.LeaveUnasked {
		return nil
	}
	d.edit(k, func(u *connectors.DiaryUse) { u.Asking = true })
	d.w.after(50, func() {
		d.edit(k, func(u *connectors.DiaryUse) { u.Asking, u.Leave = false, connectors.LeaveAll })
	})
	return nil
}

// Diary 摆好日历或提醒事项的样子，给要看某一种状态的地方用。
func (w *World) Diary(k connectors.Diary, fn func(u *connectors.DiaryUse)) { diaries{w}.edit(k, fn) }

// diaryPlug 是打开以后的那个连接器，工具和真的一样。
func diaryPlug(k connectors.Diary) connectors.Connector {
	c := connectors.Connector{ID: 1110, Diary: k, Trial: connectors.Works, Everyone: true, Definition: connectors.Definition{Name: "mac-" + string(k), Title: k.Title()}}
	reads, changes := []string{"list_calendars", "list_events", "read_event"}, []string{"create_event", "update_event", "delete_event"}
	if k == connectors.Reminders {
		c.ID++
		reads, changes = []string{"list_reminder_lists", "list_reminders", "read_reminder"}, []string{"create_reminder", "update_reminder", "complete_reminder", "delete_reminder"}
	}
	for _, name := range reads {
		c.Tools = append(c.Tools, tool(name, "", true, connectors.ToolDirect))
	}
	for _, name := range changes {
		c.Tools = append(c.Tools, tool(name, "", false, connectors.ToolAsk))
	}
	return c
}

func tool(name, detail string, reads bool, tier connectors.Tier) connectors.Tool {
	return connectors.Tool{Name: name, Detail: detail, ReadOnly: reads, Tier: tier}
}

// alone 是只能单独打开的一个，一开始关着。
func alone(name, detail string) connectors.Tool {
	return connectors.Tool{Name: name, Detail: detail, Tier: connectors.ToolOff, Alone: true}
}

const browserID = 1101

// browserPlug 是自带的浏览器，还没试过。
func browserPlug() connectors.Connector {
	return connectors.Connector{ID: browserID, Browser: true, Trial: connectors.Untried,
		Definition: connectors.Definition{Name: "browser", Title: "浏览器", Transport: connectors.Program, Command: "browser"},
		Tools: []connectors.Tool{tool("browser_navigate", "Navigate to a URL", false, connectors.ToolAsk), tool("browser_click", "Perform click on a web page", false, connectors.ToolAsk), tool("browser_type", "Type text into editable element", false, connectors.ToolAsk), tool("browser_fill_form", "Fill multiple form fields", false, connectors.ToolAsk), tool("browser_press_key", "Press a key on the keyboard", false, connectors.ToolAsk), tool("browser_tabs", "List, create, close, or select a browser tab", false, connectors.ToolAsk), tool("browser_snapshot", "Capture accessibility snapshot of the current page", true, connectors.ToolDirect),
			alone("browser_evaluate", "Evaluate JavaScript expression on page or element"), alone("browser_file_upload", "Upload one or multiple files")}}
}

// seedExtras 把每种状态都摆一个：在用、在等、没拿到，连得上、正在试、连不上、掉了线。
func (w *World) seedExtras(ago func(time.Duration) time.Time) {
	day := 24 * time.Hour
	add := func(id int64, everyone bool, at time.Duration, t skills.Text, whales ...int64) *skill {
		k := skill{Skill: skills.Skill{ID: id, Everyone: everyone}, switched: map[int64]bool{}, state: map[int64]skills.Use{}}
		k.fill(t, ago(at))
		for _, id := range whales {
			k.switched[id] = true
		}
		w.extras.skills = append(w.extras.skills, k)
		return &w.extras.skills[len(w.extras.skills)-1]
	}
	add(1001, true, 9*day, skills.Text{Name: "weekly-report", Title: "周报", When: "写周报或者汇总一周进展时用",
		Body: "1. 先列三件最要紧的事，每件一句话。\n2. 数字都从待办清单里来，不估。\n3. 全文不超过一屏。", Files: []skills.File{{Path: "模板.md", Content: []byte("# 本周\n\n## 做完的\n\n## 卡住的\n")}}}).
		From = skills.Place{Whale: Main, From: w.talks[Main][0].ID, To: w.talks[Main][0].ID}
	release := add(1002, false, 2*day, skills.Text{Name: "release-check", Title: "发布前检查", When: "准备发新版本之前用",
		Body: "1. 跑一遍 `make check`。\n2. 发布说明里的每个数字都对着测试报告核一次。\n3. 列出会丢数据的修复，放在最前面。"}, Main, Release, Builds)
	release.state[Builds] = skills.Use{State: skills.Failed, Why: "没装上", Detail: "文件写好了，DeepSeek Harness 没有把它列出来"}
	bills := add(1003, false, 5*time.Hour, skills.Text{Name: "bill-check", Title: "对账", When: "核对账单和流水时用", Body: "1. 按日期排好两边。\n2. 金额对不上的逐笔列出来，不自己猜原因。"}, Accounts)
	bills.state[Accounts] = skills.Use{State: skills.Waiting}
	bills.From = skills.Place{Whale: Accounts, From: w.talks[Accounts][0].ID, To: w.talks[Accounts][0].ID}
	w.extras.foreign = map[int64][]string{Tokyo: {"old-notes"}}
	for _, k := range []skills.Installed{
		{Name: "meeting-notes", When: "把录音稿或速记整理成会议纪要时用", Changed: ago(6 * day),
			Body:  "先跑 `scripts/clean.py`，去掉语气词和重复的话，再照下面的顺序写。\n\n## 写什么\n\n1. 定下来的事，每件一行，写清谁做、哪天前。\n2. 还没定的，写清卡在哪。\n3. 有人反对的，记下理由。\n\n## 注意\n\n- 人名照原稿，不猜。\n- 数字对着录音再核一遍。\n\n格式见 `模板.md`。\n",
			Files: []skills.Carried{{Path: "scripts/clean.py", Size: 2130, Script: true}, {Path: "模板.md", Size: 412}}},
		{Name: "pdf-forms", When: "填 PDF 表单、合并或者拆开 PDF 时用", Changed: ago(20 * day),
			Body: "1. 先用 `scripts/fields.py` 列出表单里有哪几格。\n2. 一格一格填，拿不准的留空，最后一起问。\n3. 填完转成图看一眼，字有没有出框。\n",
			Files: []skills.Carried{{Path: "LICENSE.txt", Size: 1460}, {Path: "reference/fields.md", Size: 5210}, {Path: "reference/merge.md", Size: 3308}, {Path: "scripts/check.py", Size: 1822, Script: true}, {Path: "scripts/fields.py", Size: 2944, Script: true},
				{Path: "scripts/fill.py", Size: 6120, Script: true}, {Path: "scripts/merge.py", Size: 1511, Script: true}, {Path: "scripts/split.py", Size: 1208, Script: true}, {Path: "scripts/to_image.sh", Size: 377, Script: true}}},
		{Name: "review-writing", When: "逐句挑一篇稿子的毛病", ByName: true, Left: []string{"examples"}, Changed: ago(40 * day), Body: "一段一段看，只说问题，不替作者改。\n"},
		{Name: "chart-kit", When: "画折线图、柱状图时用", Changed: ago(3 * day), Body: "先问清横轴是什么。\n", Why: "没装上", Detail: "文件写好了，DeepSeek Harness 没有把它列出来", Fixable: true, Missed: []int64{Builds}},
		{Name: "old-slides", Changed: ago(200 * day), Body: "做幻灯片。\n", Why: "SKILL.md 开头那几行写得不对，鲸鱼用不了", Detail: "SKILL.md does not begin with a head between two lines of ---"},
	} {
		w.Install(k)
	}
	w.extras.drafts = []skills.Draft{
		{ID: 1051, Whale: Release, Hint: "写公告的办法", Phase: skills.Writing, At: ago(time.Minute), Edited: ago(time.Minute)},
		{ID: 1052, Whale: Practice, Hint: "怎么归类错句", Phase: skills.Unformed, Why: "它没写出来", At: ago(3 * day), Edited: ago(3 * day)},
	}

	used := browserPlug()
	used.Everyone, used.Trial, used.Tried = true, connectors.Works, ago(day)
	w.extras.plugs = []connectors.Connector{
		used,
		{ID: 1102, Everyone: true, Trial: connectors.Works, Tried: ago(2 * day),
			Definition: connectors.Definition{Name: "issues", Title: "待办清单", Transport: connectors.Web, URL: "https://issues.example.com/mcp", Values: []connectors.Value{{Name: "Authorization", Secret: true}}},
			Tools:      []connectors.Tool{tool("list_issues", "List issues in a project", true, connectors.ToolDirect), tool("create_issue", "Create an issue", false, connectors.ToolAsk), tool("delete_issue", "Delete an issue for good", false, connectors.ToolOff)}},
		{ID: 1103, Trial: connectors.Broken, Why: "密钥不对，或者过期了", Detail: "calling \"initialize\": Unauthorized", Tried: ago(time.Hour),
			Definition: connectors.Definition{Name: "ledger", Title: "账本", Transport: connectors.Web, URL: "https://ledger.example.com/mcp", Values: []connectors.Value{{Name: "Authorization", Secret: true}}}},
		{ID: 1104, Trial: connectors.Trying,
			Definition: connectors.Definition{Name: "notes", Title: "笔记", Transport: connectors.Program, Command: "npx", Args: []string{"-y", "notes-mcp", "--dir", "~/文稿/笔记"}}},
	}
	w.extras.switched = map[[2]int64]bool{{1103, Accounts}: true, {1104, Main}: true, {1102, Newborn}: false}
	w.seedPrefs(ago)
	w.extras.sockets = map[[2]int64]connectors.State{{1102, Release}: connectors.Lost, {1102, Builds}: connectors.Partly, {1102, Practice}: connectors.Waiting}
}

// Offer 演示鲸鱼要用日历这类东西，开关却关着：对话里一张带你去的卡片。
func (w *World) Offer(whale int64, which string) {
	w.mu.Lock()
	e := w.add(whale, chat.Entry{Kind: chat.Notice, Notice: chat.NoticeInfo, Connect: which, Text: which})
	w.mu.Unlock()
	w.emit(whale, chat.Event{What: chat.Added, Entry: e})
	w.changed()
}
