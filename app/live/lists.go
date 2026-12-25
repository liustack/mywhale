package live

import (
	"errors"
	"reflect"
	"slices"

	"github.com/liustack/mywhale/whale"
)

// lists 是按鲸鱼分的一种列表。界面看过的那几头才留着，变了才重读。
type lists[T any] struct {
	signal
	l    *Live
	key  string        // 报错时认得出是同一份，见 Live.check
	what func() string // 读不出来时说读的是什么
	read func(whaleID int64) ([]T, error)
	got  map[int64][]T // 归 l.mu
}

func newLists[T any](l *Live, key string, what func() string, read func(whaleID int64) ([]T, error)) lists[T] {
	return lists[T]{l: l, key: key, what: what, read: read, got: map[int64][]T{}}
}

func (s *lists[T]) kept(whaleID int64) ([]T, bool) {
	s.l.mu.Lock()
	defer s.l.mu.Unlock()
	all, ok := s.got[whaleID]
	return slices.Clone(all), ok
}

// of 给一头鲸鱼的，头一次问才去读。
func (s *lists[T]) of(whaleID int64) []T {
	if all, ok := s.kept(whaleID); ok {
		return all
	}
	s.l.turn.Lock()
	defer s.l.turn.Unlock()
	s.l.check(s.key, s.load(whaleID))
	all, _ := s.kept(whaleID)
	return all
}

// load 读一头鲸鱼的，变了就说。拿着 turn 叫。
func (s *lists[T]) load(whaleID int64) error {
	now, err := s.read(whaleID)
	if err != nil {
		return reading(s.what, err)
	}
	was, had := s.kept(whaleID)
	s.l.mu.Lock()
	s.got[whaleID] = now
	s.l.mu.Unlock()
	if had && !(len(was) == 0 && len(now) == 0) && !reflect.DeepEqual(was, now) {
		s.tell()
	}
	return nil
}

// refresh 重读看过的那些里要重读的。拿着 turn 叫。
func (s *lists[T]) refresh(which func(whaleID int64) bool) error {
	s.l.mu.Lock()
	var ids []int64
	for id := range s.got {
		if which(id) {
			ids = append(ids, id)
		}
	}
	s.l.mu.Unlock()
	var errs []error
	for _, id := range ids {
		errs = append(errs, s.load(id))
	}
	return errors.Join(errs...)
}

// gone 放过一种错：鲸鱼刚被删掉，它的那几份列表就是空的。
func gone(err error) error {
	if errors.Is(err, whale.ErrWhaleNotFound) {
		return nil
	}
	return err
}
