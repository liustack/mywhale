package engine_test

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// fresh runs f on an engine that nobody has started. serve stands in for
// putting the tools on a local address. The test fails when anything, such as
// Close, waits for good.
func fresh(t *testing.T, f func(e *engine.Engine), serve func(e *engine.Engine) (stop func() error, err error)) {
	synctest.Test(t, func(t *testing.T) {
		d, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "whales.db"), engine.Migrations...)
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		var tools http.Handler
		var e *engine.Engine
		e, err = engine.New(engine.Config{
			DB: d, Dir: t.TempDir(), Location: time.UTC, Secrets: &enginetest.Keys{},
			Harness: enginetest.NewHarness(t, enginetest.NewDisk(), func() http.Handler { return tools }),
			Log:     func(err error) { t.Errorf("the engine logged: %v", err) },
			Serve: func(h http.Handler) (string, func() error, error) {
				tools = h
				stop, err := serve(e)
				return "http://tools.test/mcp", stop, err
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		f(e)
		synctest.Wait()
	})
}

func TestAnEngineThatDidNotStartCanBeClosed(t *testing.T) {
	broken := errors.New("no free port")
	fresh(t, func(e *engine.Engine) {
		if err := e.Start(context.Background()); !errors.Is(err, broken) {
			t.Errorf("Start: %v", err)
		}
		if _, err := e.CreateWhale(context.Background(), engine.NewWhale{Name: "小鲸"}); !errors.Is(err, engine.ErrClosed) {
			t.Errorf("a whale was made on an engine that did not start: %v", err)
		}
		if err := e.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}, func(*engine.Engine) (func() error, error) { return nil, broken })
}

// Two goroutines on one whale would each take half of what it is told.
func TestAWhaleMadeWhileTheEngineStartsIsRefused(t *testing.T) {
	fresh(t, func(e *engine.Engine) {
		if err := e.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		if all, err := e.Whales(context.Background(), true); err != nil || len(all) != 0 {
			t.Errorf("whales %+v, %v", all, err)
		}
		if _, err := e.CreateWhale(context.Background(), engine.NewWhale{Name: "小鲸"}); err != nil {
			t.Errorf("after the start: %v", err)
		}
		if err := e.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}, func(e *engine.Engine) (func() error, error) {
		if _, err := e.CreateWhale(context.Background(), engine.NewWhale{Name: "早鲸"}); !errors.Is(err, engine.ErrClosed) {
			t.Errorf("CreateWhale during Start: %v", err)
		}
		return func() error { return nil }, nil
	})
}

func TestClosingWhileTheEngineStarts(t *testing.T) {
	served, closed := false, make(chan error, 1)
	fresh(t, func(e *engine.Engine) {
		if err := e.Start(context.Background()); !errors.Is(err, engine.ErrClosed) {
			t.Errorf("Start: %v", err)
		}
		if err := <-closed; err != nil {
			t.Errorf("Close: %v", err)
		}
		if served {
			t.Error("the tools are still on their address")
		}
	}, func(e *engine.Engine) (func() error, error) {
		served = true
		go func() { closed <- e.Close() }()
		time.Sleep(time.Second)
		return func() error { served = false; return nil }, nil
	})
}
