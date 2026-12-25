//go:build demo

package main

import (
	"github.com/liustack/mywhale/cmd/mywhale/demo"
	"github.com/liustack/mywhale/engine"
)

func pretender() (engine.Harness, error) { return demo.New(), nil }
