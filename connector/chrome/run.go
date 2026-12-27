package chrome

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/coder/websocket"
)

const (
	upLimit   = 30 * time.Second // for Chrome to come up
	downLimit = 5 * time.Second  // for it to go
)

// running gives Chrome, and starts it when it is not there. Chrome listens on a
// pipe only this program holds, not on a port. It ends when the pipe does, so it
// never outlives the app.
func (b *Browser) running(ctx context.Context) (*hub, error) {
	b.starting.Lock()
	defer b.starting.Unlock()
	b.mu.Lock()
	h, closed := b.hub, b.closed
	b.mu.Unlock()
	if closed {
		return nil, errors.New("chrome: the app is closing")
	}
	if h != nil {
		return h, nil
	}
	program, err := b.browser()
	if err != nil {
		return nil, err
	}
	theirs, in, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	out, says, err := os.Pipe()
	if err != nil {
		theirs.Close()
		in.Close()
		return nil, err
	}
	cmd := exec.Command(program, b.flags()...)
	cmd.Env = b.env()
	cmd.ExtraFiles = []*os.File{theirs, says} // 3 is what it reads, 4 what it writes
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	err = cmd.Start()
	theirs.Close()
	says.Close()
	if err != nil {
		in.Close()
		out.Close()
		return nil, err
	}
	h = newHub(in)
	h.pid, h.left, h.saved, h.held = cmd.Process.Pid, b.tabsGone, b.keepSaved, b.isHeld
	ended := make(chan struct{})
	go func() {
		h.listen(out)
		out.Close()
		in.Close()
		b.mu.Lock()
		if b.hub == h {
			b.hub = nil
		}
		b.mu.Unlock()
		// It has nobody to listen to any more. Should it stay all the same, the
		// profile would be taken for the next one.
		stuck := time.AfterFunc(downLimit, func() { syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
		cmd.Wait()
		stuck.Stop()
		close(ended)
	}()
	limited, cancel := context.WithTimeout(ctx, upLimit)
	defer cancel()
	if err := h.open(limited, b.cfg.Downloads); err != nil {
		in.Close()
		<-ended
		return nil, fmt.Errorf("chrome: it did not come up: %w", err)
	}
	b.mu.Lock()
	b.hub, b.ended = h, ended
	select {
	case <-h.gone:
		b.hub = nil
	default:
	}
	b.mu.Unlock()
	return h, nil
}

func (b *Browser) flags() []string {
	flags := []string{
		"--user-data-dir=" + filepath.Join(b.cfg.Dir, "profile"), "--remote-debugging-pipe",
		"--no-first-run", "--no-default-browser-check", "--no-startup-window", "--hide-crash-restore-bubble",
		// Whales work in tabs and windows the user does not look at.
		"--disable-background-timer-throttling", "--disable-backgrounding-occluded-windows", "--disable-renderer-backgrounding",
	}
	if b.cfg.Hidden {
		// Tests leave the keychain of the user alone.
		flags = append(flags, "--headless", "--use-mock-keychain", "--password-store=basic")
	}
	return flags
}

// Close ends Chrome the way the user would, so that it can write down who is
// signed in where.
func (b *Browser) Close() {
	b.starting.Lock()
	defer b.starting.Unlock()
	b.mu.Lock()
	h, ended, door := b.hub, b.ended, b.door
	b.closed, b.left = true, nil
	b.mu.Unlock()
	if door != nil {
		door.Close()
	}
	if h == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), downLimit)
	defer cancel()
	h.do(ctx, "", "Browser.close", struct{}{}, nil) // it may be gone before it answers
	select {
	case <-ended:
	case <-ctx.Done():
		syscall.Kill(-h.pid, syscall.SIGKILL)
		<-ended
	}
}

const bearer = "Bearer "

// admit makes a key for the Playwright of a whale and gives where to use it. A whale can find the address, as
// everything on this computer can, but not the key.
func (b *Browser) admit(whaleID int64) (address, secret string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return "", "", errors.New("chrome: the app is closing")
	}
	if b.door == nil {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return "", "", err
		}
		b.door = &http.Server{Handler: http.HandlerFunc(b.enter), ReadHeaderTimeout: 10 * time.Second}
		b.at = "ws://" + l.Addr().String() + "/"
		go b.door.Serve(l)
	}
	secret = rand.Text() + rand.Text()
	b.keys[bearer+secret] = whaleID
	return b.at, secret, nil
}

func (b *Browser) revoke(secret string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.keys, bearer+secret)
}

func (b *Browser) enter(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	whale := b.keys[r.Header.Get("Authorization")]
	held := b.held[whale]
	b.mu.Unlock()
	if whale == 0 || held {
		http.Error(w, "not now", http.StatusForbidden)
		return
	}
	h, err := b.running(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return // it was answered
	}
	conn.SetReadLimit(-1)
	h.host(context.WithoutCancel(r.Context()), whale, conn)
	conn.CloseNow()
}

// tabsGone is when the last tab of a whale has closed, whoever closed it.
func (b *Browser) tabsGone(whaleID int64) {
	b.mu.Lock()
	tell := b.left
	b.mu.Unlock()
	if tell != nil {
		go tell(whaleID) // whoever listens to Chrome must not wait
	}
}

func (b *Browser) isHeld(whaleID int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held[whaleID]
}

func (b *Browser) keepSaved(whaleID int64, path string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.saved[whaleID] = append(b.saved[whaleID], path)
}
