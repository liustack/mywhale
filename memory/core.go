package memory

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Core is what a whale is given at the start of a session: the resident
// memories, most important first, then oldest first.
type Core struct {
	Profile []Memory
	Whale   []Memory
}

// Core returns the resident memories of the profile and of one whale. For
// Profile itself, Whale is empty.
func (s *Store) Core(ctx context.Context, whaleID int64) (Core, error) {
	all, err := list(ctx, s.db, `WHERE whale_id IN (0, ?) AND resident AND `+active+`
		ORDER BY importance DESC, created_at, id`, whaleID)
	if err != nil {
		return Core{}, err
	}
	var c Core
	for _, m := range all {
		if m.WhaleID == Profile {
			c.Profile = append(c.Profile, m)
		} else {
			c.Whale = append(c.Whale, m)
		}
	}
	return c, nil
}

// i18n: for the whale to read, so it does not follow the language of the interface
var kindNames = map[Kind]string{Fact: "事实", Agreement: "约定", Correction: "纠正"}

// RenderCore writes a Core as Markdown, one memory to a line, with its number to
// change it by and the day it was last put into words, in the zone loc. The same
// Core always gives the same text: the engine compares it to decide whether to
// rewrite its file.
func RenderCore(c Core, loc *time.Location) string {
	var b strings.Builder
	section := func(title string, all []Memory) {
		if len(all) == 0 {
			return
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("## " + title + "（编号是给你改记忆用的，不要念给用户）\n\n") // i18n: for the whale to read
		if slices.ContainsFunc(all, func(m Memory) bool { return m.Full != "" }) {
			b.WriteString("标着「有全文」的，只露出了一行。做那件事之前，先用 memory_search 的 open 翻开全文，照着做。\n\n") // i18n: likewise
		}
		for _, m := range all {
			// Line breaks go, so that content cannot pose as a heading or
			// as another memory.
			more := ""
			if m.Full != "" {
				more = "，有全文" // i18n: likewise
			}
			fmt.Fprintf(&b, "- #%d [%s，%s%s] %s\n", m.ID, kindNames[m.Kind], m.UpdatedAt.In(loc).Format(time.DateOnly), more, strings.Join(strings.Fields(m.Content), " ")) // i18n: likewise
		}
	}
	section("我的资料", c.Profile) // i18n: these two are for the whale to read
	section("这头鲸鱼的记忆", c.Whale)
	return b.String()
}
