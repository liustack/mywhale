package live

import (
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

// 把支线改过的文件放回原样。

// unkept 是没留下原件、没放回去的几种原因。系统不让动的那种还带着系统的原话，在 leftWhy 里。
var unkept = map[engine.WhyLeft]func() string{
	engine.LeftOtherDisk: locales.PutBackWhyOtherDisk, engine.LeftTooMuch: locales.PutBackWhyTooMuch, engine.LeftNoRoom: locales.PutBackWhyNoRoom,
	engine.LeftUnread: locales.PutBackWhyUnread, engine.LeftInCloud: locales.PutBackWhyCloud,
	engine.LeftSince: locales.PutBackWhySince, engine.LeftTaken: locales.PutBackWhyTaken,
}

func leftWhy(why engine.WhyLeft, detail string) string {
	switch why {
	case "":
		return ""
	case engine.LeftFailed:
		return locales.PutBackWhyFailed(detail)
	}
	return say(unkept, why, locales.PutBackWhyUnknown)
}

func round(r engine.KeptRound) tasks.Round {
	out := tasks.Round{Number: r.Number, Files: r.Files, Back: r.Back, Bytes: r.Bytes, Ended: r.Ended, Open: r.Open, Expired: r.Expired,
		Unkept: leftWhy(r.Why, ""), Commits: r.Commits}
	if !r.Ended.IsZero() {
		out.Until = r.Ended.Add(engine.OriginalsFor)
	}
	return out
}

func (b board) PutBackPlan(id int64, round int) (out []tasks.Change, err error) {
	err = b.l.using(func() error {
		all, err := b.l.eng.PutBackPlan(b.l.ctx, id, round)
		for _, c := range all {
			out = append(out, tasks.Change{Path: c.Path, Kind: tasks.ChangeKind(c.Kind), Folder: c.Folder, Files: c.Files, Since: c.Since, Unkept: leftWhy(c.Why, "")})
		}
		return err
	})
	return out, err
}

func (b board) PutBack(id int64, round int, paths, over []string) (tasks.PutBackDone, error) {
	return b.trade(id, func() (engine.PutBackDone, error) { return b.l.eng.PutBack(b.l.ctx, id, round, paths, over) })
}

func (b board) UndoPutBack(id int64, round int) (tasks.PutBackDone, error) {
	return b.trade(id, func() (engine.PutBackDone, error) { return b.l.eng.UndoPutBack(b.l.ctx, id, round) })
}

func (b board) trade(id int64, do func() (engine.PutBackDone, error)) (out tasks.PutBackDone, err error) {
	free, err := b.l.work.begin()
	if err != nil {
		return out, err
	}
	defer free()
	defer b.l.now(dirt{tasks: map[int64]bool{id: true}})
	done, err := do()
	out.Files = done.Files
	for _, l := range done.Left {
		out.Left = append(out.Left, tasks.Left{Path: l.Path, Why: leftWhy(l.Why, l.Detail)})
	}
	return out, plain(err)
}
