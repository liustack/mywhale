package whales_test

import (
	"slices"
	"testing"

	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
)

// 示例只给还没接事的，每种语言都是同样的三件具体的事。接了事的不再给。
func TestOnlyAWhaleWithNothingToLookAfterGetsStarters(t *testing.T) {
	for _, tag := range apptest.Languages {
		apptest.In(t, tag)
		want := []string{locales.StarterTrip(), locales.StarterAccounts(), locales.StarterPractice()}
		if got := whales.Starters(" "); !slices.Equal(got, want) {
			t.Errorf("%s：还没接事的给的是 %q，应当是 %q", tag, got, want)
		}
		if got := whales.Starters("三月底去东京五天"); len(got) != 0 {
			t.Errorf("%s：接了事的还给 %q", tag, got)
		}
	}
}
