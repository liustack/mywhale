package live

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/models"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/avatar"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/whale"
)

type pod struct{ l *Live }

func (p pod) Whales() []whales.Whale {
	p.l.mu.Lock()
	defer p.l.mu.Unlock()
	return slices.Clone(p.l.pod)
}

func (p pod) Watch(fn func()) (stop func()) { return p.l.podW.watch(fn) }

// readPod 重读鲸鱼列表。
func (l *Live) readPod() error {
	all, err := l.eng.Whales(l.ctx, true)
	if err != nil {
		return reading(locales.ReadWhales, err)
	}
	names := make(map[int64]string, len(all))
	for _, w := range all {
		names[w.ID] = w.Name
	}
	at := screen{l}.At()
	out := make([]whales.Whale, 0, len(all))
	for _, w := range all {
		out = append(out, whales.Whale{
			ID: w.ID, Name: w.Name, Unnamed: !w.Primary && w.Duty == "" && !w.NameByUser && !w.DutyByUser, Look: whales.Look{Seed: w.Look.Seed, Sea: avatar.Sea(w.Look.Sea)}, Duty: w.Duty, Main: w.Primary, Pinned: w.Pinned,
			Kind: whales.Kind(w.DutyKind), DoneWhen: w.DoneWhen, Reached: w.ReachedAt,
			State: standing(w), PutOff: w.PutOff, Doing: doing(w.ID, w.Status, names), Wait: waiting(w.ID, w.Status.Wait, names), Door: door(w.Status.Door),
			Last: l.newest(w.LastText, w.Last), LastAt: w.LastAt, Unread: w.Unread, Waiting: w.Waiting,
			Archived: w.Hidden, Stopped: w.StoppedRoutines, Dir: w.Dir, Permission: permissions[w.Permission], Model: models.Choice{Model: w.Model.ID, Effort: w.Model.Effort},
		})
		out[len(out)-1].Hands = browsers{l}.Of(w.ID).Line()
		if at.Whale == w.ID {
			out[len(out)-1].Hands = at.Line()
		}
	}
	// 主鲸鱼总在最上面，归档了的在最后，其余照引擎给的顺序，置顶的已经在前。
	slices.SortStableFunc(out, func(a, b whales.Whale) int { return -cmp.Compare(rank(a), rank(b)) })
	l.mu.Lock()
	l.all = all
	l.mu.Unlock()
	if swap(&l.mu, &l.pod, out) {
		l.podW.tell()
	}
	return nil
}

// standing 是一头鲸鱼在界面上的状态。它等的全是你推迟了的，这会儿就不是在等你，不亮橙的。
func standing(w engine.Whale) whales.State {
	if w.Status.State == engine.Waiting && w.Waiting == 0 && w.PutOff > 0 {
		return whales.Idle
	}
	return whales.State(w.Status.State)
}

// doing 是一头鲸鱼在一条对话里此刻在做什么。
func doing(whaleID int64, s engine.Status, names map[int64]string) string {
	if s.Stopping {
		return locales.TaskStopping()
	}
	if why := waiting(whaleID, s.Wait, names); why != "" {
		return why
	}
	return cmp.Or(retrying(s.Retry), deed(s.Doing), drafted(s.Drafting).Doing(), kit.List(s.Jobs...), s.Task)
}

// newest 是列表里最新的那一行。是谁说的话就用原话，不是的由这里写成句子。
func (l *Live) newest(said string, m *engine.Message) string {
	if m == nil {
		return bare(said)
	}
	return bare(l.lastLine(*m))
}

// door 说有结果等它自己接着做，还没开始，是在等什么。它在忙、在等你批准回答的，看状态就知道，不另说。
func door(d engine.Door) string {
	switch d {
	case engine.DoorTyping:
		return locales.WhaleDoorTyping()
	case engine.DoorSpoke:
		return locales.WhaleDoorSpoke()
	case engine.DoorHarness:
		return locales.WaitHarness()
	case engine.DoorUpdate:
		return locales.WaitReopen()
	case engine.DoorTidying:
		return locales.WaitCleanup()
	case engine.DoorDay:
		return locales.WhaleDoorDay()
	case engine.DoorTurns:
		return locales.WhaleDoorTurns(engine.MaxWakes)
	case engine.DoorStopped:
		return locales.WhaleDoorStopped()
	}
	return ""
}

// waiting 说你的话还没送到它那里，是在等什么。没在等就空着。
func waiting(whale int64, w engine.Wait, names map[int64]string) string {
	switch w.For {
	case engine.WaitOthers:
		var others []string
		for _, id := range w.Whales {
			if name := names[id]; id != whale && name != "" {
				others = append(others, name)
			}
		}
		if len(others) == 0 {
			return locales.WaitOwn()
		}
		return kit.Named(locales.WaitOthers, kit.List(others...))
	case engine.WaitJoining:
		return locales.OneThingWaitJoining()
	case engine.WaitDsh:
		return locales.WaitHarness()
	case engine.WaitTidying:
		return locales.WaitCleanup()
	case engine.WaitUpdate:
		return locales.WaitReopen()
	case engine.WaitFolder:
		return locales.WaitFolder()
	case engine.WaitComputer:
		switch holder := w.Whales[0]; {
		case holder != whale:
			return kit.Named(locales.WaitComputer, names[holder])
		case w.Task != 0:
			return locales.WaitComputerThread()
		}
		return locales.WaitComputerChat()
	}
	return ""
}

func rank(w whales.Whale) int {
	switch {
	case w.Main:
		return 1
	case w.Archived:
		return -1
	}
	return 0
}

func (p pod) update(id int64, u engine.WhaleUpdate) error {
	err := p.l.using(func() error { return p.l.eng.UpdateWhale(p.l.ctx, id, u) })
	p.l.now(dirt{pod: true})
	return err
}

func (p pod) Rename(id int64, name string) error {
	return p.update(id, engine.WhaleUpdate{Name: &name})
}

func (p pod) SetDuty(id int64, duty string) error {
	duty = strings.TrimSpace(duty)
	return p.update(id, engine.WhaleUpdate{Duty: &duty})
}

func (p pod) SetCounts(id int64, kind whales.Kind, doneWhen string) error {
	k, done := whale.DutyKind(kind), strings.TrimSpace(doneWhen)
	return p.update(id, engine.WhaleUpdate{DutyKind: &k, DoneWhen: &done})
}

func (p pod) SetPinned(id int64, on bool) error { return p.update(id, engine.WhaleUpdate{Pinned: &on}) }

// permissions 是引擎的三档在界面上叫什么。
var permissions = map[engine.Permission]whales.Permission{
	whale.PermissionReadOnly: whales.ReadOnly, whale.PermissionWorkspaceWrite: whales.OwnFolders, whale.PermissionFull: whales.Anywhere,
}

func (p pod) SetPermission(id int64, to whales.Permission) error {
	for level, name := range permissions {
		if name == to {
			return p.update(id, engine.WhaleUpdate{Permission: &level})
		}
	}
	return plain(whale.ErrBadPermission)
}

func (p pod) SetModel(id int64, c models.Choice) error {
	return p.update(id, engine.WhaleUpdate{Model: &engine.ModelChoice{ID: c.Model, Effort: c.Effort}})
}

// Reorder 照 ids 排。引擎要全部鲸鱼，界面没列出来的藏着的那些排在最后，次序不动。
func (p pod) Reorder(ids []int64) error {
	all, err := p.l.eng.Whales(p.l.ctx, true)
	if err != nil {
		return plain(err)
	}
	ids = slices.Clone(ids)
	for _, w := range all {
		if w.Hidden && !slices.Contains(ids, w.ID) {
			ids = append(ids, w.ID)
		}
	}
	err = p.l.using(func() error { return p.l.eng.ReorderWhales(p.l.ctx, ids) })
	p.l.now(dirt{pod: true})
	return err
}

// Facing 直接告诉引擎，它的事就不弹通知。
func (p pod) Facing(id int64) { p.l.eng.SetFocus(id) }

func (p pod) Seen(id int64, missed func(whales.Missed)) { p.seen(id, missed, false) }

// seen 记下看过了。窗口比引擎先起来，那时的先攒着，late 是起来以后补的那一次。
func (p pod) seen(id int64, missed func(whales.Missed), late bool) {
	l := p.l
	l.mu.Lock()
	if missed == nil { // 攒着的那次还没问到，这一次替它问
		missed = l.unseen[id]
	}
	delete(l.unseen, id)
	l.mu.Unlock()
	var a engine.Away
	err := l.using(func() (err error) { a, err = l.eng.Seen(l.ctx, id); return err })
	switch {
	case err == nil:
		l.now(dirt{pod: true})
		if missed != nil && !a.None() {
			missed(whales.Missed{After: a.After, Threads: whales.Came(a.Threads), Runs: whales.Came(a.Runs), Failed: whales.Came(a.Failed), Waiting: a.Waiting, Halted: a.Halted})
		}
	case errors.Is(err, engine.ErrClosed) && !late:
		l.mu.Lock()
		l.unseen[id] = missed
		l.mu.Unlock()
		if l.work.started() { // 就在这一会儿起来了
			l.seenEarly()
		}
	default:
		l.faults.tell(plain(err))
	}
}

func (p pod) Delete(id int64) error {
	done, err := p.l.work.begin()
	if err != nil {
		return err
	}
	defer done()
	err = p.l.stays(id, p.l.eng.DeleteWhale(p.l.ctx, id))
	p.l.now(dirt{pod: true, tray: true, folders: true})
	return plain(err)
}
