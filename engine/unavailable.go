package engine

import (
	"context"

	"github.com/liustack/mywhale/tools"
)

// notYet answers for the tools that nothing stands behind yet. Whoever builds
// one gives backend its method, which hides the one here.
type notYet struct{}

const (
	noPod      = tools.Refusal("Working with other whales is not available yet. Do it yourself, or tell the user which whale to ask.")
	noDelivery = tools.Refusal("Handing over files is not available yet. Tell the user the full path of each file.")
	noFolders  = tools.Refusal("Asking for a folder is not available yet. Ask the user to add the folder in your settings.")
)

func (notYet) ListWhales(context.Context, tools.Caller) ([]tools.Whale, error) { return nil, noPod }
func (notYet) AskWhale(context.Context, tools.Caller, tools.Ask) error         { return noPod }
func (notYet) ProposeWhale(context.Context, tools.Caller, tools.Proposal) error {
	return noPod
}

func (notYet) Present(context.Context, tools.Caller, tools.Delivery) error { return noDelivery }
func (notYet) RequestFolder(context.Context, tools.Caller, tools.FolderRequest) error {
	return noFolders
}
