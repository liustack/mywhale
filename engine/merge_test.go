package engine

import (
	"slices"
	"testing"

	"github.com/liustack/mywhale/tools"
)

type hit struct {
	id  int64
	fit tools.Fit
}

func mergeHits(limit int, newest bool, lists ...[]hit) (ids []int64, fits []tools.Fit) {
	for _, f := range merged(lists, limit, newest, func(h hit) int64 { return h.id }, func(h hit) tools.Fit { return h.fit }) {
		ids, fits = append(ids, f.Item.id), append(fits, f.Fit)
	}
	return ids, fits
}

func somes(ids ...int64) []hit {
	var out []hit
	for _, id := range ids {
		out = append(out, hit{id, tools.SomeWords})
	}
	return out
}

// What two ways of saying it find counts for both, and is there once.
func TestMergedAddsUpWhatSeveralFind(t *testing.T) {
	ids, _ := mergeHits(10, false, somes(1, 2, 3), somes(3, 4))
	if want := []int64{3, 1, 2, 4}; !slices.Equal(ids, want) {
		t.Errorf("got %v, want %v", ids, want)
	}
}

func TestMergedPutsTheWordsOfTheQueryFirst(t *testing.T) {
	query := []hit{{1, tools.AsTyped}, {2, tools.ByAlias}, {3, tools.SomeWords}, {4, tools.SomeWords}}
	// 3 has all the words of the other way, 5 too but the query did not find it.
	another := []hit{{5, tools.AsTyped}, {3, tools.AsTyped}}
	ids, fits := mergeHits(10, false, query, another)
	if want := []int64{1, 2, 3, 5, 4}; !slices.Equal(ids, want) {
		t.Errorf("got %v, want %v", ids, want)
	}
	// Only the query decides what has all of its words.
	if want := []tools.Fit{tools.AsTyped, tools.ByAlias, tools.SomeWords, tools.SomeWords, tools.SomeWords}; !slices.Equal(fits, want) {
		t.Errorf("fits %v, want %v", fits, want)
	}
}

// A memory found by its aliases stays after one with the words itself, even
// when another way of saying it finds it too.
func TestMergedKeepsAnAliasAfterTheWordsThemselves(t *testing.T) {
	ids, _ := mergeHits(10, false, []hit{{1, tools.AsTyped}, {2, tools.ByAlias}}, []hit{{2, tools.AsTyped}})
	if want := []int64{1, 2}; !slices.Equal(ids, want) {
		t.Errorf("got %v, want %v", ids, want)
	}
}

// Words like 的 and 了 are in nearly every row. A way of saying it made of them
// has all of its words in rows about anything, which must not come before what
// the query found.
func TestMergedLetsNoWayOfSayingItLiftWhatTheQueryMissed(t *testing.T) {
	ids, fits := mergeHits(10, false, somes(1, 2), []hit{{7, tools.AsTyped}, {8, tools.AsTyped}, {9, tools.AsTyped}})
	if ids[0] != 1 || slices.Contains(fits, tools.AsTyped) {
		t.Errorf("got %v as %v", ids, fits)
	}
}

func TestMergedStopsAtTheLimitAndAtMaxSome(t *testing.T) {
	var many []int64
	for i := range 2 * maxSome {
		many = append(many, int64(i+1))
	}
	if ids, _ := mergeHits(3, false, somes(many...)); !slices.Equal(ids, []int64{1, 2, 3}) {
		t.Errorf("limit 3: %v", ids)
	}
	if ids, _ := mergeHits(3*maxSome, false, append([]hit{{999, tools.AsTyped}}, somes(many...)...)); len(ids) != maxSome+1 {
		t.Errorf("%d rows, want %d with some of the words and the one with all", len(ids), maxSome)
	}
}

func TestMergedNewestFirst(t *testing.T) {
	ids, _ := mergeHits(10, true, []hit{{2, tools.AsTyped}, {5, tools.SomeWords}}, []hit{{9, tools.SomeWords}, {1, tools.AsTyped}})
	if want := []int64{2, 9, 5, 1}; !slices.Equal(ids, want) {
		t.Errorf("got %v, want %v", ids, want)
	}
}

func TestPhrasingsWithNothingNew(t *testing.T) {
	for _, c := range []struct {
		query string
		also  []string
		want  []string
	}{
		{"合同 违约金 比例", []string{"违约金", "比例 合同", "违约金 怎么算"}, []string{"合同 违约金 比例", "违约金 怎么算"}},
		{"Reply prefer", []string{"reply", "reply length", " REPLY  LENGTH "}, []string{"Reply prefer", "reply length"}},
		{"周报", nil, []string{"周报"}},
	} {
		if got := phrasings(c.query, c.also); !slices.Equal(got, c.want) {
			t.Errorf("phrasings(%q, %q) = %q, want %q", c.query, c.also, got, c.want)
		}
	}
}

// The step under a search says what was searched for: the query, never the
// other ways of saying it.
func TestTheStepShowsOnlyTheQuery(t *testing.T) {
	if got := summary([]byte(`{"also":["美式 加糖"],"query":"咖啡 口味"}`)); got != "咖啡 口味" {
		t.Errorf("the step says %q", got)
	}
}
