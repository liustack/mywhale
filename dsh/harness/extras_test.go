package harness_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/dsh/dshtest"
	"github.com/liustack/mywhale/engine"
)

func (f *fixture) equip(name string) {
	f.t.Helper()
	i := slices.IndexFunc(f.setup.Presets, func(p engine.Preset) bool { return p.Name == name })
	p := &f.setup.Presets[i]
	p.SkillDir = filepath.Join(filepath.Dir(filepath.Dir(p.Dir)), "skills", name)
	if err := os.MkdirAll(p.SkillDir, 0o755); err != nil {
		f.t.Fatal(err)
	}
	row := func(id, name string) connector.Row {
		return connector.Row{ID: "connector-" + id, Name: "@deepseek-ai/dsh-mcp-client", Inject: []string{"credentials"}, Config: connector.RowConfig{
			ServerName: name, Transport: "streamable-http", URL: "http://127.0.0.1:1/mcp",
			Headers: map[string]string{"Authorization": "${credential:MYWHALE_SECRET_1}"}, ExpandTemplates: true, StartupTimeoutMs: 1000,
		}}
	}
	p.Connectors = []connector.Row{row("1", "notes"), row("2", "mail")}
	p.ConnectorTools = []string{"mcp__notes__find", "mcp__mail__send"}
	p.Computer = true
	f.setup.Secrets = []string{"MYWHALE_SECRET_1=hunter2"}
}

func TestSkillsConnectorsAndTheComputerReachDSH(t *testing.T) {
	srv := dshtest.New(t)
	f := down(t, srv, "whale-1", "whale-2")
	f.equip("whale-1")
	srv.CutConnector("whale-1", "mail")
	srv.SetSkills("whale-1", "weekly-report")
	f.start()
	one, two := f.session("whale-1"), f.session("whale-2")
	if got, err := f.h.Skills(testContext(t), one); err != nil || !slices.Equal(got, []string{"weekly-report"}) {
		t.Errorf("Skills = %v, %v", got, err)
	}
	if _, err := f.h.Skills(testContext(t), "session-of-nobody"); !errors.Is(err, engine.ErrNoSession) {
		t.Errorf("Skills of a session that is not open: %v", err)
	}

	// dsh would end the turn if the whale was shown other tools than it was
	// given, the one for the computer included.
	f.send(one, "message-1", engine.Queue)
	end, all := until[engine.TurnEnded](f.ear)
	if end.End != engine.EndCompleted {
		t.Fatalf("end = %+v", end)
	}
	if got := only[engine.ConnectorsChecked](all); len(got) != 1 || len(got[0].Missing) != 1 || got[0].Missing[0].Name != "mail" ||
		!got[0].Missing[0].Gone || !slices.Equal(got[0].Missing[0].Tools, []string{"mcp__mail__send"}) {
		t.Errorf("checked = %+v, want all of mail missing", got)
	}
	f.send(two, "message-2", engine.Queue)
	if end, all := until[engine.TurnEnded](f.ear); end.End != engine.EndCompleted || len(only[engine.ConnectorsChecked](all)) != 0 {
		t.Errorf("the whale without any: %+v, %+v", end, all)
	}

	root := filepath.Dir(filepath.Dir(filepath.Dir(f.dir("whale-1"))))
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if b, err := os.ReadFile(path); err == nil && strings.Contains(string(b), "hunter2") {
			t.Errorf("the secret is in %s", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestForkGoesOnFromAMark(t *testing.T) {
	f := up(t, dshtest.New(t), "whale-1", "whale-2")
	one := f.session("whale-1")
	f.send(one, "message-1", engine.Queue)
	first, _ := until[engine.TurnEnded](f.ear)
	f.send(one, "message-2", engine.Queue)
	second, _ := until[engine.TurnEnded](f.ear)
	if first.Mark == 0 || second.Mark <= first.Mark {
		t.Fatalf("marks = %d, %d", first.Mark, second.Mark)
	}
	fork, err := f.h.Fork(testContext(t), one, first.Mark, "whale-1", f.dir("whale-1"))
	if err != nil || fork == one {
		t.Fatalf("Fork = %s, %v", fork, err)
	}
	f.send(fork, "message-3", engine.Queue)
	_, all := until[engine.TurnEnded](f.ear)
	if got := only[engine.TurnStarted](all); len(got) != 1 || got[0].RequestID != "message-3" {
		t.Errorf("turns = %+v, want only the one of the fork", got)
	}
	for name, try := range map[string]struct {
		session, preset string
		mark            int64
	}{
		"no such session": {"session-of-nobody", "whale-1", first.Mark},
		"another whale":   {one, "whale-2", first.Mark},
	} {
		if _, err := f.h.Fork(testContext(t), try.session, try.mark, try.preset, f.dir(try.preset)); !errors.Is(err, engine.ErrNoSession) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
