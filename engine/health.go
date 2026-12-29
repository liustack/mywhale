package engine

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/liustack/mywhale/tools"
)

// Problem is something that keeps whales from working and that the user can
// do something about.
type Problem string

const (
	NotInstalled Problem = "not_installed"
	// NotFound says that dsh was not found while it is not known where the user
	// has their commands. It may well be installed.
	NotFound       Problem = "not_found"
	UnknownVersion Problem = "unknown_version" // of dsh
	Broken         Problem = "broken"          // does not start, or keeps ending
	SignedOut      Problem = "signed_out"      // never signed in, or expired
	OutOfCredit    Problem = "out_of_credit"
	Offline        Problem = "offline"
	NoMemory       Problem = "no_memory" // dsh is not connected to the tools a whale always has
	NoKit          Problem = "no_kit"    // nor to those it loads when it needs them
	ModelError     Problem = "model_error"
	RateLimited    Problem = "rate_limited" // waiting helps, nothing else does
	ServerError    Problem = "server_error" // the same
	// LogUploaded says that dsh sent a session log away, although that is
	// turned off. Only closing the application and opening it again goes on.
	LogUploaded Problem = "log_uploaded"
	// WhaleBroken is for one whale that dsh does not run, mostly over its
	// tools, while the others go on. TryAgain starts dsh again.
	WhaleBroken Problem = "whale_broken"
	// ModelGone is for one whale: the model it is set to is not there any more,
	// or not for this account. It stops instead of taking another one. The user
	// has to choose.
	ModelGone Problem = "model_gone"
	// NoWebSearch says that the account has no web search. Whales work all the
	// same.
	NoWebSearch Problem = "no_web_search"
	// SkillMissing says that a whale does not have skills that are installed,
	// by name. ConnectorMissing is the same for connectors. Whales work
	// all the same.
	SkillMissing     Problem = "skill_missing"
	ConnectorMissing Problem = "connector_missing"
	// TooLong is an answer cut off at the length limit. It is told in the
	// conversation and is no matter of Health.
	TooLong Problem = "too_long"
	// NoPictures is a message that did not go out because the model of the whale
	// takes no pictures. Like TooLong it is told in the conversation.
	NoPictures Problem = "no_pictures"
	// InboxStuck and WakeStuck are faults of the app, and TryAgain goes on with
	// what is stuck. InboxStuck is something that came in to wake a whale and
	// that nothing took for untaken. WakeStuck is for a whale that owes a turn
	// for what came in since unexplained, for no reason it can name, see Door.
	InboxStuck Problem = "inbox_stuck"
	WakeStuck  Problem = "wake_stuck"
)

// urgency orders problems, the one to solve first at the front.
var urgency = []Problem{
	NotInstalled, NotFound, UnknownVersion, LogUploaded, Broken, SignedOut, OutOfCredit, Offline, RateLimited, ServerError, WhaleBroken, ModelGone, NoMemory, NoKit, ModelError, InboxStuck, WakeStuck, ConnectorMissing, SkillMissing, NoWebSearch,
}

// without is the problem of a whale that a set of our tools is not connected for.
// Either one keeps it from being talked to.
var without = map[tools.Set]Problem{tools.Standing: NoMemory, tools.OnDemand: NoKit}

// toolless says that a whale is not talked to because our tools are missing.
func (h *health) toolless(whaleID int64) bool {
	return h.has(NoMemory, whaleID) || h.has(NoKit, whaleID)
}

// webSearch is the tool that some accounts do not have.
const webSearch = "web_search"

// HealthItem is a problem there is now.
type HealthItem struct {
	Problem Problem
	WhaleID int64 // 0 when it concerns all of them
	Detail  string
	Since   time.Time
}

type healthKey struct {
	problem Problem
	whale   int64
}

type health struct {
	e     *Engine
	mu    sync.Mutex
	items map[healthKey]HealthItem
}

func (h *health) report(p Problem, whaleID int64, detail string) {
	h.mu.Lock()
	key := healthKey{p, whaleID}
	old, had := h.items[key]
	if !had {
		old.Since = h.e.now()
	}
	h.items[key] = HealthItem{Problem: p, WhaleID: whaleID, Detail: detail, Since: old.Since}
	h.mu.Unlock()
	if !had || old.Detail != detail {
		h.e.events.emit(Event{Kind: HealthChanged})
	}
}

func (h *health) clear(whaleID int64, ps ...Problem) {
	h.mu.Lock()
	n := len(h.items)
	for _, p := range ps {
		delete(h.items, healthKey{p, whaleID})
	}
	changed := len(h.items) != n
	h.mu.Unlock()
	if changed {
		h.e.events.emit(Event{Kind: HealthChanged})
	}
}

// Health lists the problems there are now, the one to solve first at the front.
func (e *Engine) Health() []HealthItem {
	e.health.mu.Lock()
	defer e.health.mu.Unlock()
	out := make([]HealthItem, 0, len(e.health.items))
	for _, i := range e.health.items {
		out = append(out, i)
	}
	slices.SortFunc(out, func(a, b HealthItem) int {
		if d := slices.Index(urgency, a.Problem) - slices.Index(urgency, b.Problem); d != 0 {
			return d
		}
		return int(a.WhaleID - b.WhaleID)
	})
	return out
}

// TryAgain is for when the user has dealt with a problem, or hopes that it has
// passed. Trouble with dsh itself starts it again, once no whale is at work.
// Trouble on the way to the model lets the whales whose turn it cut off go on.
func (e *Engine) TryAgain(_ context.Context, p Problem) error {
	for _, i := range e.Health() {
		if i.Problem == p {
			e.health.clear(i.WhaleID, p)
			if c := e.of(who{whale: i.WhaleID}); p == WakeStuck && c != nil {
				c.post(c.rang)
			}
		}
	}
	switch p {
	case InboxStuck:
		e.kickInbox()
	case WakeStuck:
	case SkillMissing:
		e.skillsChanged()
	case ConnectorMissing:
		e.spawn(e.tryMissing)
	case ModelGone:
		e.RefreshModels()
	case Offline, OutOfCredit, ModelError, RateLimited, ServerError, NoWebSearch:
	default:
		e.keeper.retry()
	}
	for _, c := range e.everyone() {
		c.post(func() { c.pickUp(p) })
	}
	return nil
}
