package chat

import (
	"strings"

	s "github.com/egoist/mygo/style"
)

const center = s.Center

func trim(t string) string { return strings.TrimSpace(t) }

// line1 是一段话写成一行。
func line1(t string) string { return strings.Join(strings.Fields(t), " ") }

// clip 是一段话开头的 n 个字，截了就带省略号。
func clip(t string, n int) string {
	if r := []rune(t); len(r) > n {
		return string(r[:n]) + "…"
	}
	return t
}

func contains(text, query string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(query))
}
