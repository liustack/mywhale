package putback

import (
	"context"
	"testing"
)

// InCloud has a file pass for one that only the cloud has.
func InCloud(t *testing.T, name string) {
	was := inCloud
	inCloud = func(path string, _ entry) bool { return path == name }
	t.Cleanup(func() { inCloud = was })
}

// CloneFails has every clone fail with an error.
func CloneFails(t *testing.T, err error) {
	was := cloneOne
	cloneOne = func(string, string) error { return err }
	t.Cleanup(func() { cloneOne = was })
}

// PowerCut trades the files of a round and ends before that is on record.
func (s *Store) PowerCut(ctx context.Context, taskID int64, round int) error {
	sittings, err := s.kept(ctx, taskID, round)
	if err != nil {
		return err
	}
	for _, t := range sittings {
		all, err := s.changes(ctx, t.id)
		if err != nil {
			return err
		}
		if err := s.trading(ctx, t.id); err != nil {
			return err
		}
		for i := range all {
			s.forth(ctx, t, &all[i], false)
		}
	}
	return nil
}

// HalfSettled finds out what changed and ends before the originals have moved.
func (s *Store) HalfSettled(ctx context.Context, taskID int64) error {
	t, err := s.open(ctx, taskID)
	if err != nil {
		return err
	}
	b, err := readBefore(s.home(t.id) + "/" + beforeName)
	if err != nil {
		return err
	}
	found, err := s.compare(ctx, t, b)
	if err != nil {
		return err
	}
	return s.record(ctx, t, b, found)
}
