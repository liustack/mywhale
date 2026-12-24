package engine

import "context"

// Until approvals are built, nothing that needs one is allowed.

type ask struct{}

const askQuestion AskKind = "question"

func (c *conversation) approvalAsked(_ *turn, w ApprovalAsked) {
	c.e.spawn(func() { c.check(c.e.cfg.Harness.Decide(c.e.ctx, w.AskID, false)) })
}

func (c *conversation) questionAsked(_ *turn, w QuestionAsked) {
	c.e.spawn(func() { c.check(c.e.cfg.Harness.Answer(c.e.ctx, w.AskID, nil)) })
}

func (c *conversation) cancelAsks() {}
func (c *conversation) expireAsks() {}

func (e *Engine) Waiting(context.Context) ([]Ask, error) { return nil, nil }
