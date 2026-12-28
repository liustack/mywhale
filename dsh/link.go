package dsh

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/coder/websocket"
)

// errLinkLost means the connection broke, so nobody knows whether dsh acted on
// the request.
var errLinkLost = errors.New("connection to dsh lost")

// link is one connection to dsh: a login cookie and the WebSocket it is tied
// to. dsh voids the cookie when the WebSocket closes, so a broken link is
// never repaired, only replaced.
type link struct {
	n        int // counts connections, starting at 1
	base     string
	http     *http.Client
	cookie   string
	ws       *websocket.Conn
	clientID string
	cancel   context.CancelFunc
	ctx      context.Context
	dead     chan struct{}

	mu      sync.Mutex
	streams map[string]streamFunc
	next    int
}

// streamFunc receives the values of one stream in order. It runs on the
// reading goroutine and must not block. A non-nil error is the last call.
type streamFunc func(value json.RawMessage, err error)

type wireError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details struct {
		Reason string `json:"reason"`
	} `json:"details"`
}

func dial(ctx context.Context, address *url.URL, n int) (*link, error) {
	l := &link{
		n:    n,
		base: address.Scheme + "://" + address.Host,
		http: &http.Client{
			// A system proxy must never see the token.
			Transport:     &http.Transport{Proxy: nil},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		streams: map[string]streamFunc{},
		dead:    make(chan struct{}),
	}
	query := url.Values{"token": {address.Query().Get("token")}, "interactions": {"answer"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.base+"/connect?"+query.Encode(), nil)
	if err != nil {
		return nil, errors.New("dsh connect: bad address")
	}
	res, err := l.http.Do(req)
	if err != nil {
		// The error text repeats the address, which holds the token.
		return nil, fmt.Errorf("dsh connect: %w", withoutURL(err))
	}
	res.Body.Close()
	var pairs []string
	for _, c := range res.Cookies() {
		pairs = append(pairs, c.Name+"="+c.Value)
	}
	if res.StatusCode != http.StatusFound || len(pairs) == 0 {
		return nil, &ProtocolError{Problem: "/connect answered " + res.Status}
	}
	l.cookie = strings.Join(pairs, "; ")
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(l.base, "http")+"/api/remote.mux", &websocket.DialOptions{
		HTTPClient: l.http,
		HTTPHeader: http.Header{"Cookie": {l.cookie}},
	})
	if err != nil {
		return nil, fmt.Errorf("dsh connect: %w", withoutURL(err))
	}
	// A snapshot carries whole conversations with pictures.
	ws.SetReadLimit(-1)
	l.ws = ws
	l.ctx, l.cancel = context.WithCancel(context.Background())
	go l.readAll()
	return l, nil
}

func withoutURL(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}

func (l *link) readAll() {
	defer close(l.dead)
	defer l.ws.CloseNow()
	for {
		_, data, err := l.ws.Read(l.ctx)
		if err != nil {
			return
		}
		var m struct {
			Type     string          `json:"type"`
			StreamID string          `json:"streamId"`
			Value    json.RawMessage `json:"value"`
			Error    wireError       `json:"error"`
		}
		if err := json.Unmarshal(data, &m); err != nil {
			return
		}
		l.mu.Lock()
		fn := l.streams[m.StreamID]
		if m.Type != "item" {
			delete(l.streams, m.StreamID)
		}
		l.mu.Unlock()
		if fn == nil {
			continue // cancelled, the rest was already on its way
		}
		switch m.Type {
		case "item":
			fn(m.Value, nil)
		case "error":
			fn(nil, &RemoteError{Method: "stream", Code: m.Error.Code, Message: m.Error.Message})
		default:
			fn(nil, io.EOF)
		}
	}
}

func (l *link) close() { l.cancel() }

// open starts a stream. The returned function ends it.
func (l *link) open(endpoint string, args any, fn streamFunc) (func(), error) {
	l.mu.Lock()
	l.next++
	id := strconv.Itoa(l.next)
	l.streams[id] = fn
	l.mu.Unlock()
	if err := l.write(obj{"type": "open", "streamId": id, "endpoint": endpoint, "payload": obj{"args": args}}); err != nil {
		return nil, err
	}
	return func() {
		l.mu.Lock()
		_, live := l.streams[id]
		delete(l.streams, id)
		l.mu.Unlock()
		if live {
			l.write(obj{"type": "cancel", "streamId": id})
		}
	}, nil
}

func (l *link) write(message any) error {
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	if err := l.ws.Write(l.ctx, websocket.MessageText, data); err != nil {
		l.close()
		return errLinkLost
	}
	return nil
}

// call sends one request and decodes its result into out, which may be nil.
func (l *link) call(ctx context.Context, method string, args, out any) error {
	body, err := json.Marshal(obj{
		"type": "client-request", "rpcId": rand.Text(), "method": method, "payload": obj{"args": args},
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.base+"/api/"+method, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", l.cookie)
	res, err := l.http.Do(req)
	if err == nil {
		body, err = io.ReadAll(res.Body)
		res.Body.Close()
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		l.close()
		return errLinkLost
	}
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		l.close()
		return errLinkLost
	default:
		return &RemoteError{Method: method, Code: "http/" + strconv.Itoa(res.StatusCode), Message: strings.TrimSpace(string(body[:min(len(body), 200)]))}
	}
	var answer struct {
		Result struct {
			OK    bool            `json:"ok"`
			Value json.RawMessage `json:"value"`
			Error wireError       `json:"error"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return &ProtocolError{Problem: method + " answered " + err.Error()}
	}
	if !answer.Result.OK {
		return &RemoteError{Method: method, Code: answer.Result.Error.Code, Message: answer.Result.Error.Message, Reason: answer.Result.Error.Details.Reason}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(answer.Result.Value, out); err != nil {
		return &ProtocolError{Problem: method + " answered " + err.Error()}
	}
	return nil
}
