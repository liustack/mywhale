package engine

import "context"

// talk gives the conversation of a whale that a message is in: its chat, or the
// thread under a message of it.
func (e *Engine) talk(_ context.Context, whaleID, thread int64) (*conversation, error) {
	return e.conversation(whaleID)
}
