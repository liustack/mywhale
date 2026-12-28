//go:build !demo

package main

import (
	"errors"

	"github.com/liustack/mywhale/engine"
)

// pretender 是演的 dsh。它带着整套测试代码，正式的程序里没有。
func pretender() (engine.Harness, error) {
	return nil, errors.New("this build has no pretended dsh, run go run -tags demo ./cmd/mywhale")
}

// rehearsal 见带 demo 标签的那一份。正式的程序里没有。
func rehearsal() func(*desk) { return nil }

// pretendUpdates 见带 demo 标签的那一份。正式的程序里没有。
func pretendUpdates(*plan) error { return nil }
