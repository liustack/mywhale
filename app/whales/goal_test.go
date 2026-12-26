package whales

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/apptest"
)

// 哪天做成的照那一天整句写，不把「今天」拼进别的句子里。
func TestTheDayAGoalWasReachedReadsAsASentence(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	for tag, want := range map[string][3]string{
		"en":      {"Done today", "Done yesterday", "Done on "},
		"zh-Hans": {"今天做成了", "昨天做成了", "做成了"},
	} {
		apptest.In(t, tag)
		for i, ago := range []int{0, 1, 3} {
			got := Whale{Reached: now.AddDate(0, 0, -ago)}.Counts(now)
			if i < 2 && !slices.Equal(got, []string{want[i]}) {
				t.Errorf("%s %d days ago: %q, want %q", tag, ago, got, want[i])
			}
			if i == 2 && (len(got) != 1 || !strings.Contains(got[0], want[i]) || strings.Contains(got[0], "today") || strings.Contains(got[0], "今天")) {
				t.Errorf("%s %d days ago: %q", tag, ago, got)
			}
		}
	}
}
