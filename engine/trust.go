package engine

import (
	"context"
	"errors"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/connector"
)

// ErrNotTrustable is for TrustTool when the card is not about a tool that may be
// let go from it, see Ask.Trustable.
var ErrNotTrustable = errors.New("engine: this tool is asked about each time")

// TrustTool approves the call a card is about, and has the tool used without
// asking from then on, for all whales, as the connectors window would. It is
// only for a tool that Ask.Trustable says may be.
func (e *Engine) TrustTool(ctx context.Context, id int64) error {
	r, err := e.approvals.Get(ctx, id)
	if err != nil {
		return err
	}
	if r.Status != approval.Pending {
		return approval.ErrDecided
	}
	c, tool, ok, err := e.trustable(ctx, r)
	switch {
	case err != nil:
		return err
	case !ok:
		return ErrNotTrustable
	}
	if err := e.SetConnectorTool(ctx, c.ID, tool, ToolDirect); err != nil {
		return err
	}
	return e.Approve(ctx, id)
}

// trustable finds the tool a pending card is about, and says whether it may be
// let go from the card: a tool of a connector the user added, not one of ours,
// that its server says Keeps, and that is asked about. Delete and send are not
// among them, nor is anything the server says nothing about.
func (e *Engine) trustable(ctx context.Context, r approval.Request) (c connector.Connector, tool string, ok bool, err error) {
	if r.Kind != approval.KindApproval || r.Status != approval.Pending || r.Standing || !viaConnector(r.Tool) {
		return c, "", false, nil
	}
	all, err := e.connectors.List(ctx)
	if err != nil {
		return c, "", false, err
	}
	for _, c := range all {
		if c.Builtin != "" || c.Off {
			continue
		}
		for _, t := range c.Tools {
			if connector.ToolName(c.Name, t.Name) == r.Tool {
				return c, t.Name, t.Keeps && !t.ReadOnly && t.Tier == ToolAsk, nil
			}
		}
	}
	return c, "", false, nil
}

// trusts fills in Ask.Trustable.
func (e *Engine) trusts(ctx context.Context, a *Ask, r approval.Request) error {
	_, _, ok, err := e.trustable(ctx, r)
	a.Trustable = ok
	return err
}
