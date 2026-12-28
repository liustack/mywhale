package whale

import (
	"errors"

	"github.com/liustack/mywhale/db"
)

// ErrBadModel refuses an effort of no model.
var ErrBadModel = errors.New("whale: an effort needs the model it is of")

var modelMigration = db.Migration{ID: "whale/0020-model", Stmts: []string{
	`ALTER TABLE whales ADD COLUMN model TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE whales ADD COLUMN effort TEXT NOT NULL DEFAULT ''`,
}}

// Model is the model to work with and how much it may think, as DeepSeek names
// them. Without an Effort it is the default one of the model. The zero Model is
// no choice.
type Model struct {
	ID     string `json:"id"`
	Effort string `json:"effort,omitempty"`
}

// Valid says whether it is a choice or none, and nothing in between.
func (m Model) Valid() bool { return m.ID != "" || m.Effort == "" }
