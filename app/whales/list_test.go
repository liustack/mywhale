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
		{Whale{Name: "1.4 发版"}, "1.4 发版"},
		{Whale{Name: "1.4 发版", State: Thinking}, "1.4 发版，在想"},
		{Whale{Name: "1.4 发版", State: Working, Doing: "在改公告", Waiting: 1}, "1.4 发版，在干活，1 件等你处理。在改公告"},
		{Whale{Name: "1.4 发版", Last: "改好了", Unread: 2}, "1.4 发版，2 条没看。改好了"},
	} {
		if got := r.Describe(c.k); got != c.want {
			t.Errorf("念成了 %q，应当是 %q", got, c.want)
		}
	}
}
