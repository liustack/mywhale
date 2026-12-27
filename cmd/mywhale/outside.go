package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/liustack/mywhale/app/notices"
	"github.com/liustack/mywhale/engine"
)

// 引擎伸到窗口外面的两只手：弹系统通知，不让电脑闲着睡过去。
//
// 两样都要在主线程上办，而退出时主线程正等着引擎停下。所以引擎这头只把话交出去就走，
// 从不等它们办完，不然退出会卡死。

// herald 把引擎要说的弹成系统通知，一条一条来。
type herald struct {
	show func(context.Context, mygo.NotificationOptions) error
	log  func(error)
	todo chan engine.Notification
}

func newHerald(show func(context.Context, mygo.NotificationOptions) error, log func(error)) *herald {
	return &herald{show: show, log: log, todo: make(chan engine.Notification, 100)}
}

var errTooMany = errors.New("too many notifications are waiting, this one is left out")

// Notify 是给引擎的，立刻返回。没弹成的由 run 说。
func (h *herald) Notify(_ context.Context, n engine.Notification) error {
	select {
	case h.todo <- n:
		return nil
	default:
		return errTooMany
	}
}

// run 弹到 ctx 结束。头一条弹的时候系统才问用户答不答应，后面的跟着等。
// 字由 words 写，label 是关掉一类的那颗按钮的字，弹的时候界面是哪种语言就是哪种。系统让不让弹，告诉 blocked。
func (h *herald) run(ctx context.Context, words func(engine.Notification) (title, text string), label func(off engine.NotificationKind) string, blocked func(bool)) {
	for {
		select {
		case <-ctx.Done():
			return
		case n := <-h.todo:
			at := spot{n.WhaleID, n.MessageID, n.TaskID}
			if n.Kind == engine.NotifyNeedsYou && n.TaskID != 0 {
				at.message = 0 // 那一条在后台任务自己的对话里，主对话里找不到，去它的卡片
			}
			title, text := words(n)
			o := mygo.NotificationOptions{
				ID: at.id(n.Kind), Title: title, Body: text,
				Group: string(n.Kind), // 同一类的在通知中心叠成一摞
			}
			if n.Off != "" { // 不把应用叫到前面来：嫌它吵才按的
				o.Actions = []mygo.NotificationAction{{ID: offAction + string(n.Off), Title: label(n.Off)}}
			}
			err := h.show(ctx, o)
			switch {
			case ctx.Err() != nil:
				return
			case errors.Is(err, mygo.ErrNotificationsDenied):
				blocked(true)
			case err != nil:
				h.log(fmt.Errorf("notification: %w", err))
			default:
				blocked(false)
			}
		}
	}
}

// banner 真的弹一条。没打成应用时系统不收，照实说。
func banner(ctx context.Context, n mygo.NotificationOptions) error {
	if !mygo.NotificationsSupported() {
		return errors.New("notifications need the packaged app")
	}
	return mygo.NewNotification(n).ShowContext(ctx)
}

// spot 是点了通知去哪。写在通知的号里，应用关了再点也认得。whale 是 0 就去「待处理」。
type spot struct{ whale, message, task int64 }

const ours = "mywhale"

func (s spot) id(kind engine.NotificationKind) string {
	return fmt.Sprintf("%s/%s/%d/%d/%d/%d", ours, kind, s.whale, s.message, s.task, time.Now().UnixNano())
}

func parseSpot(id string) (s spot, ok bool) {
	parts := strings.Split(id, "/")
	if len(parts) != 6 || parts[0] != ours {
		return spot{}, false
	}
	for i, to := range []*int64{&s.whale, &s.message, &s.task} {
		n, err := strconv.ParseInt(parts[2+i], 10, 64)
		if err != nil {
			return spot{}, false
		}
		*to = n
	}
	return s, true
}

// offAction 开头的按钮关掉一类通知，后面跟着是哪一类。应用关了再按也认得。
const offAction = "off/"

// parseOff 从按下的按钮认出要关掉哪一类。
func parseOff(id, action string) (notices.Kind, bool) {
	if _, ok := parseSpot(id); !ok {
		return "", false
	}
	kind, ok := strings.CutPrefix(action, offAction)
	k := notices.Kind(kind)
	return k, ok && notices.Off[k] != nil
}

// vigil 不让电脑闲着睡过去，插着电才管。合上盖子、自己点了睡眠都照样睡。
//
// 用的是系统的 beginActivity，不另起一个 caffeinate：进程一没，不管怎么没的，系统都会收回，
// 在 pmset -g assertions 里看得到是谁、为什么（那里打不出中文，所以理由是英文的）。
type vigil struct {
	keep    func(reason string) (release func())
	battery func() bool
}

func stayAwake(reason string) (release func()) { return mygo.Power.KeepAwake(reason, false) }

// lookEvery 是拿着的时候多久看一次插没插电。
const lookEvery = time.Minute

func (v *vigil) Hold(reason string) (release func()) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		let := func() {}
		held := false
		for ctx.Err() == nil {
			if plugged := !v.battery(); plugged != held {
				if held = plugged; held {
					let = v.keep(reason)
				} else {
					let()
				}
			}
			select {
			case <-ctx.Done():
			case <-time.After(lookEvery):
			}
		}
		if held {
			let()
		}
	}()
	return cancel
}
