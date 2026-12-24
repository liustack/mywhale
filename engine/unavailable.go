package engine

import (
	"context"

	"github.com/liustack/mywhale/tools"
)

// notYet answers for the tools that nothing stands behind yet. Whoever builds
// one gives backend its method, which hides the one here.
type notYet struct{}

const (
	noTasks    = tools.Refusal("Long tasks are not available yet. Do the work here in the chat, one step at a time.")
	noRoutines = tools.Refusal("Routines are not available yet. Tell the user that you cannot do things on a schedule for now.")
	noPod      = tools.Refusal("Working with other whales is not available yet. Do it yourself, or tell the user which whale to ask.")
	noDelivery = tools.Refusal("Handing over files is not available yet. Tell the user the full path of each file.")
	noFolders  = tools.Refusal("Asking for a folder is not available yet. Ask the user to add the folder in your settings.")
)

func (notYet) StartTask(context.Context, tools.Caller, tools.NewTask) (tools.Task, error) {
	return tools.Task{}, noTasks
}
func (notYet) ListTasks(context.Context, tools.Caller) ([]tools.Task, error) { return nil, noTasks }
func (notYet) ReportProgress(context.Context, tools.Caller, string) error    { return noTasks }
func (notYet) FinishTask(context.Context, tools.Caller, tools.TaskFinish) (tools.Task, error) {
	return tools.Task{}, noTasks
}

func (notYet) CreateRoutine(context.Context, tools.Caller, tools.RoutineSpec) (tools.Routine, error) {
	return tools.Routine{}, noRoutines
}
func (notYet) ListRoutines(context.Context, tools.Caller) ([]tools.Routine, error) {
	return nil, noRoutines
}
func (notYet) UpdateRoutine(context.Context, tools.Caller, tools.RoutineChange) (tools.Routine, error) {
	return tools.Routine{}, noRoutines
}
func (notYet) DeleteRoutine(context.Context, tools.Caller, int64) error { return noRoutines }
func (notYet) RunRoutine(context.Context, tools.Caller, int64) error    { return noRoutines }

func (notYet) ListWhales(context.Context, tools.Caller) ([]tools.Whale, error) { return nil, noPod }
func (notYet) AskWhale(context.Context, tools.Caller, tools.Ask) error         { return noPod }
func (notYet) ProposeWhale(context.Context, tools.Caller, tools.Proposal) error {
	return noPod
}

func (notYet) Present(context.Context, tools.Caller, tools.Delivery) error { return noDelivery }
func (notYet) RequestFolder(context.Context, tools.Caller, tools.FolderRequest) error {
	return noFolders
}
