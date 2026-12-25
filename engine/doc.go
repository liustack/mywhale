// Package engine runs the whales. It is the only thing the interface calls,
// and the only package that knows all the business packages.
//
// Each whale has one goroutine (conversation) that does everything to its
// chat in turn, so little has to be locked and whales never wait for each
// other. One more goroutine (keeper) owns the dsh process: it starts it, picks
// it up when it falls over, and restarts it for a new setup once every whale
// is at rest. dsh itself is behind the interface Harness.
//
// So has each thread under a message of a chat. Its dsh session begins as a copy
// of that of the chat where the last turn before the message ended (markTurn),
// or as a new one that is told what was said. What is said in it stays in it,
// and only memories are shared.
//
// Each long task has a goroutine of the same kind, with a dsh session of its
// own. It may never wait for the chat it belongs to, which may be waiting for
// it: it posts there what is to be done. Routines are begun by one more
// (schedule), which may wait for a chat but not the other way round, and
// notifications are gathered by the last (notifications), which nobody waits
// for.
//
// What must survive a crash is in the business packages, plus a few tables of
// our own for what has no other home (see store.go). Memory holds only what is
// under way. Killed at any moment, Start brings the records back to something
// that can be told to the user. Nothing is let in before Start is done.
//
// Every dsh session is registered in sessions with its whale and its task or
// thread. Signals
// and calls of our own tools are routed by session, never by what the model
// says of itself. openItems is what a new session is told of work under way.
//
// A message counts as told only once dsh says that the whale has read it. One
// that dsh threw away is failed again, for the user to send once more.
//
// Every step is entered in spend with its bill, or with a guess when dsh has
// none, and the limits are looked at after each.
package engine
