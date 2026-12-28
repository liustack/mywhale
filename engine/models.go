package engine

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/liustack/mywhale/whale"
)

// ModelChoice is a model and how much it may think. The zero one leaves it to
// whoever is asked next: a whale to the choice for all, and that to the default.
type ModelChoice = whale.Model

// Model is one the account may use.
type Model struct {
	ID   string `json:"id"`
	Name string `json:"name"` // as DeepSeek writes it
	// Efforts are how much it may think, from the least to the most, none when
	// there is no choice. DefaultEffort is the one it has when nobody picks.
	Efforts       []Effort `json:"efforts,omitempty"`
	DefaultEffort string   `json:"default_effort,omitempty"`
}

// Effort is one of Model.Efforts.
type Effort struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ModelList is what there is to choose from.
type ModelList struct {
	Models []Model `json:"models"`
	// Default is the model of a whale nobody chose one for.
	Default string `json:"default"`
}

// Models are the models and what the user chose for all whales.
type Models struct {
	ModelList
	Choice ModelChoice
}

var (
	// ErrNoModel says that the account cannot use the model it is asked for, or
	// not with this effort.
	ErrNoModel = errors.New("engine: the account does not have this model")
	// ErrNoPictures refuses a message with pictures: the model takes none.
	ErrNoPictures = errors.New("engine: the model takes no pictures")
)

const (
	settingModel  = "model"  // the choice for all
	settingModels = "models" // the ModelList dsh last gave
)

// Models gives the models dsh last told of, also when it does not run, and the
// choice for all whales. There are none before dsh came up for the first time.
func (e *Engine) Models(ctx context.Context) (Models, error) {
	var m Models
	err := errors.Join(e.store.setting(ctx, settingModels, &m.ModelList), e.store.setting(ctx, settingModel, &m.Choice))
	return m, err
}

// RefreshModels asks dsh what there is now, beside the caller. ModelsChanged
// follows when that is news. The list on record stays when dsh cannot tell.
func (e *Engine) RefreshModels() { e.spawn(e.refreshModels) }

func (e *Engine) refreshModels() {
	ctx, cancel := e.timeout(e.cfg.SendTimeout)
	defer cancel()
	now, err := e.cfg.Harness.Models(ctx)
	if errors.Is(err, ErrGone) {
		return // it is asked again once dsh is up
	}
	if err == nil && len(now.Models) == 0 {
		err = errors.New("dsh has none")
	}
	var had ModelList
	if err == nil {
		err = e.store.setting(e.ctx, settingModels, &had)
	}
	if err == nil && !reflect.DeepEqual(had, now) {
		if err = e.store.set(e.ctx, settingModels, now); err == nil {
			e.events.emit(Event{Kind: ModelsChanged})
		}
	}
	if err != nil && e.ctx.Err() == nil {
		e.log(fmt.Errorf("engine: models: %w", err))
	}
}

// SetModel chooses the model of every whale that has none of its own. It is in
// force like the one of UpdateWhale. The default model with its default effort is
// no choice: such whales go along when the default changes.
func (e *Engine) SetModel(ctx context.Context, to ModelChoice) error {
	if !to.Valid() {
		return whale.ErrBadModel
	}
	now, err := e.Models(ctx)
	if err != nil {
		return err
	}
	if to == (ModelChoice{ID: now.Default}) {
		to = ModelChoice{}
	}
	if err := e.store.set(ctx, settingModel, to); err != nil {
		return err
	}
	e.events.emit(Event{Kind: ModelsChanged})
	all, err := e.whales.Whales(ctx, true)
	for _, w := range all {
		if w.Model == (ModelChoice{}) {
			e.modelChanged(w.ID)
		}
	}
	return err
}

// modelChanged hands a whale its new model as soon as it is at rest. One that a
// model it could not have cut off goes on.
func (e *Engine) modelChanged(whaleID int64) {
	stuck := e.health.has(ModelGone, whaleID)
	e.health.clear(whaleID, ModelGone)
	for _, c := range e.everyone() {
		if c.whale == whaleID {
			c.post(func() {
				if stuck {
					c.pickUp(ModelGone)
					return
				}
				c.next()
			})
		}
	}
}

// modelOf is the choice that counts for a whale.
func (e *Engine) modelOf(ctx context.Context, whaleID int64) (ModelChoice, error) {
	w, err := e.whales.Whale(ctx, whaleID)
	if err != nil || w.Model != (ModelChoice{}) {
		return w.Model, err
	}
	var all ModelChoice
	return all, e.store.setting(ctx, settingModel, &all)
}
