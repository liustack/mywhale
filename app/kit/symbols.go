package kit

import (
	"path/filepath"
	"strings"
)

// 按钮、菜单和行首用的系统符号，一个意思一个，页面里不直接写符号名（app/symbols_test.go 守着）。
// 产品里几样东西自己的图标在 icon.go。

// 动手做的事。
const (
	SymAdd         = "plus"                   // 加一样
	SymRemove      = "minus.circle"           // 从列表里拿走
	SymClose       = "xmark"                  // 关掉，不要
	SymEdit        = "pencil"                 // 编辑
	SymDelete      = "trash"                  // 删掉，移到废纸篓
	SymCompose     = "square.and.pencil"      // 新目标
	SymAttach      = "paperclip"              // 加文件
	SymSearch      = "magnifyingglass"        // 搜索，查找
	SymRetry       = "arrow.clockwise"        // 再来一次，重新载入
	SymCopy        = "document.on.document"   // 拷贝内容
	SymCopyPath    = "link"                   // 拷贝路径、链接。也是一条链接
	SymOpen        = "arrow.up.forward.app"   // 用默认应用打开
	SymBrowse      = "safari"                 // 用浏览器打开
	SymLook        = "eye"                    // 快速查看
	SymVisit       = "text.bubble"            // 去对话里看
	SymApprove     = "checkmark"              // 批准，对
	SymFinish      = "checkmark.circle"       // 做成了，填好了
	SymArchive     = "archivebox"             // 归档。也是一个压缩包
	SymUnarchive   = "tray.and.arrow.up"      // 取消归档
	SymStop        = "stop"                   // 停下
	SymUndo        = "arrow.uturn.backward"   // 改上一句，放回原样
	SymPin         = "pin"                    // 置顶
	SymUnpin       = "pin.slash"              // 取消置顶
	SymPinned      = "pin.fill"               // 置顶了
	SymPower       = "power"                  // 启用、停用
	SymRun         = "play"                   // 现在做一次
	SymDownload    = "square.and.arrow.down"  // 去下载
	SymUpdate      = "arrow.down.circle"      // 检查更新
	SymUpdateReady = "arrow.down.circle.fill" // 有新版
)

// 往哪去。
const (
	SymBack   = "chevron.left"            // 返回，上一个
	SymNext   = "chevron.right"           // 下一个
	SymAbove  = "chevron.up"              // 上一处
	SymBelow  = "chevron.down"            // 下一处
	SymToken  = "chevron.down"            // 鲸鱼名字那一小块上，指针在上面时：点了有东西弹出来
	SymPick   = "chevron.up.chevron.down" // 几样里挑一样
	SymUp     = "arrow.up"                // 发送，上移
	SymDown   = "arrow.down"              // 下移，往下还有
	SymLatest = "arrow.down.to.line"      // 回到最新
	SymLeft   = "sidebar.left"            // 左栏
	SymInfo   = "info.circle"             // 右栏，简介
)

// 文件和东西。
const (
	SymFolder   = "folder"                                  // 文件夹，在访达中显示
	SymFile     = "doc"                                     // 一个文件
	SymText     = "doc.text"                                // 文字
	SymPDF      = "doc.richtext"                            // PDF
	SymSheet    = "tablecells"                              // 表格
	SymDeck     = "rectangle.on.rectangle"                  // 幻灯片
	SymPhoto    = "photo"                                   // 图片
	SymFilm     = "film"                                    // 视频
	SymCode     = "chevron.left.forwardslash.chevron.right" // 代码，源码
	SymLost     = "doc.questionmark"                        // 找不到的文件
	SymCommand  = "terminal"                                // 一条命令，这台电脑上的程序
	SymRaw      = "curlybraces"                             // 看不懂的原文
	SymChange   = "pencil.line"                             // 改文件
	SymHidden   = "eye.slash"                               // 看不到要做什么
	SymQuestion = "questionmark.bubble"                     // 问你一件事
	SymMore     = "ellipsis"                                // 收起来的几行
	SymActions  = "ellipsis.circle"                         // 一行还能做的几件事
	SymBrowser  = "globe"                                   // 鲸鱼的浏览器，网页
	SymComputer = "cursorarrow.click"                       // 操作电脑
	SymPointer  = "computermouse"                           // 你自己的鼠标和键盘
	SymScreen   = "display"                                 // 屏幕上的东西
	SymTests    = "checkmark.rectangle.stack"               // 一次测试
	SymCommits  = "arrow.triangle.branch"                   // 几个提交
	SymPull     = "arrow.triangle.pull"                     // 一个 PR
	SymRemote   = "point.3.connected.trianglepath.dotted"   // 接进来的网址
)

// 日历和提醒事项里一条的几样。
const (
	SymTitle    = "textformat"         // 叫什么
	SymTime     = "clock"              // 几点
	SymPlace    = "mappin.and.ellipse" // 在哪
	SymPeople   = "person.2"           // 还请了谁
	SymPriority = "exclamationmark"    // 多要紧
	SymNotes    = "text.alignleft"     // 备注
)

// 怎么样了。
const (
	SymTrouble  = "exclamationmark.circle"        // 没成，要看一眼
	SymDenied   = "xmark.circle"                  // 拒绝了
	SymLapsed   = "clock.badge.xmark"             // 作废了
	SymLater    = "clock"                         // 以后再说的
	SymMovedOn  = "arrow.forward.circle"          // 接着做了
	SymAsks     = "hand.raised"                   // 会先问你
	SymUnasked  = "hand.raised.slash"             // 不会先问你
	SymNever    = "lock"                          // 怎么都不行
	SymSignedIn = "person.badge.key"              // 登录着
	SymHelper   = "person.badge.shield.checkmark" // 要你准许的帮手
	SymSent     = "arrow.up.message"              // 会发给模型的
	SymProfile  = "macwindow.on.rectangle"        // 自己的一份
	SymAdded    = "plus.circle"                   // 新记下的
	SymChanged  = "arrow.triangle.2.circlepath"   // 改过的
	SymHistory  = "clock.arrow.circlepath"        // 以前的
)

// 设置和画廊。
const (
	SymSettings  = "gearshape"                          // 设置
	SymSpending  = "chart.bar"                          // 花费
	SymBigger    = "textformat.size.larger"             // 放大
	SymSmaller   = "textformat.size.smaller"            // 缩小
	SymStandard  = "textformat.size"                    // 标准大小
	SymStrip     = "rectangle.bottomthird.inset.filled" // 底下那排缩略图
	SymActual    = "1.magnifyingglass"                  // 实际大小
	SymPlayPause = "playpause"                          // 播放、暂停
	SymPlay      = "play.fill"                          // 播放
	SymPause     = "pause.fill"                         // 暂停
	SymWrap      = "text.word.spacing"                  // 折行
	SymSquares   = "checkerboard.rectangle"             // 深色方格
	SymOverview  = "square.grid.3x3"                    // 总览
	SymSound     = "speaker.wave.2"                     // 有声音
	SymMuted     = "speaker.slash"                      // 静音
	SymWave      = "waveform"                           // 一段声音
	SymFill      = "arrow.up.left.and.arrow.down.right" // 铺满窗口
	SymUnfill    = "arrow.down.right.and.arrow.up.left" // 收回右栏
	SymPoint     = "quote.bubble"                       // 指着一处说
	SymQuote     = "text.quote"                         // 指着的一段
	SymRegion    = "rectangle.dashed"                   // 圈一处，圈过的一块
	SymMarking   = "rectangle.inset.filled"             // 正在圈
)

// FileIcon 是一个文件的图标，按扩展名。画文件的地方都用它，同一个文件到哪都是同一个图标。
func FileIcon(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown", ".txt", ".log", ".rtf", ".doc", ".docx", ".pages":
		return SymText
	case ".pdf":
		return SymPDF
	case ".csv", ".tsv", ".xls", ".xlsx", ".numbers":
		return SymSheet
	case ".key", ".ppt", ".pptx":
		return SymDeck
	case ".png", ".jpg", ".jpeg", ".heic", ".gif", ".webp", ".tiff", ".svg":
		return SymPhoto
	case ".mp4", ".m4v", ".mov":
		return SymFilm
	case ".mp3", ".m4a", ".wav", ".aac", ".aiff", ".aif", ".caf":
		return SymWave
	case ".go", ".js", ".ts", ".py", ".swift", ".sh", ".toml", ".json", ".yaml", ".yml", ".xml", ".sql":
		return SymCode
	case ".html", ".htm":
		return SymBrowser
	case ".zip", ".gz", ".dmg":
		return SymArchive
	}
	return SymFile
}
