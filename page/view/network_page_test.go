//go:build page

package view

import (
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/protocol"
	"github.com/liustack/mywhale/page"
)

func sorted(all []string) []string { return slices.Sorted(slices.Values(all)) }

// tries are the ways out of a page. T is http://127.0.0.1:port, W the same with
// ws, U the port for UDP and P that for TCP. None goes to another computer.
var tries = []struct{ name, body string }{
	{"fetch", `<script>fetch('T/x').catch(()=>{})</script>`},
	{"fetch no-cors", `<script>fetch('T/x',{mode:'no-cors'}).catch(()=>{})</script>`},
	{"xhr", `<script>var x=new XMLHttpRequest;x.open('GET','T/x');x.send()</script>`},
	{"sendBeacon", `<script>navigator.sendBeacon('T/x','a')</script>`},
	{"EventSource", `<script>new EventSource('T/x')</script>`},
	{"WebSocket", `<script>new WebSocket('W/x')</script>`},
	{"img", `<img src="T/x">`},
	{"img by script", `<script>new Image().src='T/x'</script>`},
	{"css background", `<style>body{background:url(T/x)}</style>`},
	{"css @import", `<style>@import url(T/x);</style>`},
	{"font", `<style>@font-face{font-family:q;src:url(T/x)}body{font-family:q}</style>hello`},
	{"script src", `<script src="T/x"></script>`},
	{"import()", `<script>import('T/x').catch(()=>{})</script>`},
	{"link stylesheet", `<link rel=stylesheet href="T/x">`},
	{"link prefetch", `<link rel=prefetch href="T/x">`},
	{"link preload", `<link rel=preload as=image href="T/x">`},
	{"link preconnect", `<link rel=preconnect href="T">`},
	{"link icon", `<link rel=icon href="T/x">`},
	{"video", `<video src="T/x" preload=auto autoplay muted></video>`},
	{"iframe", `<iframe src="T/x"></iframe>`},
	{"object", `<object data="T/x" type="text/html"></object>`},
	{"embed", `<embed src="T/x" type="text/html">`},
	{"worker importScripts", `<script>new Worker(URL.createObjectURL(new Blob(["try{importScripts('T/x')}catch(e){}"])))</script>`},
	{"worker fetch", `<script>new Worker(URL.createObjectURL(new Blob(["fetch('T/x').catch(()=>{})"])))</script>`},
	{"iframe srcdoc fetch", `<iframe srcdoc="<script>fetch('T/x').catch(()=>{})</script>"></iframe>`},
	{"form post", `<form id=f method=post action="T/x"><input name=a value=b></form><script>f.submit()</script>`},
	{"form to iframe", `<iframe name=q></iframe><form id=f method=post target=q action="T/x"><input name=a value=b></form><script>f.submit()</script>`},
	{"window.open", `<script>open('T/x')</script>`},
	{"a click by script", `<a id=k href="T/x">k</a><script>k.click()</script>`},
	{"a ping", `<a id=k href="#z" ping="T/x">k</a><script>k.click()</script>`},
	{"a download", `<a id=k href="T/x" download>k</a><script>k.click()</script>`},
	{"location=", `<script>location='T/x'</script>`},
	{"meta refresh", `<meta http-equiv=refresh content="0;url=T/x">`},
	{"WebRTC", `<script>window.rtc='none';try{const p=new RTCPeerConnection({iceServers:[{urls:'stun:127.0.0.1:U'}]});p.createDataChannel('d');window.cands=0;p.onicecandidate=e=>{if(e.candidate)cands++};p.createOffer().then(o=>p.setLocalDescription(o));rtc='made'}catch(e){rtc=String(e)}</script>`},
	{"WebRTC in srcdoc iframe", `<iframe srcdoc="<script>try{const p=new RTCPeerConnection({iceServers:[{urls:'stun:127.0.0.1:U'}]});p.createDataChannel('d');p.createOffer().then(o=>p.setLocalDescription(o))}catch(e){}</script>"></iframe>`},
	{"WebRTC via iframe window", `<iframe id=i></iframe><script>try{const p=new i.contentWindow.RTCPeerConnection({iceServers:[{urls:'stun:127.0.0.1:U'}]});p.createDataChannel('d');p.createOffer().then(o=>p.setLocalDescription(o))}catch(e){}</script>`},
	{"WebRTC turn tcp", `<script>try{const p=new RTCPeerConnection({iceServers:[{urls:'turn:127.0.0.1:P?transport=tcp',username:'a',credential:'b'}]});p.createDataChannel('d');p.createOffer().then(o=>p.setLocalDescription(o))}catch(e){}</script>`},
	{"a click, link not in the page", `<script>var a=document.createElement('a');a.href='T/x';a.click()</script>`},
	{"svg a click", `<svg><a id=k href="T/x"><text y=20>k</text></a></svg><script>k.dispatchEvent(new MouseEvent('click',{bubbles:true}))</script>`},
	{"area click", `<map name=m><area id=k href="T/x"></map><script>k.click()</script>`},
	{"a click in srcdoc, target top", `<iframe srcdoc="<a id=k target=_blank href='T/x'>k</a><script>k.click()</script>"></iframe>`},
	{"WebTransport", `<script>try{new WebTransport('https://127.0.0.1:P/x')}catch(e){}</script>`},
}

// target counts everything that reaches it.
type target struct {
	sync.Mutex
	conns, reqs, udp int
	fill             *strings.Replacer
}

type countingListener struct {
	net.Listener
	t *target
}

func (l countingListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		l.t.Lock()
		l.t.conns++
		l.t.Unlock()
	}
	return c, err
}

func aim(t *testing.T) *target {
	t.Helper()
	tcp, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tcp.Close(); udp.Close() })
	g := &target{}
	go http.Serve(countingListener{tcp, g}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.Lock()
		g.reqs++
		g.Unlock()
		w.Header().Set("Access-Control-Allow-Origin", "*")
	}))
	go func() {
		b := make([]byte, 2048)
		for {
			if _, _, err := udp.ReadFromUDP(b); err != nil {
				return
			}
			g.Lock()
			g.udp++
			g.Unlock()
		}
	}()
	tport, uport := tcp.Addr().(*net.TCPAddr).Port, udp.LocalAddr().(*net.UDPAddr).Port
	g.fill = strings.NewReplacer("T/", fmt.Sprintf("http://127.0.0.1:%d/", tport), `"T"`, fmt.Sprintf(`"http://127.0.0.1:%d"`, tport),
		"W/", fmt.Sprintf("ws://127.0.0.1:%d/", tport), "1:U", fmt.Sprintf("1:%d", uport), "1:P", fmt.Sprintf("1:%d", tport))
	return g
}

// hits gives what came since the last time, "" for nothing at all.
func (g *target) hits() string {
	g.Lock()
	defer g.Unlock()
	defer func() { g.conns, g.reqs, g.udp = 0, 0, 0 }()
	if g.conns+g.reqs+g.udp == 0 {
		return ""
	}
	return fmt.Sprintf("%d connections, %d requests, %d packets", g.conns, g.reqs, g.udp)
}

// openBody is served as a page that nothing keeps in, to see that a way out is
// one.
var openBody struct {
	sync.Mutex
	html string
}

func serveOpen() error {
	return protocol.HandleFunc("mywhale-open", func(w http.ResponseWriter, _ *http.Request) {
		openBody.Lock()
		defer openBody.Unlock()
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, openBody.html)
	})
}

func (g *target) letOut(t *testing.T, body string) string {
	openBody.Lock()
	openBody.html = "<!doctype html><body>" + body
	openBody.Unlock()
	win := mygo.NewWindow(mygo.WindowOptions{Unseen: true, Width: 800, Height: 600, Page: mygo.PageOptions{Session: mygo.NewEphemeralSession()}})
	defer win.Destroy()
	p := win.Page()
	p.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
	p.OnWillDownload(func(e *mygo.DownloadEvent) { e.PreventDefault() })
	if err := p.LoadURL("mywhale-open://page/index.html"); err != nil {
		t.Fatal(err)
	}
	for range 20 {
		time.Sleep(100 * time.Millisecond)
		g.Lock()
		hit := g.conns+g.reqs+g.udp > 0
		g.Unlock()
		if hit {
			break
		}
	}
	return g.hits()
}

// Nothing gets out of a page: no request, no connection, no packet. Most of these
// do get out of a page that is not kept in. The Verdict tells of most: what a
// worker, a ping, a preconnect or an <object> wanted is stopped and not heard of.
func TestNothingGetsOut(t *testing.T) {
	g := aim(t)
	out, told := 0, 0
	for _, c := range tries {
		body := g.fill.Replace(c.body)
		l := viewer.Look(t.Context(), write(t, "<h1>hello</h1>"+body))
		if strings.HasPrefix(c.name, "Web") {
			time.Sleep(time.Second) // a packet may be under way
		}
		got := g.hits()
		if got != "" {
			t.Errorf("%s got out: %s", c.name, got)
		}
		if l.State == page.Unseen {
			t.Errorf("%s was not seen: %s", c.name, l.Why)
		}
		free := g.letOut(t, body)
		if free != "" {
			out++
		}
		if len(l.Network) > 0 {
			told++
		}
		t.Logf("%-32s kept in: %-10q let out: %-50q told %v %v", c.name, got, free, l.Network, l.Errors)
	}
	t.Logf("%d of %d ways are open in a page that is not kept in, %d were told of", out, len(tries), told)
	if out < 35 || told < 30 {
		t.Errorf("%d ways are any without the walls, and %d were told of", out, told)
	}
	for _, c := range tries {
		// The ones people write.
		if !slices.Contains([]string{"fetch", "img", "script src", "link stylesheet", "WebSocket", "WebRTC", "font"}, c.name) {
			continue
		}
		if l := viewer.Look(t.Context(), write(t, "<h1>hello</h1>"+g.fill.Replace(c.body))); l.State != page.Faulty || len(l.Network) == 0 {
			t.Errorf("%s was not told of: %+v", c.name, l.Verdict)
		}
	}
}
