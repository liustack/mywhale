package engine

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/liustack/mywhale/approval"
)

// Offer is what the user can settle on a notification itself, without opening
// the application.
type Offer string

const (
	// OfferNone leaves it to the card.
	OfferNone Offer = ""
	// OfferAnswers lets them pick one of the Choices of the question.
	OfferAnswers Offer = "answers"
	// OfferDecision lets them approve the request or turn it down.
	OfferDecision Offer = "decision"
)

// maxPicks is how many choices there is room for. With more, none is offered:
// leaving some out would tell the user that there are no others.
const maxPicks = 3

// PressKind says which sort of button it was.
type PressKind string

const (
	PressAnswer  PressKind = "answer"
	PressApprove PressKind = "approve"
	PressDeny    PressKind = "deny"
	PressReply   PressKind = "reply" // it opened a field, and they sent what they typed
)

// Press is a button of a notification that the user clicked. It may be days old,
// and of an earlier run of the application.
type Press struct {
	Do  PressKind
	Ask int64
	// At is when the request was made, as Ask.At. Together with the number it
	// tells one request from any other, as numbers are used again.
	At time.Time
	// Choice is which of Ask.Choices, for PressAnswer.
	Choice int
	// Text is what they typed, for PressReply.
	Text string
}

var (
	// ErrAskOver refuses a press for something nobody waits for any more.
	ErrAskOver = errors.New("engine: nobody waits for this any more")
	// ErrLookFirst refuses a press for what is only decided on its card.
	ErrLookFirst = errors.New("engine: this is only decided on its card")
)

// Press does what a button of a notification says. It counts like the same
// answer on the card. Everything is checked again, as of now: a press never
// decides what is not offered, never decides anything twice, and never brings
// back what has lapsed.
func (e *Engine) Press(ctx context.Context, p Press) error {
	object := func(r approval.Request) error { return e.objects(r, p) }
	r, err := e.approvals.Get(ctx, p.Ask)
	if errors.Is(err, approval.ErrNotFound) {
		return ErrAskOver
	}
	if err != nil {
		return err
	}
	if err := object(r); err != nil { // before a task is looked up for it
		return err
	}
	switch p.Do {
	case PressAnswer:
		return e.answer(ctx, p.Ask, object, r.Choices[p.Choice])
	case PressReply:
		return e.answer(ctx, p.Ask, object, p.Text)
	case PressApprove:
		return e.approve(ctx, p.Ask, object)
	default:
		return e.deny(ctx, p.Ask, object)
	}
}

// Unanswered says whether the question that a PressReply is for can still be answered
// with its words. When they did not count, as on a locked screen, they are kept
// for its card. An approval never takes words, so it is false for one.
func (e *Engine) Unanswered(ctx context.Context, p Press) (bool, error) {
	if p.Do != PressReply {
		return false, nil
	}
	r, err := e.approvals.Get(ctx, p.Ask)
	if errors.Is(err, approval.ErrNotFound) {
		return false, nil
	}
	return err == nil && e.objects(r, p) == nil, err
}

// objects says why a request is not decided by a press, nil when it is.
func (e *Engine) objects(r approval.Request, p Press) error {
	switch {
	case !r.CreatedAt.Equal(p.At):
		return ErrAskOver // another one of the same number
	case r.Status == approval.Allowed, r.Status == approval.Denied:
		return approval.ErrDecided
	case r.Status != approval.Pending:
		return ErrAskOver
	}
	offer := e.offer(r)
	switch p.Do {
	case PressAnswer:
		if offer == OfferAnswers && p.Choice >= 0 && p.Choice < len(r.Choices) {
			return nil
		}
	case PressReply:
		if takesWords(r) {
			return nil
		}
	case PressApprove, PressDeny:
		if offer == OfferDecision {
			return nil
		}
	}
	return ErrLookFirst
}

// takesWords says whether a request can be answered in words of the user's own.
// Every question of a whale can. An approval cannot, and neither can whether a
// whale may use an application, which is an approval that dsh asks as a question.
func takesWords(r approval.Request) bool { return r.Kind == askQuestion && r.Tool == questionTool }

// offer says what of a request can be settled on a notification.
//
// The list is of what is known to leave nothing behind that cannot be taken
// back. Whatever is not on it has no button, not even one to turn it down:
// commands and tools of connectors, the browser among them, of which nobody can
// tell; what deletes or
// overwrites; an application the whale would operate, as nothing is asked in
// there any more; and requests that set something going, such as a folder.
func (e *Engine) offer(r approval.Request) Offer {
	switch {
	case r.Kind == askQuestion && r.Tool == questionTool:
		if a, err := viewAsk(r); err != nil || a.Multi || a.App != "" {
			return OfferNone
		}
		if n := len(r.Choices); n == 0 || n > maxPicks {
			return OfferNone
		}
		for i, c := range r.Choices {
			if oneLine(c) == "" || slices.Contains(r.Choices[:i], c) {
				return OfferNone
			}
		}
		return OfferAnswers
	case r.Kind != askApproval || !r.Loss.None():
		return OfferNone
	case r.Standing:
		if r.Tool == AskNewWhale { // it does nothing before the user speaks to it, and can be deleted
			return OfferDecision
		}
		return OfferNone
	}
	if path, ok := approval.Document(r.Tool, argsOf(r)); ok && isNew(path) {
		return OfferDecision
	}
	return OfferNone
}

// isNew says that a document would be a new one in a folder of the user, so that
// deleting it is all it takes to be rid of it.
func isNew(path string) bool {
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	if home, err = realFolder(home); err != nil {
		return false
	}
	dir, err := realFolder(filepath.Dir(path)) // a link may lead anywhere
	if err != nil || !within(dir, home) {
		return false
	}
	if rel, err := filepath.Rel(home, dir); err != nil || rel != "." && !approval.Plain(rel) {
		return false
	}
	_, err = os.Lstat(filepath.Join(dir, filepath.Base(path)))
	return errors.Is(err, fs.ErrNotExist)
}
