package tools

import (
	"context"
	"fmt"
	"strings"
)

// codenameText is what a codename is, for the tools that give one.
const codenameText = "The codename of the goal: what the user and the whales call it, short and fixed, so that it is easy to say and to pass on. " +
	"In the language the user writes in: in Chinese at most 6 characters, in English at most 3 words, " + codenameExamples + ". " +
	"Not a job title, and not a name for a whale."

// i18n: said to the whale, and not shown to anybody
const codenameExamples = "such as 东京之行 or Tokyo Trip"

func (s *Server) addWhaleTools() {
	add(s, Standing, "whale_list",
		"List all whales and the goal of each. Your briefing names the others as well. Use it when one you look for is not there, "+
			"and before whale_propose to make sure no whale already covers that work.",
		object(props{}),
		func(ctx context.Context, c Caller, _ struct{}) (string, error) {
			whales, err := s.cfg.Backend.ListWhales(ctx, c)
			if err != nil {
				return "", err
			}
			lines := make([]string, len(whales))
			for i, w := range whales {
				you := ""
				if w.ID == c.WhaleID {
					you = " (you)"
				}
				lines[i] = fmt.Sprintf("#%d %s%s: %s", w.ID, oneLine(w.Name), you, oneLine(w.Duty))
			}
			return strings.Join(lines, "\n"), nil
		})

	add(s, Standing, "whale_ask",
		"Hand a message to another whale. It works on it and its reply comes to you later, so this returns at once. "+
			"Use it when the matter belongs to that whale's duty. It costs the user money, so do not use it for what you can do yourself, "+
			"and do not send thanks or acknowledgements.",
		object(props{
			"whale_id": number("Number of the other whale, from your briefing or whale_list."),
			"message": str("What you need from it. It cannot see your conversation, so include the background, file paths and what kind of answer you want. "+
				"With forward, only the user's words.", MaxAsk),
			"forward": boolean("true to pass on what the user said here that belongs to that whale's goal. message is then their words, copied exactly. " +
				"That whale answers the user in its own chat, and nothing comes back to you. If it cannot be forwarded, you are told why: tell the user, and ask whether to go on with it here."),
			"memory_id": memoryArg(),
			"task_id":   taskArg(),
		}, "whale_id", "message"),
		func(ctx context.Context, c Caller, a struct {
			WhaleID  int64  `json:"whale_id"`
			Message  string `json:"message"`
			Forward  bool   `json:"forward"`
			MemoryID int64  `json:"memory_id"`
			inTask
		}) (string, error) {
			var v check
			v.id("whale_id", a.WhaleID)
			if a.WhaleID == c.WhaleID {
				v.fail("whale_id %d: that is you, ask another whale.", a.WhaleID)
			}
			v.text("message", &a.Message, MaxAsk, true)
			v.optional("memory_id", a.MemoryID)
			if v.err != nil {
				return "", v.err
			}
			if err := s.cfg.Backend.AskWhale(ctx, c, Ask{WhaleID: a.WhaleID, Message: a.Message, MemoryID: a.MemoryID, Forward: a.Forward}); err != nil {
				return "", err
			}
			if a.Forward {
				return fmt.Sprintf("Forwarded to whale #%d. It answers the user in its own chat, and nothing comes back to you. "+
					"Now tell the user in one plain sentence that this belongs to that whale's goal, naming the goal, and that you forwarded it there. Say nothing more about it.", a.WhaleID), nil
			}
			return fmt.Sprintf("Sent to whale #%d. Its reply will come to you later, do not wait or send it again.", a.WhaleID), nil
		})

	add(s, OnDemand, "whale_propose",
		"Use when the user brings something new that they will come back to over days or weeks: offers them a new goal, with a whale of its own.\n"+
			"What the user will come back to and go on talking about gets a whale of its own. "+
			"What is handed over and only waits for a result is a long task: use task_start for that. "+
			"The user sees a card with the codename and the goal, may change both, and nothing is created unless they agree on it.",
		object(props{
			"codename": str(codenameText, MaxName),
			"duty": str("One sentence on what is to come true or to stay true, in the user's language. How things are to be, never a job. "+
				"It is the user's goal, read by them under that heading: no I and no you in it, and nothing about the whale.", MaxDuty),
			"message": str("What the user would say to the new whale to begin, in their language and as they would say it. It cannot see this chat, so put in all that they told you about it. Once the user agrees, the new whale gets it from you and begins with it.", MaxAsk),
			"task_id": taskArg(),
		}, "codename", "duty", "message"),
		func(ctx context.Context, c Caller, a struct {
			Name    string `json:"codename"`
			Duty    string `json:"duty"`
			Message string `json:"message"`
			inTask
		}) (string, error) {
			var v check
			v.codename("codename", &a.Name, true)
			v.text("duty", &a.Duty, MaxDuty, true)
			v.text("message", &a.Message, MaxAsk, true)
			if v.err != nil {
				return "", v.err
			}
			if err := s.cfg.Backend.ProposeWhale(ctx, c, Proposal{Name: a.Name, Duty: a.Duty, Message: a.Message}); err != nil {
				return "", err
			}
			return "The user sees a card. The whale is created only if they agree.", nil
		})

	add(s, Standing, "whale_take_on",
		"Write down the codename of your goal and what the goal is, and how that counts. The user sees it in the app. "+
			"Call it once by yourself, with a codename and a goal, as soon as you know what this is about. The main whale does not. "+
			"After that, by yourself only how it counts, and the rest only when the user asks for another codename or another goal: "+
			"then give what is to change and their words in quote.",
		object(props{
			"codename": str(codenameText, MaxName),
			"duty": str("One sentence on what is to come true or to stay true, as you understand it, in the language the user writes in. "+
				"How things are to be, never a job. It is the user's goal, read by them under that heading: no I and no you in it, and nothing about yourself.", MaxDuty),
			"kind": choice("What kind of goal it is. evidence: it ends, and there will be proof the app can check, such as a file, a command that ran, a page. "+
				"user_says: it ends when the user says it is done, such as a trip that is planned. "+
				"keep: it has no end, something is to stay true, such as accounts that add up every month.", DutyKinds),
			"done_when": str("Only if you can name something concrete: what shows it is done, or for keep that it holds. "+
				"Which file, which command, what the user will see, in the language the user writes in. Take it from what the user said or showed you. "+
				"If they named nothing of the kind, leave it out: that the user says it is done is the kind user_says, not a done_when. Never make one up.", MaxDoneWhen),
			"quote": str("Only for a change the user asked for: the words they asked with, copied exactly, character for character, from one of their last messages. "+
				"The first time, when you choose the codename yourself, leave it out.", MaxQuote),
			"task_id": taskArg(),
		}),
		func(ctx context.Context, c Caller, a struct {
			Name     string `json:"codename"`
			Duty     string `json:"duty"`
			Kind     string `json:"kind"`
			DoneWhen string `json:"done_when"`
			Quote    string `json:"quote"`
			inTask
		}) (string, error) {
			var v check
			v.text("quote", &a.Quote, MaxQuote, false)
			v.codename("codename", &a.Name, false)
			v.text("duty", &a.Duty, MaxDuty, false)
			v.text("done_when", &a.DoneWhen, MaxDoneWhen, false)
			if a.Kind != "" {
				v.oneOf("kind", a.Kind, DutyKinds)
			}
			if a.Name == "" && a.Duty == "" && a.Kind == "" && a.DoneWhen == "" {
				v.fail("give what is to change: the codename, the goal, or how it counts.")
			}
			if v.err != nil {
				return "", v.err
			}
			now, err := s.cfg.Backend.TakeOn(ctx, c, Matter{Name: a.Name, Duty: a.Duty, Kind: a.Kind, DoneWhen: a.DoneWhen, Quote: a.Quote})
			if err != nil {
				return "", err
			}
			seen := "The user sees that in the chat, so go on without mentioning it."
			switch {
			case a.Name == "" && a.Duty == "":
				return "How it counts is written down. " + seen, nil
			case now.NameKept:
				return fmt.Sprintf("The goal is written down. The codename stays %s, as the user chose it themselves. %s", oneLine(now.Name), seen), nil
			case a.Duty == "":
				return fmt.Sprintf("The codename is %s now. %s", oneLine(now.Name), seen), nil
			case a.Name == "":
				return "The goal is written down. " + seen, nil
			}
			return fmt.Sprintf("The codename is %s now, and the goal is written down. %s", oneLine(now.Name), seen), nil
		})
}
