package tools

import (
	"strings"
	"time"
)

// Limits on text from the model, in characters, and on result counts.
const (
	MaxQuery  = 200
	MaxMemory = 500
	MaxQuote  = 500
	MaxPath   = 1024

	DefaultResults = 8
	MaxResults     = 30
)

// date and minute show a time in the user's zone, with the weekday so that
// neither the model nor the user has to work it out.
func (s *Server) date(t time.Time) string { return t.In(s.cfg.Location).Format("Mon 2006-01-02") }

// oneLine keeps a list at one line per item, and keeps text that came from
// outside from passing for another item.
func oneLine(t string) string { return strings.Join(strings.Fields(t), " ") }
