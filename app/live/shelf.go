package live

import (
	"slices"
	"strings"

	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

// 产物。

type shelf struct{ l *Live }

func (s shelf) Files(whaleID int64) []artifacts.File { return s.l.files.of(whaleID) }
func (s shelf) Watch(fn func()) (stop func())        { return s.l.files.watch(fn) }

func (l *Live) readFiles(whaleID int64) ([]artifacts.File, error) {
	all, err := l.eng.Artifacts(l.ctx, whaleID)
	if err != nil {
		return nil, err
	}
	out := []artifacts.File{}
	for group, as := range map[artifacts.Group][]engine.Artifact{artifacts.Today: all.Today, artifacts.ThisWeek: all.ThisWeek, artifacts.Earlier: all.Earlier} {
		for _, a := range as {
			out = append(out, l.file(a, group))
		}
	}
	order := map[artifacts.Group]int{artifacts.Today: 0, artifacts.ThisWeek: 1, artifacts.Earlier: 2}
	slices.SortStableFunc(out, func(a, b artifacts.File) int { return order[a.Group] - order[b.Group] })
	return out, nil
}

func (l *Live) file(a engine.Artifact, group artifacts.Group) artifacts.File {
	return artifacts.File{
		ID: a.ID, Name: a.Name, Path: a.Path, Size: a.Size, At: a.RegisteredAt, Entry: a.MessageID, Task: a.TaskID,
		Group: group, Gone: a.File == engine.FileMissing, Whale: a.WhaleID,
	}
}

func (s shelf) Search(whaleID int64, query string) []artifacts.File {
	l := s.l
	if strings.TrimSpace(query) == "" {
		return nil
	}
	found, err := l.eng.SearchArtifacts(l.ctx, whaleID, strings.TrimSpace(query))
	if err != nil {
		l.faults.tell(plain(reading(locales.ReadFiles, err)))
		return nil
	}
	groups := map[int64]artifacts.Group{}
	for _, f := range s.Files(whaleID) {
		groups[f.ID] = f.Group
	}
	out := make([]artifacts.File, len(found))
	for i, a := range found {
		out[i] = l.file(a, groups[a.ID])
	}
	return out
}

// delivered 是对话里一次交的几个文件。号从产物里查，刚交的那一下还没有号，登记好了会再来一次。
func (l *Live) delivered(m engine.Message) []artifacts.File {
	ids, ok := l.handed[m.WhaleID]
	if !ok {
		ids = map[string]int64{}
		all, err := l.eng.Artifacts(l.ctx, m.WhaleID)
		l.check("handed", reading(locales.ReadFiles, err))
		for _, a := range slices.Concat(all.Today, all.ThisWeek, all.Earlier) {
			ids[a.Path] = a.ID
		}
		if err == nil {
			l.handed[m.WhaleID] = ids
		}
	}
	out := make([]artifacts.File, len(m.Files))
	for i, f := range m.Files {
		plain := f.Plain
		if files.IsPage(f.Path) {
			plain = l.page(m.WhaleID, f.Path).Picture == nil // it is looked at again and again
		}
		shape := files.Shape{W: float32(f.Width), H: float32(f.Height)}
		if shape == (files.Shape{}) && !f.Plain { // not measured when it was handed over
			shape = files.Measure(f.Path)
		}
		out[i] = artifacts.File{ID: ids[f.Path], Name: f.Name, Path: f.Path, Size: f.Size, At: m.At, Entry: m.ID, Task: f.TaskID, Gone: f.File == engine.FileMissing, Modified: f.Modified, Shape: shape, Plain: plain, Whale: m.WhaleID}
	}
	return out
}
