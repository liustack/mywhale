package dsh

import (
	"context"
	"errors"
)

// Model is one the account may use, in the words of DeepSeek.
type Model struct {
	ID   string // stays, while Name goes with the version behind it
	Name string
	// Efforts are how much it may think, from the least to the most. A model
	// without a choice has none.
	Efforts []Effort
	// DefaultEffort is the one it has when nobody picks.
	DefaultEffort string
}

// Effort is one reasoning effort of a Model.
type Effort struct{ ID, Name string }

// ErrModelUnavailable means that the account cannot use a model, or not with this
// effort: it is gone, or takes a newer dsh.
var ErrModelUnavailable = errors.New("the model is not available")

// ErrNoPictures means that the model of the session does not take pictures, and
// that dsh did not take the prompt that has some.
var ErrNoPictures = errors.New("the model of the session takes no pictures")

// Models lists what the account offers. dsh asks DeepSeek for it and again every
// ten minutes. While it cannot, it gives the last list, or else its own.
func (c *Client) Models(ctx context.Context) ([]Model, error) {
	var catalog struct {
		Groups []struct {
			ID     string `json:"id"`
			Models []struct {
				ID        string `json:"id"`
				Name      string `json:"name"`
				Reasoning struct {
					Efforts []struct {
						ID   string `json:"id"`
						Name string `json:"name"`
					} `json:"efforts"`
					DefaultEffort string `json:"defaultEffort"`
				} `json:"reasoning"`
			} `json:"models"`
		} `json:"groups"`
		Failures []struct {
			ID      string `json:"id"`
			Message string `json:"message"`
		} `json:"failures"`
	}
	if err := c.callSafe(ctx, "models/catalog", obj{}, &catalog); err != nil {
		return nil, err
	}
	for _, f := range catalog.Failures {
		if f.ID == Provider {
			return nil, &RemoteError{Method: "models/catalog", Code: "failure", Message: f.Message}
		}
	}
	var out []Model
	for _, g := range catalog.Groups {
		if g.ID != Provider {
			continue
		}
		for _, m := range g.Models {
			model := Model{ID: m.ID, Name: m.Name, DefaultEffort: m.Reasoning.DefaultEffort}
			for _, e := range m.Reasoning.Efforts {
				model.Efforts = append(model.Efforts, Effort{ID: e.ID, Name: e.Name})
			}
			out = append(out, model)
		}
	}
	return out, nil
}

// SetModel has the session go on with another model from its next step. A session
// keeps what it was given, also in the next process, and a new one begins with
// Config.Model. Without an effort it is the default one of the model.
//
// ErrModelUnavailable says that nothing changed.
func (s *Session) SetModel(ctx context.Context, model, effort string) error {
	ctx, cancel := context.WithTimeout(ctx, activateLimit)
	defer cancel()
	want := obj{"sessionId": s.id, "provider": Provider, "model": model}
	if effort != "" {
		want["reasoningEffort"] = effort
	}
	var got struct {
		Selected struct {
			Model           string `json:"model"`
			ReasoningEffort string `json:"reasoningEffort"`
		} `json:"selected"`
	}
	err := s.c.callSafe(ctx, "session/selectModel", request1(want), &got)
	var refused *RemoteError
	if errors.As(err, &refused) && refused.Code == "session/model-unavailable" {
		return errors.Join(ErrModelUnavailable, err)
	}
	if err == nil && (got.Selected.Model != model || got.Selected.ReasoningEffort != effort) {
		return &ProtocolError{Problem: "model is " + got.Selected.Model + " " + got.Selected.ReasoningEffort + " after setting " + model + " " + effort}
	}
	return err
}
