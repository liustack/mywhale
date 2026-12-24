package chat

import (
	"strings"

	s "github.com/egoist/mygo/style"
)

const center = s.Center

func trim(t string) string { return strings.TrimSpace(t) }

func contains(text, query string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(query))
}
