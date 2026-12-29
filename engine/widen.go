package engine

import (
	"context"
	"errors"
	"fmt"

	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/task"
)

// WidenToday raises the limit of the day to day, which has to be more than it
// is, and lets go on what that limit stopped: each long task it broke off goes
// on as ContinueTask has it, each routine it kept from running runs once to
// make up, as one that is turned on again does, and each whale it kept from
// going on by itself goes on. It gives how many went on. What
// stopped at a limit of its own stays as it is, to be raised on its own. The
// user raising the limit is what lets them go on: it is the one thing that
// stopped them. One that cannot go on stays where it was, and the first such
// error is given after the rest went on.
func (e *Engine) WidenToday(ctx context.Context, day int64) (int, error) {
	l, err := e.limits(ctx)
	if err != nil {
		return 0, err
	}
	if day <= l.Day {
		return 0, ErrLimits
	}
	// SetLimits lets the whales that were to go on by themselves go on.
	woken, err := e.store.heldByTheDay(ctx)
	if err != nil {
		return 0, err
	}
	l.Day = day
	if err := e.SetLimits(ctx, l); err != nil {
		return 0, err
	}
	tasks, missed, err := e.heldByTheDay(ctx)
	if err != nil {
		return 0, err
	}
	n, errs := woken, []error(nil)
	for _, k := range tasks {
		if err := e.ContinueTask(ctx, k.ID, 0); err != nil {
			errs = append(errs, fmt.Errorf("engine: task %d: %w", k.ID, err))
			continue
		}
		n++
	}
	for _, def := range missed {
		if err := e.makeUpRun(ctx, def); err != nil {
			errs = append(errs, fmt.Errorf("engine: routine %d: %w", def.ID, err))
			continue
		}
		n++
	}
	return n, errors.Join(errs...)
}

// HeldToday counts what the limit of the day holds up: what WidenToday would
// let go on.
func (e *Engine) HeldToday(ctx context.Context) (int, error) {
	tasks, missed, err := e.heldByTheDay(ctx)
	if err != nil {
		return 0, err
	}
	woken, err := e.store.heldByTheDay(ctx)
	return len(tasks) + len(missed) + woken, err
}

// heldByTheDay gives the long tasks the limit of the day broke off, and the
// routines it kept from running.
func (e *Engine) heldByTheDay(ctx context.Context) ([]task.Task, []routine.Routine, error) {
	halted, err := e.halted(ctx)
	if err != nil {
		return nil, nil, err
	}
	var tasks []task.Task
	for _, k := range halted {
		if k.Phase != task.Interrupted {
			continue
		}
		why, err := e.whyLeft(ctx, k)
		if err != nil {
			return nil, nil, err
		}
		if why != nil && why.Kind == NoticeOverLimit && why.Over != nil && why.Over.Limit == LimitDay {
			tasks = append(tasks, k)
		}
	}
	missed, err := e.keptByTheDay(ctx)
	return tasks, missed, err
}

// keptByTheDay gives the routines whose last run did not begin, as the limit of
// the day was used up.
func (e *Engine) keptByTheDay(ctx context.Context) ([]routine.Routine, error) {
	all, err := e.whales.Whales(ctx, true)
	if err != nil {
		return nil, err
	}
	var out []routine.Routine
	for _, w := range all {
		defs, err := e.routines.List(ctx, w.ID, e.now())
		if err != nil {
			return nil, err
		}
		for _, d := range defs {
			if d.Paused || d.Last == nil || d.Last.Status != routine.StatusOverCap || d.Last.TaskID != 0 {
				continue
			}
			out = append(out, d.Routine)
		}
	}
	return out, nil
}

// makeUpRun runs a routine once now, for the run the limit of the day kept it
// from.
func (e *Engine) makeUpRun(ctx context.Context, def routine.Routine) error {
	return e.schedule.call(ctx, func() error {
		r, err := e.routines.RunNow(e.ctx, def.ID)
		if err != nil {
			return err
		}
		e.schedule.begin(r, fmt.Sprintf("Your routine #%d did not run, as the limit of the day was used up, and the user has raised that limit. This one run makes up for it.", def.ID))
		return nil
	})
}
