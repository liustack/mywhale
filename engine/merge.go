package engine

import (
	"cmp"
	"slices"
	"strings"

	"github.com/liustack/mywhale/tools"
)

// A search can be given more than one way of saying what is looked for. Each is
// searched on its own, for its best perPhrasing, for what has all of its words,
// and all their words together once more, for what has only some (together).
const (
	perPhrasing = 50
	// maxSome is the most rows with only some of the words, of all the ways
	// together: past them the driver gives no more.
	maxSome = 100
	// rrfK is k of reciprocal rank fusion: the 1st and the 2nd of a list count
	// for nearly the same, so that one list does not decide alone.
	rrfK = 60
)

// phrasings is the query and the other ways of saying it that have a word it
// does not, each once. One with only words of the query finds nothing the query
// does not, and its own order of those, by fewer of the words, is a worse one:
// it would push down what the query found best.
func phrasings(query string, also []string) []string {
	words := func(s string) []string { return strings.Fields(strings.ToLower(s)) }
	have := map[string]bool{}
	for _, w := range words(query) {
		have[w] = true
	}
	out, seen := []string{query}, map[string]bool{}
	for _, a := range also {
		key := strings.Join(words(a), " ")
		if !seen[key] && slices.ContainsFunc(words(a), func(w string) bool { return !have[w] }) {
			seen[key] = true
			out = append(out, a)
		}
	}
	return out
}

// together is all the words of the ways of saying it as one search, or "" for
// one way. What has only some of the words is best found so: the driver counts
// each word once, by how rare it is. Put together from a search of each, a row
// with one word that the query and another way both have, 运费 of 运费 and of
// 免运费, counts twice and goes before one with two words of the query: the new
// statement of a change of mind with both its words falls behind old ones with
// one.
func together(phrasings []string) string {
	if len(phrasings) < 2 {
		return ""
	}
	return strings.Join(phrasings, " ")
}

// searchAll searches each way of saying it for its best perPhrasing, and when
// there is more than one, all their words together for the best maxSome.
func searchAll[T any](query string, also []string, find func(text string, limit int) ([]T, error)) (lists [][]T, joint []T, err error) {
	ps := phrasings(query, also)
	for _, text := range ps {
		found, err := find(text, perPhrasing)
		if err != nil {
			return nil, nil, err
		}
		lists = append(lists, found)
	}
	if text := together(ps); text != "" {
		if joint, err = find(text, maxSome); err != nil {
			return nil, nil, err
		}
	}
	return lists, joint, nil
}

// The groups of merged rows, closest first.
const (
	allOfQuery   = iota // all of the words that were searched for
	alias               // all of them, only in the aliases
	allOfAnother        // all of the words of another way of saying it, not of the query
	some                // some of the words
	none                // counts for nothing
)

// class is where a row that one way of saying it found stands among all.
// phrasing 0 is the query itself. Having all of the words of another way says
// less than having those of the query. And it lifts only a row the query found
// too: a way of saying it made of words like 的 and 了 has all of them in rows
// about anything, which it would put before what the query found. What has
// only some of the words of one, or all of another but nothing of the query,
// counts by the joint search of all their words, when there is one.
func class(phrasing int, f tools.Fit, byQuery, joint bool) int {
	switch {
	case f == tools.SomeWords && phrasing > 0 && joint, phrasing > 0 && !byQuery:
		return none
	case f == tools.SomeWords:
		return some
	case phrasing > 0:
		return allOfAnother
	case f == tools.ByAlias:
		return alias
	}
	return allOfQuery
}

// found is a row of merged and how it fits what was searched for.
type found[T any] struct {
	Item T
	Fit  tools.Fit
}

// merged puts together what each way of saying it found, lists[0] being what
// the query itself found, each in its order, and joint, what the words of all
// of them found as one search when there is more than one, each row of it of the group
// some. The groups of class come one after the other, and within one a row
// counts 1/(rrfK+rank) for every list it counts in, the scores added:
// reciprocal rank fusion. With newest the larger id comes first instead. A row
// is there once, at the closest group it has in any list, and as that list has
// it. One that has all the words of another way only is
// given as having some of those of the query, which it does: it may be about
// something else.
func merged[T any](lists [][]T, joint []T, limit int, newest bool, id func(T) int64, fit func(T) tools.Fit) []found[T] {
	type row struct {
		found[T]
		group int
		best  [none]float64 // the best of each group
		score float64
		first int // the order it was first found in, for equal scores
	}
	rows, byQuery := map[int64]*row{}, map[int64]bool{}
	for _, t := range lists[0] {
		byQuery[id(t)] = true
	}
	var order []int64
	add := func(t T, rank, g int) {
		k, f := id(t), fit(t)
		if g == none {
			return
		}
		r, ok := rows[k]
		switch {
		case !ok:
			r = &row{found: found[T]{t, f}, group: g, first: len(order)}
			rows[k] = r
			order = append(order, k)
		case g < r.group || g == r.group && f < r.Fit:
			r.found, r.group = found[T]{t, f}, g
		}
		r.best[g] = max(r.best[g], 1/float64(rrfK+rank+1))
	}
	for p, list := range lists {
		for rank, t := range list {
			add(t, rank, class(p, fit(t), byQuery[id(t)], len(lists) > 1))
		}
	}
	for rank, t := range joint {
		add(t, rank, some)
	}
	sorted := make([]*row, 0, len(order))
	for _, k := range order {
		r := rows[k]
		r.score = r.best[r.group]
		sorted = append(sorted, r)
	}
	slices.SortStableFunc(sorted, func(a, b *row) int {
		if c := cmp.Compare(a.group, b.group); c != 0 {
			return c
		}
		if newest {
			return cmp.Compare(id(b.Item), id(a.Item))
		}
		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.first, b.first))
	})
	var out []found[T]
	n := 0
	for _, r := range sorted {
		if len(out) == limit {
			break
		}
		if r.group == some {
			if n == maxSome {
				break
			}
			n++
		}
		if r.group >= allOfAnother {
			r.Fit = tools.SomeWords
		}
		out = append(out, r.found)
	}
	return out
}
