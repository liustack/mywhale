package live

import (
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

// busyWith 说出引擎在等谁忙完什么。引擎只给是什么事、谁、哪一件，话在这里说。
func busyWith(all []engine.BusyReason) string {
	said := make([]string, 0, len(all))
	for _, r := range all {
		said = append(said, busy(r))
	}
	return kit.List(said...)
}

func busy(r engine.BusyReason) string {
	switch r.What {
	case engine.BusyTask:
		return kit.Named(func(who string) string { return locales.BusyTask(who, r.Title) }, r.Whale)
	case engine.BusyTrial:
		return kit.Named(func(who string) string { return locales.BusyTrial(who, r.Title) }, r.Whale)
	case engine.BusyRoutine:
		return locales.BusyRoutine(r.Title)
	case engine.BusyAsking:
		if r.TaskID != 0 {
			return kit.Named(func(who string) string { return locales.BusyTaskAsking(who, r.Title) }, r.Whale)
		}
		return kit.Named(locales.BusyAsking, r.Whale)
	case engine.BusyCommands:
		return kit.Named(locales.BusyCommands, r.Whale)
	case engine.BusyTidying:
		return kit.Named(locales.BusyCleanup, r.Whale)
	case engine.BusyAnswering:
		return kit.Named(locales.BusyAnswering, r.Whale)
	}
	return locales.BusyUnreadable()
}
