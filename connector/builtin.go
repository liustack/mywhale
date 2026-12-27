package connector

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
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

// NoChrome is the Problem of the browser on a computer without Google Chrome.
const NoChrome = "Google Chrome is not installed"

// hasChrome looks for the program: the server lists its tools all the same
// without it, and fails with the first page.
func (s *Store) hasChrome() error {
	_, err := os.Stat(s.cfg.Chrome)
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New(NoChrome)
	}
	return err
}

// browser lets a whale use a browser of its own: the Chrome on this computer,
// in a window the user sees, with a profile kept between uses. The user signs
// in there once. It is not the user's own profile, so a whale does not act with
// every login the user has.
func browser() New {
	return New{
		Definition: Definition{
			Name: "browser", Title: "Browser", Transport: Stdio, Command: "npx",
			// One version, tried with dsh, so that a new release does not
			// change what whales can do.
			Args: []string{"-y", "@playwright/mcp@0.0.88", "--browser=chrome", "--user-data-dir=" + Dir + "/profile", "--output-dir=" + Dir + "/files"},
		},
		Blocked: []string{
			"browser_run_code_unsafe", // any code, outside the sandbox of dsh
			"browser_evaluate",        // any code in a page the user is signed in to
			"browser_file_upload",     // files of the user leave the computer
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
