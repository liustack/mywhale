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
	switch aside := r.ThreadID != 0; r.What {
	case engine.BusyTask:
		return locales.BusyTask(r.Whale, r.Title)
	case engine.BusyRoutine:
		return locales.BusyRoutine(r.Title)
	case engine.BusyAsking:
		switch {
		case r.TaskID != 0:
			return locales.BusyTaskAsking(r.Whale, r.Title)
		case aside:
			return locales.BusyThreadAsking(r.Whale)
		}
		return locales.BusyAsking(r.Whale)
	case engine.BusyCommands:
		if aside {
			return locales.BusyThreadCommands(r.Whale)
		}
		return locales.BusyCommands(r.Whale)
	case engine.BusyTidying:
		if aside {
			return locales.BusyThreadCleanup(r.Whale)
		}
		return locales.BusyCleanup(r.Whale)
	case engine.BusyAnswering:
		if aside {
			return locales.BusyThreadAnswering(r.Whale)
		}
		return locales.BusyAnswering(r.Whale)
	}
	return locales.BusyUnreadable()
}
