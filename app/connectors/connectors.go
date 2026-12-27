// Package connectors 是连接器：接到鲸鱼手上的外面的工具，还有内置的浏览器、日历和提醒事项。
// 这里有界面需要的数据和动作。
//
// 密钥只能往里写。读出来的 Value 里，标着密钥的那几格永远是空的，存回去时空着就是不改。
package connectors

import "time"

// Transport 是怎么连。
type Transport string

const (
	Program Transport = "stdio" // 这台电脑上的一个程序
	Web     Transport = "http"  // 一个网址
)

// Value 是给程序的一个环境变量，或者给网址的一个请求头。
type Value struct {
	Name   string
	Value  string
	Secret bool // 存在钥匙串里
}

// Definition 是怎么连一个外面的工具。
type Definition struct {
	Name      string // 鲸鱼叫它的短名，小写英文，新加时空着就由应用起一个
	Title     string // 给你看的名字
	Transport Transport
	Command   string // Program 才有，每个参数单独一格
	Args      []string
	URL       string // Web 才有
	Values    []Value
}

// Tier 是你让鲸鱼怎么用一个工具。
type Tier string

const (
	ToolOff    Tier = "off"    // 不给它
	ToolAsk    Tier = "ask"    // 每次用之前先问你，问的时候是一张审批卡片
	ToolDirect Tier = "direct" // 想用就用，不问
)

// Tool 是它带来的一个工具。
type Tool struct {
	Name     string
	Detail   string // 它自己的说明，多半是英文
	ReadOnly bool   // 它自己说这个工具什么都不改
	Tier     Tier   // 试连成功时，说自己只读的从 ToolDirect 起，别的从 ToolAsk 起
	Aside    bool   // 是跟着整组一起关的，整组拨回来它也回来。单独关的不是
	Alone    bool   // 不跟着整组变，只能单独开关：浏览器里跑代码和传文件的那几个
}

// Trial 是试连的结果。没试成的不会交给任何鲸鱼。
type Trial string

const (
	Untried Trial = "untried" // 加了或改了以后还没试过
	Trying  Trial = "trying"  // 正在试，头一次可能要下载，几分钟都正常
	Works   Trial = "works"
	Broken  Trial = "broken" // 连不上，Why 说为什么
)

// Connector 是一个连接器。
type Connector struct {
	ID int64
	Definition
	Browser  bool  // 是内置的那个浏览器
	Diary    Diary // 是日历或提醒事项，别的空着
	Everyone bool  // 所有鲸鱼都有，除了单独关掉的
	Off      bool  // 整个关着，给了谁先记着。只有自带的有这个开关
	Trial    Trial
	Why      string // 连不上的原因，一句话
	Detail   string // 对方或系统给的原话，多半是英文，没有就空着
	Tools    []Tool // 上次试连时它有的
	Tried    time.Time
}

// Built 报告它是不是自带的，不是你接的。
func (c Connector) Built() bool { return c.Browser || c.Diary != "" }

// State 是一个连接器在一头鲸鱼那里的样子。好好的不写字，所以只有 Ready 能什么都不写。
type State string

const (
	Off     State = "off"
	Held    State = "held"    // 开了，还没试连成功，所以没给它。看 Connector.Trial 和 Why
	Empty   State = "empty"   // 开了，但是工具都被你关掉了
	Waiting State = "waiting" // 开了，还没轮到换上，或者还没听 dsh 说连上没有。要等鲸鱼都闲下来，再说一句话
	Ready   State = "ready"   // 连上了，Tools 全都能用
	Partly  State = "partly"  // 连上了，但是少了 Missing 那几个
	Lost    State = "lost"    // 给了它，这会儿没连上
)

// Use 是一个连接器在一头鲸鱼那里怎么样。
type Use struct {
	Connector, Whale int64
	Own              bool // 单独开过关过，不跟着所有鲸鱼
	State            State
	Why, Detail      string
	// Tools 是它此刻真的有的，照 dsh 说的算。刚关掉的那个在换上新设置之前还在里面。
	Tools   []string
	Missing []string
}

// Browser 是一头鲸鱼的浏览器，和打开之前该让你知道的事。
type Browser struct {
	On    bool
	State State
	Why   string // 用不了的原因
	// NoChrome 是 Google Chrome 和 Microsoft Edge 都没装，装好一个以后再试一次。
	NoChrome bool
	Trying   bool

	// 下面是事实，打开之前要说清。
	OwnProfile  bool // 鲸鱼有自己的一份资料，看不到你平时浏览器里的登录和历史
	StaysSigned bool // 你在它的窗口里登录过的网站，它一直登着，也就能用你的身份做事
	// Blocked 是关着的几个工具，在连接器里能打开。
	Blocked []string
	// Unasked 是你定成直接用的、能改东西的那几个，用之前不问你。空着就是要动手都先问你。
	Unasked []string
}

// Rack 是全部连接器。
type Rack interface {
	Connectors() []Connector // 照短名排
	// Watch 在连接器有变化，或者哪头鲸鱼连没连上有变化时叫一声 fn，可能来自任何协程。
	Watch(fn func()) (stop func())

	// Add、Update 存好就返回，接着自己去试连，看 Trial。
	Add(d Definition, everyone bool) (int64, error)
	Update(id int64, d Definition) error
	Delete(id int64) error
	// Try 现在试连一次，试完才返回，头一次可能要几分钟，不要在界面的协程上叫。
	// 连不上不算错，看 Trial 和 Why。
	Try(id int64) error
	// SetTool 定一个工具是哪一档，当场生效。正等着你点头的那一张卡片不受影响，关掉了的点了头也不会做。
	SetTool(id int64, tool string, tier Tier) error
	// SetTools 一次改一组：reads 是只看不改的那一组，不然是能改东西的那一组。单独关着的还关着，Alone 的不动。
	// 全关着的一组只能拨回 ToolAsk，跟着整组关的那些才回来。一步到 ToolDirect，或者没有能回来的，都不成。
	SetTools(id int64, reads bool, tier Tier) error
	SetForEveryone(id int64, on bool) error
	// SetForWhale 只管一头鲸鱼，比 SetForEveryone 说了算。和 SetForEveryone 一样的时候等于 Follow：
	// 拨回和大家一样，它就又跟着大家。
	SetForWhale(id, whale int64, on bool) error
	// Follow 收回一头鲸鱼单独的开关，它从此跟着 SetForEveryone 走。没单独设过的不变。
	Follow(id, whale int64) error
	// OfWhale 是一头鲸鱼此刻有哪些外面的工具，关着的连接器也在。
	OfWhale(whale int64) []Use

	Browser(whale int64) Browser
	// SetBrowser 管浏览器的开和关，不动给了谁。头一次给所有鲸鱼，会自己去试连。
	// 给谁和别的连接器一样，用 SetForEveryone、SetForWhale。
	SetBrowser(on bool) error
	// OldLogins 是还留着以前每头鲸鱼各登各的那几份登录，已经没有东西用它们。
	OldLogins() bool
	// TrashOldLogins 把它们移到废纸篓。
	TrashOldLogins() error
}
