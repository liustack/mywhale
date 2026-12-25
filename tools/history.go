package tools

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func (s *Server) addHistoryTools() {
	add(s, "history_search",
		"Full text search over your whole conversation with the user, including everything long gone from your context. "+
			"Use it when the user refers to something said before, or when you need their exact words or the date of something. "+
			"Each result is the original text with who said it, when, and a message number. "+
			"The first ones come with what was said right before and after, indented. "+
			"A result ending in [part] is the part of a longer message that matches, one ending in [cut] is only its beginning. Read the rest with history_read.",
		object(props{
			"query": str("Words that were likely said, in the language they were said in. Give all the distinctive ones.", MaxQuery),
			"from":  str("Only messages from this day on, like 2026-12-25.", 10),
			"to":    str("Only messages up to and including this day, like 2026-12-25.", 10),
			"sort":  choice("newest: among messages that match equally well, the newest first. Leave it out to have the best match first.", []string{"newest"}),
			"limit": number(fmt.Sprintf("Most results to return, 1 to %d, default %d.", MaxResults, DefaultResults)),
		}, "query"),
		func(ctx context.Context, c Caller, a struct {
			Query string `json:"query"`
			From  string `json:"from"`
			To    string `json:"to"`
			Sort  string `json:"sort"`
			Limit int    `json:"limit"`
		}) (string, error) {
			var v check
			v.text("query", &a.Query, MaxQuery, true)
			from := s.day(&v, "from", a.From)
			to := s.day(&v, "to", a.To)
			if !from.IsZero() && !to.IsZero() && from.After(to) {
				v.fail("from is after to.")
			}
			if a.Sort != "" {
				v.oneOf("sort", a.Sort, []string{"newest"})
			}
			v.count("limit", &a.Limit, DefaultResults, MaxResults)
			if v.err != nil {
				return "", v.err
			}
			q := HistoryQuery{Query: a.Query, From: from, Limit: a.Limit, Newest: a.Sort != ""}
			if !to.IsZero() {
				q.Before = to.AddDate(0, 0, 1)
			}
			found, err := s.cfg.Backend.SearchHistory(ctx, c, q)
			if err != nil {
				return "", err
			}
			if len(found) == 0 {
				return "No message matches.", nil
			}
			order := "Best match first."
			if q.Newest {
				order = "Newest first among equally good matches."
			}
			passages := []string{order + " Where messages disagree, what the user said last holds."}
			for _, p := range found {
				passages = append(passages, s.passage(p))
			}
			return strings.Join(passages, "\n\n"), nil
		})

	add(s, "history_read",
		"Read the conversation around one message, to see what was meant and what was answered. "+
			"Use it with a message number from history_search.",
		object(props{
			"id":     number("Number of the message, the one after # in results."),
			"around": number(fmt.Sprintf("How many messages before and after to include, 1 to %d, default %d.", MaxAround, DefaultAround)),
		}, "id"),
		func(ctx context.Context, c Caller, a struct {
			ID     int64 `json:"id"`
			Around int   `json:"around"`
		}) (string, error) {
			var v check
			v.id("id", a.ID)
			v.count("around", &a.Around, DefaultAround, MaxAround)
			if v.err != nil {
				return "", v.err
			}
			found, err := s.cfg.Backend.ReadHistory(ctx, c, HistoryWindow{ID: a.ID, Around: a.Around})
			if err != nil {
				return "", err
			}
			if len(found) == 0 {
				return "No such message.", nil
			}
			lines := make([]string, len(found))
			for i, m := range found {
				// Indented, so that a line inside a message cannot pass for
				// the next message.
				lines[i] = s.head(m) + strings.ReplaceAll(cut(m.Text, ReadExcerpt), "\n", "\n  ")
			}
			return strings.Join(lines, "\n"), nil
		})
}

// passage writes a message to a line, so that none can pass for another. What
// was only said around a result is indented.
func (s *Server) passage(p Passage) string {
	lines := make([]string, len(p))
	for i, l := range p {
		text := oneLine(l.Text)
		switch {
		case !l.Hit:
			lines[i] = "  " + s.head(l.Message) + cut(text, SearchExcerpt)
			continue
		case l.Part == Matching:
			text += " [part]"
		case l.Part == Beginning:
			text += " [cut]"
		}
		lines[i] = s.head(l.Message) + text
	}
	return strings.Join(lines, "\n")
}

// day reads an optional date in the user's zone.
func (s *Server) day(v *check, name, value string) time.Time {
	if value == "" {
		return time.Time{}
	}
	t, err := time.ParseInLocation("2006-01-02", value, s.cfg.Location)
	if err != nil {
		v.fail("%s must be a date like 2026-12-25, got %q.", name, value)
	}
	return t
}

func (s *Server) head(m Message) string {
	who := m.Author
	switch {
	case m.FromUser:
		who = "user"
	case who == "":
		who = "you"
	}
	return fmt.Sprintf("#%d %s %s: ", m.ID, s.minute(m.At), who)
}
