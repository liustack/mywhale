// Package whale keeps the whales, the one conversation each of them has,
// the dsh sessions underneath, the unsent drafts, and the search over what
// was said.
//
// A message of the main conversation can carry a thread: messages whose
// ThreadID is its number. A thread has its own dsh session and its own read
// mark, and nothing that shows the main conversation counts it.
//
// Other business packages point at whales and messages by their numbers, so
// a number is never used twice.
package whale
