package tools

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// ourNumber is how a number of ours is written: a whale, thread, automation or
// memory, as #2.
var ourNumber = regexp.MustCompile(`[#\x{FF03}][0-9]+`) // FF03 is the full-width #

// readable refuses a memory text with one of our numbers in it. The user reads
// every memory in the app, where those numbers mean nothing, and they go stale.
func (c *check) readable(name, v string) {
	if n := ourNumber.FindString(v); n != "" {
		c.fail("%s has %s in it. The user reads every memory, and numbers of whales, threads, automations and memories mean nothing to them: "+
			"name it the way the user does, as Morning Spanish, or leave it out. A number of the user's own, as of an issue, write without the sign.", name, n)
	}
}

func (s *Server) addMemoryTools() {
	add(s, Standing, "memory_search",
		"Search your own long term memory and the user's profile (facts about the user that every whale shares). "+
			"Use it before asking the user something they may have told you already, and to find the number of a memory you want to change. "+
			"A result marked "+someWords+" does not have all your words and may be about something else, one marked "+otherForm+" has one of them only in another form: decided for decide, but also io for iOS. "+
			"One marked "+byOtherName+" was found by one of the other ways of saying it you saved when you wrote the memory, not by the memory's own words. "+
			"Resident memories are already in your context with their numbers, no need to search for those. "+
			"One marked "+hasFull+" is how a job is done, of which you see one line: before you do that job, call this with open set to its number and no query, and follow what it says. "+
			"For the exact words of past conversations use history_search instead.",
		object(props{
			"query": str("Words to look for, in the language they were likely written in. A few keywords work better than a question.", MaxQuery),
			"open":  number("In place of query: the number of a memory with a full text, to read all of it."),
			"also":  alsoArg(),
			"limit": number(fmt.Sprintf("Most results to return, 1 to %d, default %d.", MaxResults, DefaultResults)),
		}),
		func(ctx context.Context, c Caller, a struct {
			Query string   `json:"query"`
			Open  int64    `json:"open"`
			Also  []string `json:"also"`
			Limit int      `json:"limit"`
		}) (string, error) {
			var v check
			v.optional("open", a.Open)
			v.text("query", &a.Query, MaxQuery, a.Open == 0)
			if a.Open != 0 && a.Query != "" {
				v.fail("give either query or open.")
			}
			a.Also = v.phrasings("also", a.Also, MaxAlso, MaxQuery)
			v.count("limit", &a.Limit, DefaultResults, MaxResults)
			if v.err != nil {
				return "", v.err
			}
			if a.Open != 0 {
				m, err := s.cfg.Backend.OpenMemory(ctx, c, a.Open)
				if err != nil {
					return "", err
				}
				return s.memoryLine(m, AsTyped) + "\n\n" + m.Full, nil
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
			"How a job of several steps is done is one agreement too: its gist in content, the steps in full and what the job is called in job. "+
			"If the user says in the message you are answering that it is to be done like this from now on, or each time, call this with those words in quote before you open, run or change anything, and then do the work: it is saved at once. "+
			"In any other case the user is asked on a small card and it is saved only if they agree. "+
			"That is how you suggest keeping a way: when the user asks for the same kind of job a second time and none of your agreements covers it, call this once after the work, with job and full and no quote. "+
			"Not inside a long task: say in its result what is worth keeping. "+
			"The answer tells you how it was saved, do not claim more than that to the user.",
		object(props{
			"kind": choice("fact: something true. agreement: how you and the user decided to do things. correction: something you got wrong and must not repeat.", Kinds),
			"content": str("The statement, in the user's language: about the user, close to how they said it. The user reads it in the app. "+
				"Leave out what you did or asked, and numbers like #2, and name things in the app's words: a long task is a thread, a routine an automation.", MaxMemory),
			"aliases": list("Other ways the user may refer to what this is about when they ask again later, each a few keywords, in the user's language. "+
				"Give them when the user used one wording but is likely to ask in different words another time: a nickname or name for someone or a project, a synonym, a topic said more than one way. "+
				"They are only used to find the memory, never shown. Leave it out when the statement already has the words the user would search by. Up to "+fmt.Sprint(MaxAliases)+".",
				map[string]any{"type": "string", "maxLength": MaxAlias}, MaxAliases),
			"quote": str("The user's own words this rests on, copied character for character from their message. "+
				"No paraphrase, translation, fixed typos or added punctuation. The app looks the quote up in the chat and only then counts the memory as said by the user. "+
				"Leave it out if the user did not say it.", MaxQuote),
			"job": str("Only with full: what the user calls this job, a few words in their language, like weekly report. They see it in the question whether to do the weekly report like this from now on.", MaxJob),
			"full": str("Only with kind agreement and job: how the job is done, in Markdown and in the user's language. The steps in order, what to watch out for, how the user wants the result, how to check it. "+
				"Write it for somebody who has not seen this conversation. Leave out what only held this one time, and never put in passwords or keys. "+
				"content is then the one line that stays in your context, and starts with the job. To change one that is there, open it first, and give the whole new text and its number in replaces.", MaxFull),
			"not_like":   list("Only when an earlier call told you what the user turned down: the numbers of those, once you are sure that this is none of them in other words.", map[string]any{"type": "integer"}, MaxNotLike),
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
			Job        string   `json:"job"`
			Full       string   `json:"full"`
			NotLike    []int64  `json:"not_like"`
			inTask
		}) (string, error) {
			var v check
			v.oneOf("kind", a.Kind, Kinds)
			v.text("content", &a.Content, MaxMemory, true)
			v.readable("content", a.Content)
			v.strings("aliases", a.Aliases, MaxAliases, MaxAlias)
			v.text("quote", &a.Quote, MaxQuote, false)
			if a.Importance < 0 || a.Importance > 5 {
				v.fail("importance must be between 1 and 5.")
			}
			v.optional("replaces", a.Replaces)
			v.text("job", &a.Job, MaxJob, false)
			v.text("full", &a.Full, MaxFull, false)
			switch {
			case (a.Job == "") != (a.Full == ""):
				v.fail("job and full go together: what the job is called, and how it is done.")
			case a.Full != "" && a.Kind != "agreement":
				v.fail("full only goes with kind agreement.")
			case a.Full != "" && a.AboutUser:
				// Each whale learns its own ways. Only who the user is goes to all of them.
				v.fail("how a job is done is your own: leave out about_user.")
			case len(a.NotLike) > MaxNotLike:
				v.fail("not_like has %d items, the most is %d.", len(a.NotLike), MaxNotLike)
			}
			if v.err != nil {
				return "", v.err
			}
			r, err := s.cfg.Backend.WriteMemory(ctx, c, MemoryDraft{
				Kind: a.Kind, Content: a.Content, Aliases: a.Aliases, Quote: a.Quote, AboutUser: a.AboutUser,
				Resident: a.Resident, Importance: a.Importance, Replaces: a.Replaces,
				Job: a.Job, Full: a.Full, NotLike: a.NotLike,
			})
			if err != nil {
				return "", err
			}
			if r.Offered {
				return "Not saved. The user is asked on a card whether to do it like this from now on, and it counts only once they agree. The card holds nothing up: go on, do not ask them in words as well, and do not say that you saved it.", nil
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
			"When the new information is a different statement, prefer memory_write with replaces. That is also how one with a full text is changed. Not inside a long task.",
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
			v.readable("content", a.Content)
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

// hasFull marks a memory of which only a line is shown.
const hasFull = "has full text"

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
	if m.HasFull {
		t += ", " + hasFull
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
