package live_test

import (
	"context"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

// permits 查三处是不是同一档：界面上的、库里的、dsh 每个会话真的在用的。
func (r *rig) permits(t *testing.T, id int64, shown whales.Permission, real engine.Permission) {
	t.Helper()
	for _, k := range r.sv.Whales.Whales() {
		if k.ID == id && k.Permission != shown {
			t.Errorf("界面上是 %s，应当是 %s", k.Permission, shown)
		}
	}
	all, err := r.Whales(context.Background(), true)
	r.must(err)
	for _, k := range all {
		if k.ID == id && k.Permission != real {
			t.Errorf("库里是 %s，应当是 %s", k.Permission, real)
		}
	}
	in := r.Dsh.Permissions(id)
	if len(in) == 0 {
		t.Error("dsh 那边没有它的会话")
	}
	for session, p := range in {
		if p != real {
			t.Errorf("界面上是 %s，dsh 的 %s 还是 %s", shown, session, p)
		}
	}
}

// 挑的是哪一档，dsh 就真的按哪一档跑。别的鲸鱼忙着、应用重开过都一样，对话还是原来那段。
func TestPermissionReachesDsh(t *testing.T) {
	run(t, func(r *rig) {
		id, busy := r.NewWhale("小鲸", ""), r.NewWhale("每月对账", "")
		r.Dsh.Play(busy, func(t *enginetest.Turn) { t.Pause(100 * time.Hour) })
		r.send(busy, "对一遍")
		r.send(id, "你好")
		for shown, real := range map[whales.Permission]engine.Permission{
			whales.ReadOnly: whale.PermissionReadOnly, whales.OwnFolders: whale.PermissionWorkspaceWrite, whales.Anywhere: whale.PermissionFull,
		} {
			r.must(r.sv.Whales.SetPermission(id, shown))
			r.permits(t, id, shown, real)
		}
		r.must(r.sv.Whales.SetPermission(id, whales.ReadOnly))
		r.send(id, "接着")
		chat := r.Dsh.Chat(id)
		if chat[0].Session != chat[len(chat)-1].Session {
			t.Error("换了一档，会话也换了")
		}
		r.permits(t, busy, whales.OwnFolders, whale.PermissionWorkspaceWrite)
		if err := r.sv.Whales.SetPermission(id, "root"); err == nil {
			t.Error("没有的一档也收下了")
		}
	})
}
