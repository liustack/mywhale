package whale

import (
	"slices"
	"testing"

	"github.com/liustack/mywhale/avatar"
)

// However many seas there come to be, each gets its turn before one is used
// twice.
func TestSpreadReachesEverySea(t *testing.T) {
	for n := 2; n <= 30; n++ {
		for start := range n {
			got := spread(start, n)
			if got[0] != start {
				t.Errorf("of %d from %d it starts at %d", n, start, got[0])
			}
			slices.Sort(got)
			for i := range n {
				if len(got) != n || got[i] != i {
					t.Fatalf("of %d from %d it reaches %v", n, start, got)
				}
			}
		}
	}
}

func TestNewLookKeepsOffTakenSeas(t *testing.T) {
	own, err := NewLook("小蓝", nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := avatar.New("小蓝", avatar.Options{Version: avatar.Latest})
	if err != nil {
		t.Fatal(err)
	}
	if own.Sea != string(p.Traits.Sea) {
		t.Errorf("with all free it got %s, not its own %s", own.Sea, p.Traits.Sea)
	}
	var taken []string
	for range avatar.AllSeas() {
		l, err := NewLook("小蓝", taken)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(taken, l.Sea) {
			t.Fatalf("%s was taken, of %v", l.Sea, taken)
		}
		taken = append(taken, l.Sea)
	}
	if l, err := NewLook("小蓝", taken); err != nil || l != own {
		t.Errorf("with none free it got %+v, %v, want its own", l, err)
	}
}
