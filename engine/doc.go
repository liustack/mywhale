// Package engine runs the whales. It is the only thing the interface calls,
// and the only package that knows all the business packages.
//
// Each whale has one goroutine (conversation) that does everything to its
// chat in turn, so nothing has to be locked and whales never wait for each
// other. One more goroutine (keeper) owns the dsh process: it starts it, picks
// it up when it falls over, and restarts it for a new setup once every whale
// is at rest. dsh itself is behind the interface Harness.
//
// What must survive a crash is in the business packages, plus three small
// tables of our own for what has no other home (see store.go). Memory holds
// only what is under way. Killed at any moment, Start brings the records back
// to something that can be told to the user.
//
// Room for long tasks: every dsh session is registered in sessions with its
// whale and task, signals are routed by session, and Backend answers for tasks
// from unavailable.go until they exist. openItems is where work under way joins
// what a new session is told.
package engine
