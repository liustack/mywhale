package tools

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

func (s *Server) addMemoryTools() {
	add(s, Standing, "memory_search",
		"Search your own long term memory and the user's profile (facts about the user that every whale shares). "+
			"Use it before asking the user something they may have told you already, and to find the number of a memory you want to change. "+
			"A result marked "+someWords+" does not have all your words and may be about something else, one marked "+otherForm+" has one of them only in another form: decided for decide, but also io for iOS. "+
			"One marked "+byOtherName+" was found by one of the other ways of saying it you saved when you wrote the memory, not by the memory's own words. "+
			"Resident memories are already in your context with their numbers, no need to search for those. "+
			"For the exact words of past conversations use history_search instead.",
		object(props{
			"query": str("Words to look for, in the language they were likely written in. A few keywords work better than a question.", MaxQuery),
			"also":  alsoArg(),
			"limit": number(fmt.Sprintf("Most results to return, 1 to %d, default %d.", MaxResults, DefaultResults)),
		}, "query"),
		func(ctx context.Context, c Caller, a struct {
			Query string   `json:"query"`
			Also  []string `json:"also"`
			Limit int      `json:"limit"`
		}) (string, error) {
			var v check
			v.text("query", &a.Query, MaxQuery, true)
			a.Also = v.phrasings("also", a.Also, MaxAlso, MaxQuery)
			v.count("limit", &a.Limit, DefaultResults, MaxResults)
			if v.err != nil {
				return "", v.err
			}
			found, err := s.cfg.Backend.SearchMemory(ctx, c, MemoryQuery{Query: a.Query, Also: a.Also, Limit: a.Limit})
			if err != nil {
				return "", err
			}
			const next = "Try other words for it, or search what was said with history_search. " +
				"If that finds nothing either, tell the user you do not have it. Do not guess."
			if len(found) == 0 {
				return "No memory matches. " + next, nil
			}
			var lines []string
			if !slices.ContainsFunc(found, func(m FoundMemory) bool { return m.Fit != SomeWords }) {
				lines = append(lines, "No memory has all of your words, only some of them. If none of these is about it, go on looking. "+next)
			}
			for _, m := range found {
				lines = append(lines, s.memoryLine(m.Memory, m.Fit))
			}
			return strings.Join(lines, "\n"), nil
		})

	add(s, Standing, "memory_write",
		"Save one thing you will need beyond this conversation: a lasting fact, an agreement about how to work, or a correction the user gave you. "+
			"Save it as soon as you learn it, not at the end. "+
			"Do not save what only matters for the job at hand, and do not copy the chat: everything said stays searchable with history_search. "+
			"One short statement per memory that makes sense on its own. "+
			"If it changes something you already remember, give the old number in replaces so that two versions do not live side by side. "+
			"The answer tells you how it was saved, do not claim more than that to the user.",
		object(props{
			"kind":    choice("fact: something true. agreement: how you and the user decided to do things. correction: something you got wrong and must not repeat.", Kinds),
			"content": str("The statement, in the user's language.", MaxMemory),
			"aliases": list("Other ways the user may refer to what this is about when they ask again later, each a few keywords, in the user's language. "+
				"Give them when the user used one wording but is likely to ask in different words another time: a nickname or name for someone or a project, a synonym, a topic said more than one way. "+
				"They are only used to find the memory, never shown. Leave it out when the statement already has the words the user would search by. Up to "+fmt.Sprint(MaxAliases)+".",
				map[string]any{"type": "string", "maxLength": MaxAlias}, MaxAliases),
			"quote": str("The user's own words this rests on, copied character for character from their message. "+
				"No paraphrase, translation, fixed typos or added punctuation. The app looks the quote up in the chat and only then counts the memory as said by the user. "+
				"Leave it out if the user did not say it.", MaxQuote),
			"about_user": boolean("true if it is about the user themselves (who they are, preferences that hold everywhere). It goes into the profile all whales share."),
			"resident": boolean("true to have it in your context in every session. Only for what you need all the time: space is limited, " +
				"and only what the user said or confirmed can be resident. " +
				"Left out, it is as the one it replaces."),
			"importance": number("1 to 5, default 3. 5 means getting it wrong would really hurt."),
			"replaces":   number("Number of an older memory that this one takes the place of."),
			"task_id":    taskArg(),
		}, "kind", "content"),
		func(ctx context.Context, c Caller, a struct {
			Kind       string   `json:"kind"`
			Content    string   `json:"content"`
			Aliases    []string `json:"aliases"`
			Quote      string   `json:"quote"`
			AboutUser  bool     `json:"about_user"`
			Resident   *bool    `json:"resident"`
			Importance int      `json:"importance"`
			Replaces   int64    `json:"replaces"`
			inTask
		}) (string, error) {
			var v check
			v.oneOf("kind", a.Kind, Kinds)
			v.text("content", &a.Content, MaxMemory, true)
			v.strings("aliases", a.Aliases, MaxAliases, MaxAlias)
			v.text("quote", &a.Quote, MaxQuote, false)
			if a.Importance < 0 || a.Importance > 5 {
				v.fail("importance must be between 1 and 5.")
			}
			v.optional("replaces", a.Replaces)
			if v.err != nil {
				return "", v.err
			}
			r, err := s.cfg.Backend.WriteMemory(ctx, c, MemoryDraft{
				Kind: a.Kind, Content: a.Content, Aliases: a.Aliases, Quote: a.Quote, AboutUser: a.AboutUser,
				Resident: a.Resident, Importance: a.Importance, Replaces: a.Replaces,
			})
			if err != nil {
				return "", err
			}
			if r.Known {
				return fmt.Sprintf("You have this one already: #%d, %s. Nothing was added.", r.Memory.ID, r.standing()), nil
			}
			out := saved("Saved", r)
			if len(r.Near) > 0 {
				out += "\nYou also remember this, and it still counts:"
				for _, m := range r.Near {
					out += "\n" + s.memoryLine(m, AsTyped)
				}
				out += "\nIf what you just saved makes one of these wrong, make the same call again with its number in replaces. If they are only related, leave them."
			}
			return out, nil
		})

	add(s, Standing, "memory_update",
		"Change a memory you have by its number: edit its text, delete it, restore a deleted one, pin it (make it resident) or unpin it. "+
			"Use it when a memory turns out wrong or out of date, when the user asks you to forget something, or to free resident space. "+
			"When the new information is a different statement, prefer memory_write with replaces.",
		object(props{
			"id":      number("Number of the memory, the one after # in results."),
			"action":  choice("What to do with it.", Actions),
			"content": str("The new text. Only with action edit.", MaxMemory),
			"task_id": taskArg(),
		}, "id", "action"),
		func(ctx context.Context, c Caller, a struct {
			ID      int64  `json:"id"`
			Action  string `json:"action"`
			Content string `json:"content"`
			inTask
		}) (string, error) {
			var v check
			v.id("id", a.ID)
			v.oneOf("action", a.Action, Actions)
			v.text("content", &a.Content, MaxMemory, a.Action == "edit")
			if a.Action != "edit" && a.Content != "" {
				v.fail("content only goes with action edit.")
			}
			if v.err != nil {
				return "", v.err
			}
			r, err := s.cfg.Backend.UpdateMemory(ctx, c, MemoryChange{ID: a.ID, Action: a.Action, Content: a.Content})
			if err != nil {
				return "", err
			}
			if a.Action == "delete" {
				return fmt.Sprintf("Deleted #%d. memory_update with action restore brings it back.", a.ID), nil
			}
			done := map[string]string{"edit": "Edited", "restore": "Restored", "pin": "Pinned", "unpin": "Unpinned"}
			return saved(done[a.Action], r), nil
		})
}

// memoryLine is a memory in a list.
func (s *Server) memoryLine(m Memory, f Fit) string {
	return fmt.Sprintf("%s %s, %s: %s", resultNumber(m.ID, f), m.traits(), s.date(m.Updated), oneLine(m.Content))
}

var origins = map[string]string{"user": "said by the user", "inferred": "your inference", "external": "from outside content"}

func (m Memory) traits() string {
	t := m.Kind + ", " + origins[m.Origin]
	if m.Resident {
		t += ", resident"
	}
	if m.Profile {
		t += ", about the user"
	}
	return t
}

// standing is what a memory counts as, and why it is not resident.
func (r MemoryResult) standing() string {
	t := r.Memory.traits()
	switch {
	case r.Memory.Resident:
	case r.NotResident != "":
		t += ", not resident because " + strings.TrimSuffix(r.NotResident, ".")
	default:
		t += ", not resident"
	}
	return t
}

// saved says how a memory ended up.
func saved(done string, r MemoryResult) string {
	out := fmt.Sprintf("%s #%d: %s.", done, r.Memory.ID, r.standing())
	if len(r.Replaced) > 0 {
		ids := make([]string, len(r.Replaced))
		for i, id := range r.Replaced {
			ids[i] = fmt.Sprintf("#%d", id)
		}
		out += " It replaces " + strings.Join(ids, " and ") + "."
	}
	return out
}
