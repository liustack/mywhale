package engine

import (
	"context"

	"github.com/liustack/mywhale/whale"
)

// MaxNameWidth is how wide the name of a whale may be, in columns, see
// NameWidth. The name of a whale is the codename of its goal.
const MaxNameWidth = whale.MaxNameWidth

// NameWidth is how many columns a name takes: a Chinese, Japanese or Korean
// character two, any other one.
func NameWidth(name string) int { return whale.NameWidth(name) }

// MaxDoneWhen is the most characters of what shows a goal is done.
const MaxDoneWhen = whale.MaxDoneWhen

// settleFirstWhale makes the main whale, with its goal in the words of the
// application, when there is no whale at all.
func (e *Engine) settleFirstWhale(ctx context.Context) error {
	if e.cfg.FirstWhale == "" {
		return nil
	}
	all, err := e.whales.Whales(ctx, true)
	if err != nil || len(all) > 0 {
		return err
	}
	_, err = e.whales.CreateWhale(ctx, NewWhale{Name: e.cfg.FirstWhale, Duty: e.cfg.FirstGoal, DutyOfApp: true})
	return err
}
