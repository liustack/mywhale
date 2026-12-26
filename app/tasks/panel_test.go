package tasks

import (
	"slices"
	"testing"
	"time"
)

// 右栏的后台任务按要你做什么分组：等你的在最上，在做的其次，做完的最后，最近的在前。
func TestTasksAreGroupedByWhatTheyNeedFromYou(t *testing.T) {
	at := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	all := []Task{
		{ID: 1, Phase: Verified, Ended: at},
		{ID: 2, Phase: Running},
		{ID: 3, Phase: AwaitingApproval},
		{ID: 4, Phase: Failed, Ended: at.Add(time.Hour)},
		{ID: 5, Phase: Interrupted, Ended: at},
		{ID: 6, Phase: AwaitingReview},
		{ID: 7, Phase: AwaitingAnswer},
	}
	var got []int64
	var groups []Group
	for _, k := range ordered(all) {
		got = append(got, k.ID)
		groups = append(groups, k.Group())
	}
	if want := []int64{3, 5, 7, 2, 6, 4, 1}; !slices.Equal(got, want) {
		t.Errorf("次序是 %v，该是 %v", got, want)
	}
	if want := []Group{NeedsYou, NeedsYou, NeedsYou, Working, Working, Over, Over}; !slices.Equal(groups, want) {
		t.Errorf("分组是 %v", groups)
	}
	if n := shown(all); n != 6 {
		t.Errorf("先亮出 %d 件，做完的该只露最近一件", n)
	}
	if n := shown(all[1:2]); n != 1 {
		t.Errorf("没有做完的时亮出 %d 件", n)
	}
}
