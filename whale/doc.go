// Package whale keeps the whales, the one conversation each of them has,
// the dsh sessions underneath, the unsent drafts, and the search over what
// was said.
//
// Under the card of a long task or of a run of a routine is its log: messages
// whose ThreadID is the number of the card. Nothing that shows the main
// conversation counts them.
//
// Other business packages point at whales and messages by their numbers, so
// a number is never used twice.
package whale
