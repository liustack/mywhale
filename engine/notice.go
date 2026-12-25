package engine

import (
	"strings"

	"github.com/liustack/mywhale/memory"
)

// problemText says what went wrong in the user's words.
var problemText = map[Problem]string{
	NotInstalled:     "没找到 DeepSeek Harness",
	UnknownVersion:   "这个版本的 DeepSeek Harness 还不认识",
	Broken:           "DeepSeek Harness 起不来",
	SignedOut:        "登录过期了",
	OutOfCredit:      "额度用完了",
	Offline:          "网络断了",
	NoMemory:         "记忆暂时不可用",
	ModelError:       "模型出错了",
	RateLimited:      "请求太多，DeepSeek 让先等等",
	ServerError:      "DeepSeek 的服务出错了",
	LogUploaded:      "DeepSeek Harness 把会话记录传了出去，已经停用。退出应用再打开才能接着用",
	WhaleBroken:      "它的工具没接上",
	NoWebSearch:      "这个账号没有联网搜索",
	SkillMissing:     "有的技能没接上",
	ConnectorMissing: "有的连接器没连上",
	TooLong:          "话太长，写到上限被截断了",
}

// noticeText is the sentence for a notice. It is what is shown when the
// interface has nothing better to make of the fields.
// Sentence says a notice in words, for where there is no message with it.
func (n Notice) Sentence() string { return noticeText(n) }

func noticeText(n Notice) string {
	left := strings.Join(n.Left, "、")
	switch n.Kind {
	case NoticeStopped:
		if len(n.Did) == 0 {
			return "已停。停之前还没动手"
		}
		return "已停" // what was done is for the interface to put in words
	case NoticeNotStopped:
		if left == "" {
			return "没能确认停下来"
		}
		return "没停干净，还在跑：" + left
	case NoticeCutOff:
		if left != "" {
			return "刚才断了，这几个命令停没停不清楚：" + left
		}
		return "刚才断了，没做完。说一声就接着来"
	case NoticeQuit:
		if left != "" {
			return "应用关了，没做完，跑着的命令一起停了：" + left
		}
		return "应用关了，没做完。点「接着做」就接着来"
	case NoticeLapsed:
		return "刚才断了，之前问你的事作废了。还要做的话再批准一次"
	case NoticeFailed:
		return "没做完：" + problemText[n.Problem]
	case NoticePreApproved:
		return "你批准过一模一样的动作，直接放行了：" + n.Detail
	case NoticeUndelivered:
		return "你的决定没送到，它还停在那一步。按停止再让它重来"
	case NoticeUnsure:
		return "刚才断了，不清楚上面那句送到没有。点「重试」再发一次"
	case NoticeOverruled:
		return "你批准了，DeepSeek Harness 却没让它做：" + n.Detail
	case NoticeUnapproved:
		return "没得到你同意就动手了，已经叫停：" + n.Detail
	case NoticeOverLimit:
		return spendingText(*n.Over)
	case NoticeWatchLost:
		return "例行任务盯的文件夹读不到了，读得到了再接着盯。" + n.Detail
	case NoticeWatchLoop:
		return "这件例行任务像是在自己触发自己，先不接着跑了：" + n.Detail
	case NoticeFolderLater:
		return "批准了。等大家手上的事做完，这个文件夹才会打开给所有鲸鱼：" + n.Detail
	case NoticeMemory:
		return memoryText(*n.Memory)
	}
	panic("engine: no words for notice " + string(n.Kind))
}

func memoryText(m MemoryChange) string {
	verb := map[string]string{
		"add": "记住了", "edit": "改了记忆", "delete": "忘掉了", "restore": "找回了记忆", "pin": "设成常驻", "unpin": "不再常驻",
	}[m.Op]
	if m.Op == "add" && m.Origin == memory.External {
		verb = "从外面的内容里记下"
	}
	if m.Undone {
		verb = "已撤销，" + verb
	}
	return verb + "：" + oneLine(m.Content)
}
