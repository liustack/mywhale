package whales

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/apptest"
)

func TestDescribeSaysEachThingOnce(t *testing.T) {
	apptest.In(t, "zh-Hans")
	r := &Roster{
		Leaving: ui.NewSignalFunc(map[int64]bool{}, nil),
		Need:    func(int64) string { return "" },
		Stuck:   func(Whale) string { return "" },
		Doubt:   func(Whale) string { return "" },
	}
	for _, c := range []struct {
		k    Whale
		want string
	}{
		{Whale{Name: "写手"}, "写手"},
		{Whale{Name: "写手", State: Thinking}, "写手，在想"},
		{Whale{Name: "写手", State: Working, Doing: "在改首页", Waiting: 1}, "写手，在干活，1 件等你处理。在改首页"},
		{Whale{Name: "写手", Last: "改好了", Unread: 2}, "写手，2 条没看。改好了"},
	} {
		if got := r.Describe(c.k); got != c.want {
			t.Errorf("念成了 %q，应当是 %q", got, c.want)
		}
	}
}
