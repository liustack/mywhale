// Package skill reads the skills installed on this computer, in the folder all
// agents share, and keeps the copy of them that dsh reads. It finds the skills a
// folder of the user brings along too.
//
// A skill on disk follows the open Agent Skills format: a folder with the name
// of the skill, SKILL.md in it, and any other files next to that.
//
// The package does not talk to dsh and does not choose where the copy goes: the
// engine hands in the folder.
package skill

import "errors"

// ErrForeign refuses to write over what somebody else put in the copy.
var ErrForeign = errors.New("skill: the folder holds something of this name that is not ours")
