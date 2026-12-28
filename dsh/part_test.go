package dsh_test

import (
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

type partAsked struct {
	Question string
	Detail   struct {
		Call, App, Bundle string
		Pointer           bool
	}
}

// part runs our own part of dsh without dsh. Each program is a list of steps, one
// with a selector opens the application of that name.
func part(t *testing.T, answers map[string]any, programs ...[]map[string]any) (asked []partAsked, went []string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node, which dsh runs on: ", err)
	}
	said, err := json.Marshal(answers)
	if err != nil {
		t.Fatal(err)
	}
	steps, err := json.Marshal(programs)
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), node, "testdata/part.mjs", "computer.mjs", string(said), string(steps)).Output()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var got struct {
		Asked []partAsked
		Went  []string
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return got.Asked, got.Went
}

const (
	mayBegin = "Control the computer?"
	mayNotes = "Operate Notes?"
	mayMouse = "Use the user's own mouse and keyboard?"
)

func step(method string, more ...any) map[string]any {
	s := map[string]any{"method": method, "appHandle": "Notes"}
	for i := 0; i < len(more); i += 2 {
		s[more[i].(string)] = more[i+1]
	}
	return s
}

var openNotes = []map[string]any{{"selector": "Notes"}}

// Our part lets nothing be done with the user's own mouse and keyboard unless there
// was a plain yes to just that. Everything else goes on as before.
func TestOurPartAsksForTheUsersMouseAndKeyboard(t *testing.T) {
	program := []map[string]any{step("click"), step("drag", "useSystemInput", true), step("pressKey", "useSystemInput", true), step("click", "useSystemInput", false)}
	for name, c := range map[string]struct {
		answer any // nil for nobody there
		yes    bool
	}{
		"yes": {"Yes", true}, "no": {"No", false}, "nobody": {nil, false},
		"words":    {map[string]any{"selected": []string{"Yes"}, "custom": "but not now"}, false},
		"no words": {map[string]any{"selected": []string{}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			answers := map[string]any{mayBegin: "Yes", mayNotes: "Yes"}
			if c.answer != nil {
				answers[mayMouse] = c.answer
			}
			asked, went := part(t, answers, openNotes, program)
			var mouse []partAsked
			for _, q := range asked {
				if q.Question == mayMouse {
					mouse = append(mouse, q)
				} else if q.Detail.Pointer {
					t.Errorf("%q is about the mouse", q.Question)
				}
			}
			if len(mouse) != 1 || !mouse[0].Detail.Pointer || mouse[0].Detail.App != "Notes" || mouse[0].Detail.Bundle != "com.example.Notes" || mouse[0].Detail.Call != "call-1" {
				t.Fatalf("asked %+v, want one question for the program, about Notes", mouse)
			}
			if len(went) != 5 || went[0] != "done" || went[1] != "done" || went[4] != "done" {
				t.Errorf("steps = %q, want those in the background done", went)
			}
			if (went[2] == "done") != c.yes || (went[3] == "done") != c.yes {
				t.Errorf("steps = %q, want those with the mouse done: %v", went, c.yes)
			}
		})
	}
}

// A no to the application is a no to the mouse in it, and the user is not asked twice.
func TestOurPartDoesNotAskForTheMouseWhereTheWhaleMayNotGo(t *testing.T) {
	asked, went := part(t, map[string]any{mayBegin: "Yes", mayNotes: "No", mayMouse: "Yes"}, openNotes, []map[string]any{step("click", "useSystemInput", true)})
	if slices.ContainsFunc(asked, func(q partAsked) bool { return q.Detail.Pointer }) || slices.Contains(went[1:], "done") {
		t.Errorf("asked %+v, went %q", asked, went)
	}
}

// While a button or a key is held down the user cannot take over, and dsh would keep it
// down from one program to the next.
func TestOurPartKeepsNothingPressedOnTheUsersMouseAndKeyboard(t *testing.T) {
	asked, went := part(t, map[string]any{mayBegin: "Yes", mayNotes: "Yes", mayMouse: "Yes"}, openNotes, []map[string]any{
		step("toggleMouse", "direction", "down", "useSystemInput", true),
		step("sendKeyEvent", "direction", "down", "useSystemInput", true),
		step("click", "holdMs", 3000, "useSystemInput", true),
		step("toggleMouse", "direction", "down"),
		step("click", "holdMs", 3000),
	})
	if slices.ContainsFunc(asked, func(q partAsked) bool { return q.Detail.Pointer }) {
		t.Errorf("the user was asked for what is not done anyway: %+v", asked)
	}
	for i, why := range went[1:4] {
		if !strings.Contains(why, "pressed") {
			t.Errorf("step %d: %q, want it refused", i, why)
		}
	}
	if went[4] != "done" || went[5] != "done" {
		t.Errorf("steps = %q, want the background left as it is", went)
	}
}
