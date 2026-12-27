// Package putback keeps what a thread changes in a folder of the user, and puts
// it back as it was.
//
// Before a round begins, the whole folder is cloned: on APFS that is one call,
// takes no room for the content, and has the files that git ignores in it. Once
// the round ends, the folder is compared with the clone. What the round changed or
// took away moves out of the clone to be kept, and the rest of the clone goes.
//
// Putting back trades places: the original goes to where it was, and what stood
// there goes to where the original was kept. So nothing is ever thrown away by it,
// and undoing it is the same trade once more.
package putback

import (
	"errors"
	"time"
)

// Kind is what a round did to a file.
type Kind string

const (
	Changed Kind = "changed"
	Made    Kind = "made"
	Gone    Kind = "gone"
)

// Why is why something was not kept or not put back.
type Why string

const (
	// Of a whole round that was not kept.
	WhyOtherDisk Why = "other_disk" // the folder is not on the disk of the originals
	WhyTooMuch   Why = "too_much"   // it holds more than is gone through in time
	WhyNoRoom    Why = "no_room"    // the disk is full
	// Of a round or of one file.
	WhyUnread Why = "unread" // it may not be read
	WhyCloud  Why = "cloud"  // only the cloud had it, and it was not fetched for this
	// Of a file that was left alone.
	WhySince Why = "since"  // it changed after the round, and that was not agreed to
	WhyTaken Why = "taken"  // something else is in the way of it now
	WhyError Why = "failed" // the system refused, see Left.Detail
)

var (
	// ErrNothing says that nothing is kept of a round.
	ErrNothing = errors.New("putback: nothing is kept of this round")
	// ErrFolderGone says that the folder is not where it was. What is kept stays.
	ErrFolderGone = errors.New("putback: the folder is gone")
	// ErrOpen says that what the round changed is not known yet.
	ErrOpen = errors.New("putback: the round has not ended")
)

// Round is what is known of one round of a thread.
type Round struct {
	Number int
	Root   string
	Files  int // that it changed, made or took away
	Back   int // of those, the ones that are back as they were
	// Open says that it is not known yet what changed.
	Open bool
	// Why is set when the originals were not kept.
	Why Why
	// Expired says that they were kept and have been cleared away.
	Expired bool
	// Commits says that git recorded commits meanwhile, which stay.
	Commits bool
	Bytes   int64     // of the originals
	Ended   time.Time // zero while Open
}

// Change is one file a round changed, or a whole folder it made or took away.
type Change struct {
	Path   string // in the folder
	Kind   Kind
	Folder bool
	Files  int // 1 for a file
	Bytes  int64
	// Since says that it changed again after the round, or may have.
	Since bool
	// Why is set when the original was not kept, so it cannot be put back.
	Why Why
}

// Left is what was not put back.
type Left struct {
	Path   string
	Files  int
	Why    Why
	Detail string // what the system said, of WhyError
}

// Done is what came of putting back, or of undoing that.
type Done struct {
	Files int
	Left  []Left
}
