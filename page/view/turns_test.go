package view

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// One at a time, the user before the looks that were there first, and a look
// that is under way gives way at once.
func TestTheUserGoesFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var line turns
		var had []string
		var mu sync.Mutex // the race detector does not know that a bubble takes turns
		note := func(name string) {
			mu.Lock()
			defer mu.Unlock()
			had = append(had, name)
		}
		look := func(name string) {
			for {
				turn, way := context.WithCancel(t.Context())
				if !line.take(t.Context(), way) {
					return
				}
				note(name)
				var gone bool
				select {
				case <-time.After(time.Minute):
				case <-turn.Done():
					gone = true
				}
				way()
				line.give()
				if !gone {
					return
				}
			}
		}
		go look("a")
		synctest.Wait()
		go look("b")
		time.Sleep(time.Second)
		began := time.Now()
		if !line.take(t.Context(), nil) || time.Since(began) != 0 {
			t.Fatalf("the user waited %v", time.Since(began))
		}
		note("user")
		time.Sleep(time.Hour) // nothing else has a turn meanwhile
		line.give()
		time.Sleep(time.Hour)
		mu.Lock()
		defer mu.Unlock()
		if want := []string{"a", "user", "b", "a"}; len(had) != 4 || had[1] != want[1] || had[2] != want[2] || had[3] != want[3] {
			t.Errorf("the turns went to %v, want %v", had, want)
		}
		line.mu.Lock()
		defer line.mu.Unlock()
		if line.taken {
			t.Error("a turn was not given back")
		}
	})
}

func TestATurnNobodyWaitsForAnyMore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var line turns
		never := func() {}
		line.take(t.Context(), never)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if line.take(ctx, never) {
			t.Error("two had a turn at once")
		}
		line.give()
		if !line.take(t.Context(), never) {
			t.Error("the turn was lost")
		}
	})
}
