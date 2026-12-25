package engine_test

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

// The other tests run on a clock of their own and without a network. This one
// has the real ones, and many callers at a time for the race detector.
func TestWithARealClockAndNetwork(t *testing.T) {
	dir := t.TempDir()
	d, err := db.Open(ctx, filepath.Join(dir, "whales.db"), engine.Migrations...)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	dsh := enginetest.NewHarness(t, enginetest.NewDisk(), nil)
	e, err := engine.New(engine.Config{DB: d, Harness: dsh, Dir: dir, Log: func(err error) { t.Error(err) }, Secrets: &enginetest.Keys{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := e.Close(); err != nil {
			t.Error(err)
		}
	}()
	eventually := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("still not: %s", what)
			}
		}
	}
	const whales, messages = 3, 5
	var all sync.WaitGroup
	for i := range whales {
		made, err := e.CreateWhale(ctx, engine.NewWhale{Name: fmt.Sprintf("whale %d", i)})
		if err != nil {
			t.Fatal(err)
		}
		dsh.Play(made.ID, func(t *enginetest.Turn) {
			t.Ours("memory_write", args{"kind": "fact", "content": "over the wire"})
			t.Say("a", "b")
		})
		for j := range messages {
			all.Go(func() {
				if _, err := e.Send(ctx, made.ID, engine.Outgoing{Key: fmt.Sprint(i, j), Text: "hello"}); err != nil {
					t.Error(err)
				}
				e.Whales(ctx, false)
				e.Health()
			})
		}
	}
	all.Wait()
	pod, err := e.Whales(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range pod {
		eventually("all is said and answered", func() bool {
			ms, err := e.Messages(ctx, x.ID, 0, 100)
			if err != nil {
				t.Fatal(err)
			}
			sent, answered := 0, false
			for _, m := range ms {
				if m.Kind == whale.KindUser && m.State == whale.StateSent {
					sent++
				}
				answered = answered || m.Kind == whale.KindWhale && m.State == whale.StateDone
			}
			return sent == messages && answered
		})
		eventually("the memory is kept", func() bool {
			ms, err := e.Memories(ctx, x.ID, engine.MemoryFilter{})
			return err == nil && len(ms) == 1
		})
	}
}
