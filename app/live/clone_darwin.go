package live

import "golang.org/x/sys/unix"

// clone 在同一个盘上复制一份，只是记一笔，多大的文件都是一瞬间。
func clone(from, to string) error { return unix.Clonefile(from, to, 0) }
