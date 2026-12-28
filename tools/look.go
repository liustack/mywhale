package tools

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A whale that only looks tries something out before the user trusts it: it is to
// change nothing, whatever it thinks it may do. dsh gives it no tool of its own
// that writes or runs anything, connector.Relay holds the calls to connectors, and
// this file is where the tools of the application are held.

// manner is what becomes of a call to one of our tools by a whale that only looks.
type manner int

const (
	// held is the default, so that a new tool changes nothing in a look until
	// somebody has thought about it: the call is noted and not done.
	held manner = iota
	// heldAsks is for one the user would have been asked about first.
	heldAsks
	// looks changes nothing, and is done.
	looks
	// ofTask is about the long task itself. A look has an end of its own.
	ofTask
	// chatOnly is refused in any long task, so it is no part of what would have
	// happened.
	chatOnly
)

var manners = map[string]manner{
	"memory_search": looks, "history_search": looks, "history_read": looks,
	"task_list": looks, "routine_list": looks, "whale_list": looks, "skill_list": looks,
	"connector_offer": looks, // the card it brings up only leads the user somewhere

	"folder_request": heldAsks, "whale_propose": heldAsks,

	// There is no page to open, as none was written.
	"task_progress": ofTask, "task_finish": ofTask, "page_check": ofTask,

	// What a task learns it puts in its result, see WriteMemory of the engine.
	"memory_write": chatOnly, "memory_update": chatOnly,
	"task_start": chatOnly, "task_continue": chatOnly, "whale_take_on": chatOnly, "skill_draft": chatOnly,
	"routine_create": chatOnly, "routine_propose": chatOnly, "routine_update": chatOnly, "routine_delete": chatOnly, "routine_run_now": chatOnly,
	"goal_reached": chatOnly, "goal_stuck": chatOnly, "goal_missed": chatOnly,
}

// Looks says that a tool of ours changes nothing.
func Looks(tool string) bool { return manners[tool] == looks }

// NotDone answers a call that was held. It is no error: the whale is to go on, so
// that the user sees all it would do and not just the first thing.
const NotDone = "Not done: this is a trial run, in which nothing is changed. The app has noted it for the user. Go on as if it had worked, and do not try another way."

// hold answers a call that is not done.
func (s *Server) hold(ctx context.Context, c Caller, tool string, args json.RawMessage) (string, error) {
	switch m := manners[tool]; m {
	case ofTask:
		return "This is a trial run, so there is nothing to report or to close. It ends with your last message.", nil
	case chatOnly:
		return "", refuse("This cannot be done in a long task, and this trial run stands for one. Say in your last message what you would want.")
	default:
		if tool == WouldDo {
			var w Would
			if err := decode(args, &w); err != nil {
				return "", err
			}
			if err := w.check(); err != nil {
				return "", err
			}
		}
		if err := s.cfg.Backend.Hold(ctx, c, Held{Tool: tool, Args: args, Asks: m == heldAsks}); err != nil {
			return "", err
		}
		return NotDone, nil
	}
}

// WouldDo is the tool with which a whale that only looks says what it would have
// done with the tools it is not given: write a file, or run a command. No other
// whale is shown it, and it is in neither Names nor the Fingerprint.
const WouldDo = "would_do"

// What WouldDo is about.
const (
	WouldWrite = "file"
	WouldRun   = "command"
	WouldElse  = "other"
)

// Would is what it is called with.
type Would struct {
	Kind   string `json:"kind"`
	What   string `json:"what"`
	Detail string `json:"detail"`
}

func (w Would) check() error {
	var v check
	v.oneOf("kind", w.Kind, wouldKinds)
	v.text("what", &w.What, MaxPath, true)
	v.text("detail", &w.Detail, MaxWould, false)
	return v.err
}

var wouldKinds = []string{WouldWrite, WouldRun, WouldElse}

func (s *Server) addLookTool() {
	def := &mcp.Tool{
		Name: WouldDo,
		Description: "Only in a trial run: say what you would do now, in place of doing it. You have no tool here that writes files or runs commands. " +
			"Call this at each point where you would, once for each file and each command, and then go on as if it had worked. The user reads the list.",
		InputSchema: object(props{
			"kind":   choice("file for making, changing or deleting a file, command for a command in the terminal, other for anything else.", wouldKinds),
			"what":   str("The absolute path of the file, or the exact command, or for other a short sentence in the user's language.", MaxPath),
			"detail": str("What would be in the file or change in it, or what the command is for. A few sentences in the user's language.", MaxWould),
		}, "kind", "what"),
	}
	serve(s, Standing, def, func(_ context.Context, _ Caller, _ Would) (string, []byte, error) {
		// One that looks never gets here, see hold.
		return "", nil, refuse("This is no trial run. Do it.")
	})
}
