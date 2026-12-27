package calendar_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/calendar"
)

// play makes a helper of a shell script.
func play(t *testing.T, script string) *calendar.Helper {
	t.Helper()
	app := filepath.Join(t.TempDir(), calendar.Bundle)
	bin := filepath.Join(app, "Contents", "MacOS")
	err := os.MkdirAll(bin, 0o755)
	if err == nil {
		err = os.WriteFile(filepath.Join(bin, "mywhale-calendar"), []byte("#!/bin/sh\n"+script), 0o755)
	}
	if err != nil {
		t.Fatal(err)
	}
	return calendar.Open(app)
}

func TestAHelperIsAskedOneLineAndAnswersOne(t *testing.T) {
	h := play(t, `read -r line
printf '%s' "$line" >"$0.asked"
echo '{"result":{"calendar":"all","reminders":"unasked"},"now":"2026-12-28T09:30","zone":"Asia/Shanghai"}'`)
	got, err := calendar.Request(t.Context(), h, calendar.Events)
	if err != nil || got[calendar.Events] != calendar.All || got[calendar.Reminders] != calendar.Unasked {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestWhatIsLeftOutAndWhatIsEmptyIsToldApart(t *testing.T) {
	none := ""
	line, err := json.Marshal(calendar.Question{Ask: calendar.AskSave, Set: &calendar.Fields{Notes: &none, Alerts: []int{}}})
	if want := `{"ask":"save","set":{"notes":"","alerts":[]}}`; err != nil || string(line) != want {
		t.Errorf("%s, %v, want %s", line, err, want)
	}
}

func TestHelperRefuses(t *testing.T) {
	h := play(t, `echo '{"error":{"code":"not_allowed","message":"none"}}'; exit 1`)
	_, err := h.Ask(t.Context(), calendar.Question{Ask: calendar.AskList})
	var no *calendar.Refused
	if !errors.As(err, &no) || no.Code != calendar.NotAllowed || no.Message != "none" {
		t.Errorf("got %v", err)
	}
}

func TestHelperThatBreaksIsNoAnswer(t *testing.T) {
	for _, script := range []string{`echo oops >&2; exit 3`, `echo '{}'`, `echo '{"result":'`} {
		if a, err := play(t, script).Ask(t.Context(), calendar.Question{Ask: calendar.AskList}); err == nil {
			t.Errorf("%s gave %+v", script, a)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := play(t, `exec sleep 20`).Ask(ctx, calendar.Question{Ask: calendar.AskRequest}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
}

// The helper reads times and days itself, in the time zone the computer is in.
func TestDaysAndTimesOfTheHelper(t *testing.T) {
	swift, err := exec.LookPath("swiftc")
	if err != nil {
		t.Skip("no swiftc")
	}
	dir := t.TempDir()
	main := filepath.Join(dir, "main.swift")
	if err := os.WriteFile(main, []byte(`import Foundation
struct Failure: Error { let code, message: String }
for a in CommandLine.arguments.dropFirst() {
    guard let at = try? Wall.date(a), let end = try? Wall.end(a) else { print("bad"); continue }
    print(Int(at.timeIntervalSince1970), Wall.day(at), Wall.minute(at), Wall.minute(end))
}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(dir, "wall")
	if out, err := exec.Command(swift, "-o", program, "../cmd/calendar/Wall.swift", main).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	cmd := exec.Command(program, "2026-12-29", "2026-12-29T15:00", "2026-11-01", "2026-11-31", "2026-12-29T24:00", "29.12.2026", "2026-12-29T15:00Z", "")
	cmd.Env = append(os.Environ(), "TZ=America/New_York")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	want := `1798520400 2026-12-29 2026-12-29T00:00 2026-12-30T00:00
1798574400 2026-12-29 2026-12-29T15:00 2026-12-29T15:01
1793505600 2026-11-01 2026-11-01T00:00 2026-11-02T00:00
bad
bad
bad
bad
bad`
	if got := strings.TrimSpace(string(out)); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
