// Package dsh runs one DeepSeek Harness process ("dsh web") for all whales and
// talks to it over its local HTTP and WebSocket interface. It uses the official
// entry and configuration only, no plugin.
//
// # Starting
//
//	client, err := dsh.Start(ctx, dsh.Config{...})
//	session, err := client.NewSession(ctx, dsh.SessionOptions{Whale: "xiaolan"})
//	id, err := session.Send(ctx, dsh.Prompt{Text: "..."})
//	for {
//		event, err := session.Next(ctx)
//		...
//	}
//
// Start writes a configuration patch and runs dsh with a data directory of our
// own. The login stays in the file of DeepSeek Harness desktop: the patch names
// its path, this package never opens it. On macOS a small watchdog process kills
// dsh and its commands when we die without saying goodbye.
//
// After a crash Next returns a *CrashError. Start again with the same Config and
// pass each session to OpenSession, with the last Seq that was handled, or
// FromNow. A turn that was cut off ends as Interrupted and is not resumed.
//
// # The self-check
//
// dsh drops what it cannot use and says little about it. These are errors for
// the whole process, because every whale shares what is wrong:
//
//   - an unknown version, which might ignore that uploads are off
//   - a part that did not load, seen only in standard error
//   - a preset that is missing or not ours: the patch did not take effect
//   - no login, or an expired one
//   - an uploaded session log
//   - a message that cannot be read, or a gap in a session's log
//
// These stop one whale, see Client.WhaleErr. Its commands are ended, the others
// go on:
//
//   - one of our two tool servers, ToolServer and Kit, cannot be reached at the
//     start
//   - the model was shown a tool too many or too few
//
// The tools of Whale.Kit are only shown once the model has loaded them, so no one
// misses them. What loads them has to be there. The same goes for a connector whose
// row loads its tools on demand.
//
// A connector that is missing stops nobody and arrives as ConnectorsChecked. A
// tool in Whale.Optional may be missing too, see ToolsChecked.
//
// The tools, the connectors and the uploads can only be checked once the model
// is called, so a good Start says nothing about them yet.
//
// # Events
//
// A turn is TurnStarted, any number of steps, TurnEnded. In a step come
// TextDelta and ReasoningDelta, then AssistantMessage, which replaces them,
// UsageReported, and ToolStarted and ToolFinished for each call. ToolDrafted tells
// of a call that is still being written. DraftDiscarded takes deltas back. PromptTaken says that the model now reads a prompt, also in
// the middle of a turn. ApprovalRequested and QuestionAsked hold the turn until
// they are answered or RequestWithdrawn. BackgroundStarted and BackgroundEnded,
// CompactionStarted and CompactionEnded, Retrying, ApprovalDecided and
// ConnectorsChecked can come at any time.
//
// # Known traps
//
//   - A prompt still unread when a turn fails or is stopped stays in dsh. The
//     next Send takes it along. StopOptions.DropQueue and Withdraw remove it, and
//     then dsh never takes its request id again: ErrPromptWithdrawn.
//   - A prompt sent with Steer after the last step does not start a turn. The
//     same turn goes on for one more step.
//   - A command that ends in the background makes dsh start a turn by itself.
//   - Stopped and failed model calls report no usage. Neither do failed
//     compactions.
//   - A command that leaves its process group, say with setsid, escapes Stop.
//   - dsh has one list of extra writable folders per process, which would count
//     for every whale. It is left empty: a session writes where it works.
//   - A session keeps the persona it began with until dsh restarts.
//   - A tool server that was away at the start stays away until dsh restarts.
//   - One connector that takes the call and stays silent holds up the start of
//     all whales, up to its startupTimeoutMs.
//   - DeepSeek decides whether an account gets web_search. A whale that lists it
//     and does not get it stops with a *ToolsError, unless it is in Optional.
//   - An approval lifts the sandbox for one call. Approving a write to a whale's
//     Home lets it change its own briefing. The temporary directory is always
//     writable.
//   - A whale can put a file named like its briefing into its work directory, and
//     dsh reads it as well.
//   - When a login has expired, dsh removes the account from the login file
//     itself. The user then has to sign in to the desktop app again.
//
// Package dshtest is a stand-in for tests, made from recordings of the real
// thing. "make test-dsh" runs the tests against the installed dsh. Do that
// before adding a version to supportedVersions.
package dsh
