package live

import (
	"path/filepath"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/engine"
)

// spots 是一句话里指着的那几处，交给引擎的样子。圈的裁图收进这头鲸鱼的文件夹。
func (l *Live) spots(whaleID int64, all []kit.Pointed) ([]engine.Spot, error) {
	var out []engine.Spot
	for _, p := range all {
		switch {
		case p.Patch != nil:
			r := *p.Patch
			to := &engine.Region{X: r.X, Y: r.Y, W: r.W, H: r.H, Width: r.Width, Height: r.Height, Page: r.Page, Size: r.Size, Changed: r.Changed}
			if r.Crop != "" { // 裁图没写成也照发，范围还在
				crop, err := l.keep(whaleID, []chat.Attachment{{Name: filepath.Base(r.Crop), Path: r.Crop}})
				if err != nil {
					return nil, err
				}
				to.Crop = crop[0]
			}
			out = append(out, engine.Spot{Path: p.Path, Region: to})
		case p.Path == "":
			out = append(out, engine.Spot{Message: p.Message, Quote: p.Raw})
		default:
			s := engine.PassageAt(p.Path, p.Text, p.At, p.At+len(p.Raw))
			s.Shown, s.Columns = p.Shown, p.Columns
			out = append(out, s)
		}
	}
	return out, nil
}

// pointed 是引擎记着的那几处，画在说过的话上。
func pointed(all []engine.Spot) []kit.Pointed {
	var out []kit.Pointed
	for _, s := range all {
		p := kit.Pointed{Path: s.Path, Message: s.Message, Raw: s.Quote, At: s.At, Shown: s.Shown, Columns: s.Columns}
		if r := s.Region; r != nil {
			p.Patch = &kit.Patch{X: r.X, Y: r.Y, W: r.W, H: r.H, Width: r.Width, Height: r.Height, Page: r.Page, Crop: r.Crop.Path, Size: r.Size, Changed: r.Changed}
		}
		out = append(out, p)
	}
	return out
}

// whys 是引擎说的缘故在界面上叫什么。
var whys = map[engine.SpotWhy]kit.Unpointed{
	engine.SpotGone: kit.PointGone, engine.SpotChanged: kit.PointChanged, engine.SpotNoFile: kit.PointNoFile, engine.SpotTooLong: kit.PointTooLong,
}

func unpointed(e *engine.SpotsError) error {
	u := &chat.Unpointed{Why: map[int]kit.Unpointed{}}
	for i, why := range e.Why {
		u.Why[i] = whys[why]
	}
	return u
}
