//go:build page

package view

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func init() { runtime.LockOSThread() } // AppKit wants the first thread

var viewer *Viewer

// TestMain runs the tests beside the loop of an application that is not in the
// Dock, and ends them at once should it ever be the one in front.
func TestMain(m *testing.M) {
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.OnWindowAllClosed(func() {})
	var err error
	if viewer, err = New(context.Background(), func(err error) { fmt.Println(err) }); err != nil {
		panic(err)
	}
	if err := serveOpen(); err != nil {
		panic(err)
	}
	mygo.App.WhenReady(func() {
		go func() {
			if os.Getenv("PAGE_SHELL") != "" { // no window at all, to see that this much is not in front
				for range 10 {
					notInFront()
					time.Sleep(100 * time.Millisecond)
				}
				fmt.Println("never in front")
				os.Exit(0)
			}
			go func() {
				for {
					notInFront()
					time.Sleep(250 * time.Millisecond)
				}
			}()
			os.Exit(m.Run())
		}()
	})
	if err := mygo.App.Run(); err != nil {
		panic(err)
	}
}

func notInFront() {
	asn, err := exec.Command("lsappinfo", "front").Output()
	if err != nil {
		return
	}
	out, err := exec.Command("lsappinfo", "info", "-only", "pid", strings.TrimSpace(string(asn))).Output()
	if err != nil {
		return
	}
	_, pid, _ := strings.Cut(strings.TrimSpace(string(out)), "=")
	if n, err := strconv.Atoi(strings.Trim(pid, `" `)); err == nil && n == os.Getpid() {
		fmt.Println("STOLE THE FOCUS")
		os.Exit(9)
	}
}
