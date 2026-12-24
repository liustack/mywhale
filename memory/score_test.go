package memory_test

import (
	"math"
	"testing"
	"time"

	"github.com/liustack/mywhale/memory"
)

const day = 24 * time.Hour

func TestScore(t *testing.T) {
	half := 30 * day
	for _, c := range []struct {
		name string
		in   memory.Signals
		want float64
	}{
		{"just written, top importance", memory.Signals{Importance: 5}, 0.25 + 0.15},
		{"just written, lowest importance", memory.Signals{Importance: 1}, 0.15},
		{"one half-life old", memory.Signals{Importance: 1, Age: 30 * day}, 0.075},
		{"two half-lives old", memory.Signals{Importance: 3, Age: 60 * day}, 0.125 + 0.0375},
		{"clock set back", memory.Signals{Importance: 1, Age: -day}, 0.15},
		{"relevance has its place", memory.Signals{Relevance: 1, Importance: 5}, 1},
	} {
		if got := memory.Score(c.in, half); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: Score(%+v) = %v, want %v", c.name, c.in, got, c.want)
		}
	}
}
