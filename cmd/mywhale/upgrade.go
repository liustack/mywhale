package main

import (
	"context"
	"database/sql"
	"os"
	"time"

	"github.com/liustack/mywhale/db"
	"github.com/liustack/mywhale/engine"
)

// patience 是更新老数据多久还没完就先开窗说一声。平常打开没有要更新的，走不到这里。
const patience = time.Second

// opened 是打开了的数据库，或者为什么没打开。
type opened struct {
	db  *sql.DB
	up  db.Upgrade
	err error
}

// upgrading 是正在另一个协程里打开的数据库。
type upgrading struct {
	migrating, undoing chan struct{} // 到了那一步就关上
	done               chan struct{}
	got                opened // done 关上以后才能读
}

// upgrade 开始打开数据库，要更新就先更新。
func upgrade(ctx context.Context, data folder) *upgrading {
	return begin(func(tell func(db.Step)) (*sql.DB, db.Upgrade, error) {
		if err := os.MkdirAll(string(data), 0o700); err != nil {
			return nil, db.Upgrade{}, err
		}
		return db.OpenTelling(ctx, data.db(), data.backups(), tell, engine.Migrations...)
	})
}

func begin(open func(tell func(db.Step)) (*sql.DB, db.Upgrade, error)) *upgrading {
	u := &upgrading{migrating: make(chan struct{}), undoing: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(u.done)
		u.got.db, u.got.up, u.got.err = open(func(s db.Step) {
			switch s {
			case db.Migrating:
				close(u.migrating)
			case db.Undoing:
				close(u.undoing)
			}
		})
	}()
	return u
}

// within 等它打开。数据更新了 d 这么久还没完就不等了，返回 false。
// 没有要更新的就一直等：那时说「正在更新」是假话。
func (u *upgrading) within(d time.Duration) bool {
	select {
	case <-u.done:
		return true
	case <-u.migrating:
	}
	select {
	case <-u.done:
		return true
	case <-time.After(d):
		return false
	}
}
