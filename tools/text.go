package tools

import (
	"strings"
	"time"

	"github.com/liustack/mywhale/whale"
)

// Limits on text from the model, in characters, and on result counts.
const (
	MaxQuery  = 200
	MaxMemory = 500
	MaxQuote  = 500
	MaxPath   = 1024

	// Other ways to refer to a memory, given when it is written.
	MaxAliases = 5
	MaxAlias   = 100
	// Other ways of saying what a search is for.
	MaxAlso = 3

	MaxTitle    = 80
	MaxBrief    = 8000
	MaxProgress = 200
	MaxSummary  = 2000
	MaxEvidence = 20
	MaxCommand  = 1000
	MaxExcerpt  = 2000
	MaxURL      = 2000
	MaxPrompt   = 4000
	MaxRemind   = 500
	MaxCron     = 100
	MaxPattern  = 100
	MaxNotLike  = 20
	MaxName     = whale.MaxNameWidth // in columns, see whale.NameWidth
	MaxDuty     = 500
	MaxDoneWhen = whale.MaxDoneWhen
	MaxStuck    = 200
	MaxAsk      = 4000
	MaxAnswer   = 1000
	MaxFiles    = 20
	MaxNote     = 200
	MaxReason   = 300
	MaxWould    = 2000

	// MaxFull is of the full text of a memory, which package memory holds to as
	// many bytes.
	MaxFull = 40000
	MaxJob  = 40

	// Longer routine prompts are cut in the list.
	ListExcerpt = 200

	DefaultAround = 4
	MaxAround     = 20
	// Longer messages are cut in results.
	SearchExcerpt = 300
	ReadExcerpt   = 2000

	DefaultResults = 8
	MaxResults     = 30
)

// MinTaskTokens is the smallest token_limit a long task takes: below it the
// task stops on its first few steps and waits for the user for nothing.
const MinTaskTokens = 50000

// date and minute show a time in the user's zone, with the weekday so that
// neither the model nor the user has to work it out.
func (s *Server) date(t time.Time) string { return t.In(s.cfg.Location).Format("Mon 2006-01-02") }

// oneLine keeps a list at one line per item, and keeps text that came from
// outside from passing for another item.
func oneLine(t string) string { return strings.Join(strings.Fields(t), " ") }

func (s *Server) minute(t time.Time) string {
	return t.In(s.cfg.Location).Format("Mon 2006-01-02 15:04")
}

// cut keeps the first n characters and says that there were more, so that a
// cut message is not quoted as if whole.
func cut(t string, n int) string {
	if r := []rune(t); len(r) > n {
		return string(r[:n]) + " [cut]"
	}
	return t
}

// sentence joins a heading and free text without doubling the full stop.
// i18n: the full stops of both languages
func sentence(t string) string { return strings.TrimRight(oneLine(t), ".。") }
