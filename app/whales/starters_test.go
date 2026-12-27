package whales_test

import (
	"slices"
	"testing"

	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
)

// 每种语言都是同样的三件具体的事。
func TestStartersAreTheSameThreeThings(t *testing.T) {
	for _, tag := range apptest.Languages {
		apptest.In(t, tag)
		want := []string{locales.StarterTrip(), locales.StarterAccounts(), locales.StarterPractice()}
		if got := whales.Starters(); !slices.Equal(got, want) {
			t.Errorf("%s：给的是 %q，应当是 %q", tag, got, want)
		}
	}
}
