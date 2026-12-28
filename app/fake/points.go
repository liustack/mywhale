package fake

import (
	"os"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/kit"
)

// sent 是指着的几处发出去以后的样子。真的要对着文件重新找一遍，这里只看它还在不在原位。
func sent(all []kit.Pointed) ([]kit.Pointed, error) {
	var out []kit.Pointed
	why := map[int]kit.Unpointed{}
	for i, p := range all {
		if w := lost(p); w != "" {
			why[i] = w
		}
		out = append(out, p.Sent())
	}
	if len(why) > 0 {
		return nil, &chat.Unpointed{Why: why}
	}
	return out, nil
}

func lost(p kit.Pointed) kit.Unpointed {
	if p.Path == "" {
		return ""
	}
	if a := p.Patch; a != nil {
		info, err := os.Stat(p.Path)
		switch {
		case err != nil:
			return kit.PointNoFile
		case info.Size() != a.Size || !info.ModTime().Equal(a.Changed):
			return kit.PointChanged
		}
		return ""
	}
	b, err := os.ReadFile(p.Path)
	switch {
	case err != nil:
		return kit.PointNoFile
	case p.At+len(p.Raw) > len(b) || string(b[p.At:p.At+len(p.Raw)]) != p.Raw:
		return kit.PointGone
	}
	return ""
}
