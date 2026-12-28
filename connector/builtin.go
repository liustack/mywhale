package connector

import (
	"context"
	"fmt"
	"slices"

	"github.com/liustack/mywhale/tools/toolname"
)

// Builtin is a connector the app knows how to set up.
type Builtin struct {
	Key string
	New New
}

const browserKey = "browser"

// The keys of what the application has the tools for itself. Whoever connected a
// calendar of their own is likely to have called it calendar.
const (
	Calendar  = "mac-calendar"
	Reminders = "mac-reminders"
)

// Builtins gives them all.
func Builtins() []Builtin {
	return []Builtin{{Key: browserKey, New: browser()}, {Key: Calendar, New: own(Calendar, "Calendar")}, {Key: Reminders, New: own(Reminders, "Reminders")}}
}

func own(key, title string) New {
	return New{Definition: Definition{Name: key, Title: title, Transport: Own}}
}

// alone says whether a tool of a builtin goes with no group.
func alone(key, tool string) bool {
	return slices.ContainsFunc(Builtins(), func(b Builtin) bool { return b.Key == key && slices.Contains(b.New.Blocked, tool) })
}

// Problems of the browser on a computer that lacks what it runs on.
const (
	NoChrome = "neither Google Chrome nor Microsoft Edge is installed"
	NoNode   = "there is no Node.js 20 or later"
)

// browser lets a whale use a browser: see Browser. What it runs on is known there,
// so the command only stands for it.
func browser() New {
	return New{
		Definition: Definition{Name: toolname.Browser, Title: "Browser", Transport: Stdio, Command: "browser"},
		Blocked: []string{
			"browser_run_code_unsafe", // any code, outside the sandbox of dsh
			"browser_evaluate",        // any code in a page the user is signed in to
			"browser_file_upload",     // files of the user leave the computer
			"browser_drop",            // so they do this way
		},
	}
}

// AddBuiltin creates the connector of a builtin. Like any other it needs a
// check before a whale gets it.
func (s *Store) AddBuiltin(ctx context.Context, key string, everyone bool) (Connector, error) {
	all := Builtins()
	i := slices.IndexFunc(all, func(b Builtin) bool { return b.Key == key })
	if i < 0 {
		return Connector{}, fmt.Errorf("%w: %s", ErrNotFound, key)
	}
	n := all[i].New
	n.Everyone = everyone
	return s.create(ctx, n, key)
}
