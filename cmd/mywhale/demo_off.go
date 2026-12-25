//go:build !demo

package main

import (
	"errors"

	"github.com/liustack/mywhale/engine"
)

// pretender 是演的 dsh。它带着整套测试代码，正式的程序里没有。
func pretender() (engine.Harness, error) {
	return nil, errors.New("这一份里没有演的 dsh，用 go run -tags demo ./cmd/mywhale 打开")
}
