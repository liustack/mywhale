package computer_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/computer"
)

// The test program also plays the helper: a bundle whose executable is a script
// that runs it. It speaks what cmd/computer builds speaks, as recorded from it:
// --ensure-shared starts a server of its own, prints that it is ready and ends.
const playing = "MYWHALE_TEST_HELPER"

func TestMain(m *testing.M) {
	if plan := os.Getenv(playing); plan != "" {
		play(plan, os.Args[1:])
		return
	}
	os.Exit(m.Run())
}

// plan is what the played helper answers.
type plan struct {
	Refuse  string            // fails to start, saying this
	Answers map[string]string // by method: the result, or "!CODE message"
	Log     string            // what it was asked, a line each
}

type helper struct {
	*computer.Helper
	t    *testing.T
	plan plan
	file string
}

func (h *helper) set(change func(*plan)) {
	h.t.Helper()
	change(&h.plan)
	text, err := json.Marshal(h.plan)
	if err == nil {
		err = os.WriteFile(h.file, text, 0o600)
	}
	if err != nil {
		h.t.Fatal(err)
	}
}

// asked gives the lines the helper was sent.
func (h *helper) asked() []string {
	h.t.Helper()
	text, err := os.ReadFile(h.plan.Log)
	if err != nil {
		h.t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(text)), "\n")
}

func playHelper(t *testing.T) *helper {
	t.Helper()
	dir := t.TempDir()
	h := &helper{t: t, file: filepath.Join(dir, "plan"), plan: plan{Answers: map[string]string{}, Log: filepath.Join(dir, "log")}}
	h.set(func(*plan) {})
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	app := bundle(t, dir, []byte(fmt.Sprintf("#!/bin/sh\n%s='%s' exec '%s' \"$@\"\n", playing, h.file, self)))
	if h.Helper, err = computer.Open(app); err != nil {
		t.Fatal(err)
	}
	return h
}

// bundle makes an application that holds nothing but the executable.
func bundle(t *testing.T, dir string, executable []byte) string {
	t.Helper()
	app := filepath.Join(dir, computer.Bundle)
	bin := filepath.Join(app, "Contents", "MacOS")
	err := os.MkdirAll(bin, 0o755)
	if err == nil {
		err = os.WriteFile(filepath.Join(bin, "mywhale-computer"), executable, 0o755)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>mywhale-computer</string>
<key>CFBundleIdentifier</key><string>com.liustack.mywhale.computer</string>
<key>MyWhaleHarnessVersion</key><string>9.9.9</string>
</dict></plist>`), 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func play(file string, args []string) {
	var p plan
	text, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(text, &p)
	}
	if err != nil {
		panic(err)
	}
	option := map[string]string{}
	for i := 1; i+1 < len(args); i += 2 {
		option[args[i]] = args[i+1]
	}
	key, dir := option["--runtime-key"], option["--runtime-directory"]
	socket := filepath.Join(dir, key+".sock")
	ready := fmt.Sprintf(`{"type":"ready","protocol":1,"runtimeKey":%q,"pid":%d,"instanceId":"x"}`+"\n", key, os.Getpid())
	switch args[0] {
	case "--ensure-shared":
		if p.Refuse != "" {
			fmt.Printf(`{"type":"error","code":"NATIVE_STARTUP","message":%q}`+"\n", p.Refuse)
			os.Exit(1)
		}
		serve := exec.Command(os.Args[0], append([]string{"--serve"}, args[1:]...)...)
		if err := serve.Start(); err != nil {
			panic(err)
		}
		for range 500 {
			if _, err := os.Stat(socket); err == nil {
				fmt.Print(ready)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		os.Exit(1)
	case "--serve":
		l, err := net.Listen("unix", socket)
		if err != nil {
			panic(err)
		}
		conn, err := l.Accept()
		if err != nil {
			panic(err)
		}
		p.serve(conn, ready)
		l.Close()
	}
}

func (p plan) serve(conn net.Conn, ready string) {
	log, err := os.OpenFile(p.Log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	note := func(line string) { fmt.Fprintln(log, line) }
	in := bufio.NewScanner(conn)
	for in.Scan() {
		var m struct{ Type, ID, Method string }
		if err := json.Unmarshal(in.Bytes(), &m); err != nil {
			panic(err)
		}
		note(in.Text())
		if m.Type == "hello" {
			fmt.Fprint(conn, ready)
			continue
		}
		answer := p.Answers[m.Method]
		if code, message, refused := strings.Cut(strings.TrimPrefix(answer, "!"), " "); refused && strings.HasPrefix(answer, "!") {
			fmt.Fprintf(conn, `{"id":%q,"error":{"code":%q,"message":%q}}`+"\n", m.ID, code, message)
			continue
		}
		fmt.Fprintf(conn, `{"id":%q,"result":%s}`+"\n", m.ID, answer)
	}
	note("closed")
}
