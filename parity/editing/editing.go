// Package editing holds what a text box does with keys and the mouse against
// what the system's own does: the same steps are taken in a text view of
// AppKit's (editing/main.swift) and in mygo's text area, and after each the
// text and its selection are written down. Nothing shows on screen.
package editing

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Case is a text and what is done to it, a step a line:
//
//	caret 5            puts the caret before the sixth character
//	select 2 5
//	double 3 left      double clicks the left half of the fourth character; or right
//	triple 3 left
//	shift 7            clicks before the eighth character with Shift down
//	drag 2 9           presses before the third character, moves, lets go
//	dragwords 2 9 left the same from a double click, to a half of a character
//	key alt+right      a key, with ctrl, alt, shift, cmd
//	type abc           a character at a time, as from the keyboard
//	commit 发布        composed with an input method, then taken
//	paste XY, cut
//	wait 1200          milliseconds
//	undo, redo
type Case struct {
	ID    string   `json:"id"`
	What  string   `json:"what"`
	Text  string   `json:"text"`
	Steps []string `json:"steps"`
}

// Row is a case and how the two went: the text after each step, "|" where
// the caret is and "[…]" around a selection.
type Row struct {
	Case
	System, Ours []string
}

// Differs returns the steps after which the two are not the same.
func (r Row) Differs() (at []int) {
	for i := range r.System {
		if r.System[i] != r.Ours[i] {
			at = append(at, i)
		}
	}
	return at
}

// Run takes the steps of every case on both sides. ref is the built
// main.swift.
func Run(ref string) ([]Row, error) {
	cases := All()
	in, err := json.Marshal(cases)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(ref)
	cmd.Stdin, cmd.Stderr = strings.NewReader(string(in)), os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("the system's text view: %w", err)
	}
	var system map[string][]string
	if err := json.Unmarshal(out, &system); err != nil {
		return nil, err
	}
	var rows []Row
	for _, c := range cases {
		own, err := ours(c)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.ID, err)
		}
		if len(system[c.ID]) != len(c.Steps) {
			return nil, fmt.Errorf("%s: the system's text view took %d of %d steps", c.ID, len(system[c.ID]), len(c.Steps))
		}
		rows = append(rows, Row{Case: c, System: system[c.ID], Ours: own})
	}
	return rows, nil
}

// ours takes the steps of c in mygo's text area.
func ours(c Case) ([]string, error) {
	text := ui.NewSignal(c.Text)
	var area *ui.TextAreaElement
	t := ui.NewTester(func() {
		area = ui.TextArea(text).Lines(1, 20)
		area.Style(s.Width(600), s.FontSize(13))
	}, 640, 400)
	defer t.Close()
	put := func(a, b int) {
		area.SetTextSelection(a, b)
		t.Frame()
	}
	area.Focus()
	t.Frame()
	// place is where a press lands on character i, in its left or right half.
	place := func(i int, half string) ui.Point {
		put(i, i)
		a, _ := t.TextCaret()
		put(i+1, i+1)
		b, _ := t.TextCaret()
		w := b.X - a.X
		if b.Y != a.Y || w <= 0 {
			w = 4
		}
		x := a.X + w*0.25
		if half == "right" {
			x = a.X + w*0.75
		}
		return ui.Point{X: x, Y: a.Y + a.H/2}
	}
	edge := func(i int) ui.Point {
		put(i, i)
		a, _ := t.TextCaret()
		return ui.Point{X: a.X + 0.5, Y: a.Y + a.H/2}
	}
	var out []string
	for _, step := range c.Steps {
		w := strings.SplitN(step, " ", 2)
		rest := ""
		if len(w) > 1 {
			rest = w[1]
		}
		args := strings.Fields(rest)
		num := func(i int) int {
			n, err := strconv.Atoi(args[i])
			if err != nil {
				panic(err)
			}
			return n
		}
		switch w[0] {
		case "caret":
			put(num(0), num(0))
		case "select":
			put(num(0), num(1))
		case "double":
			t.ClickCount(place(num(0), args[1]), 2)
		case "triple":
			t.ClickCount(place(num(0), args[1]), 3)
		case "shift":
			a, b := area.TextSelection()
			p := edge(num(0))
			put(a, b)
			t.HoldModifiers(ui.Shift)
			t.ClickAt(p)
			t.HoldModifiers(0)
		case "drag", "dragwords":
			a, b := edge(num(0)), edge(num(1))
			n := 1
			if w[0] == "dragwords" {
				a, n = place(num(0), "left"), 2
			}
			if len(args) > 2 {
				b = place(num(1), args[2])
			}
			put(0, 0)
			t.PressButton(a, 0, n)
			t.MoveTo(b)
			t.ReleaseButton(b, 0)
		case "key":
			mods, key, err := chord(rest)
			if err != nil {
				return nil, err
			}
			t.Key(mods, key)
		case "type":
			for _, r := range rest {
				t.Type(string(r))
			}
		case "commit":
			t.Compose("pin", 3)
			t.Type(rest)
		case "paste":
			t.SetClipboard(rest)
			t.Command("paste")
		case "cut":
			t.Command("cut")
		case "wait":
			t.Advance(time.Duration(num(0)) * time.Millisecond)
		case "undo":
			t.Command("undo")
		case "redo":
			t.Command("redo")
		default:
			return nil, fmt.Errorf("no step %q", step)
		}
		from, to := area.TextSelection()
		out = append(out, show([]rune(text.Peek()), from, to))
	}
	return out, nil
}

func show(text []rune, from, to int) string {
	if from > to {
		from, to = to, from
	}
	from, to = min(from, len(text)), min(to, len(text))
	if from == to {
		return string(text[:from]) + "|" + string(text[from:])
	}
	return string(text[:from]) + "[" + string(text[from:to]) + "]" + string(text[to:])
}

var keys = map[string]ui.Key{
	"left": ui.KeyLeft, "right": ui.KeyRight, "up": ui.KeyUp, "down": ui.KeyDown,
	"backspace": ui.KeyBackspace, "delete": ui.KeyDelete, "enter": ui.KeyEnter,
	"home": ui.KeyHome, "end": ui.KeyEnd,
}

func chord(name string) (ui.Modifiers, ui.Key, error) {
	parts := strings.Split(name, "+")
	var mods ui.Modifiers
	for _, p := range parts[:len(parts)-1] {
		switch p {
		case "ctrl":
			mods |= ui.Ctrl
		case "alt":
			mods |= ui.Alt
		case "shift":
			mods |= ui.Shift
		case "cmd":
			mods |= ui.Super
		default:
			return 0, 0, fmt.Errorf("no modifier %q", p)
		}
	}
	last := parts[len(parts)-1]
	if k, ok := keys[last]; ok {
		return mods, k, nil
	}
	if len(last) == 1 && last[0] >= 'a' && last[0] <= 'z' {
		return mods, ui.KeyA + ui.Key(last[0]-'a'), nil
	}
	return 0, 0, fmt.Errorf("no key %q", last)
}
