# mywhale（给 AI agent 的项目说明）

## 目标

mywhale 是装在自己电脑上的 Mac 应用，给已经拿 AI 干正事的人用。里面有几头「鲸鱼」：主鲸鱼什么都接，其余每头鲸鱼守一个目标，比如发 1.4、三月底去东京。它们记得住，交代了就去做，你不在时也会动。底下干活的是 DeepSeek Harness（`dsh`）。

整个产品为一件事服务：少花用户和鲸鱼的注意力，少换上下文。东西按目标聚在一头鲸鱼那里，要用户定的事就地能定，不让他为了一件事跳来跳去。做任何功能和界面，先问它让用户多换了几次地方、多想了几件事。见 [docs/internals/principles.md](docs/internals/principles.md)「人和鲸鱼的注意力都有限」。

它不是聊天框的壳，没有「新建对话」。鲸鱼不是职能角色，没有写手、译员，也不拿一群鲸鱼模拟公司。产品怎么想的见 [docs/start/philosophy.zh-CN.md](docs/start/philosophy.zh-CN.md)。

实验项目，MIT 开源，发到了 0.1.2。

## 优先级

两个目标冲突时按这个顺序：不悄悄出错 > 不失忆 > 不碰别人的东西 > 手感和做工 > 简单 > 包体小。靠后的不能换掉靠前的。详见 [docs/internals/principles.md](docs/internals/principles.md)。

## 硬约束

每条的理由和重议条件见 [docs/internals/decisions.md](docs/internals/decisions.md)。

**技术**

- 只支持 DeepSeek Harness，不为别的 agent 留抽象层。
- 主程序（引擎和界面）用 Go，不用 cgo。界面用 egoist/mygo 的原生界面。桌面技术不用 Tauri、Electron，不走网页。系统规定必须另做的东西（Finder 扩展这类）用系统要的语言写，里面不放业务，只把事转交给主程序。
- 数据库只用 `github.com/liustack/sqlite`。
- 记忆和搜索永远不用向量检索，不下模型。只用 SQLite 的全文检索、BM25 和对原文的逐字查找。
- 先用 dsh 的官方入口和配置项。给不了的可以写插件，只用 dsh 文档里写明的插件接口，插件里不放业务。

**凭据和别人的东西**

- 不读、不存、不转发 dsh 的凭据。不动用户 `~/.dsh` 里的会话和配置，dsh 用我们自己的数据目录。
- 装着的技能在 `~/.agents/skills`，只读，不往 `~/.agents` 里写任何东西。
- 连接器的密钥只进钥匙串。不进数据库、日志、事件，也不交给 dsh。
- 应用自己不上传任何东西。dsh 的会话记录上传和遥测一律关掉。

**代码怎么分**

- 界面只调 `engine`，不直接碰数据库和 dsh。业务包之间互不引用，串起来的只有 `engine`。
- 丢了用户会察觉的状态，都存在我们自己的数据库里，不存在 dsh 的会话里。
- 给用户看的字只在 `locales/`，中英文都要有，代码里不写死，也不拿半句拼。引擎不产出句子，只给代号和数据。
- 颜色、字号、圆角、间距、动效参数只从 `theme` 取，界面代码里不写死数值。
- 内部模块之间靠类型和测试，不用兜底值防着彼此。只在真实边界（用户输入、dsh 进程、文件系统、网络）处理错误。没见过的状况停下来说，不悄悄继续。

**产品**

- 不做群聊，不做消息串。鲸鱼之间只有一来一回的转交。
- 不做成写代码的开发环境。文件能就地看、能说哪里不对，不做编辑器、文件树、代码改动审阅。开发工具里的做法可以借，条件是用在和代码无关的事上也成立。
- 没批准的动作不执行，没有证据的支线不显示成做完，花费到上限就停。守着这些的测试不许删，清单在 [docs/internals/testing.md](docs/internals/testing.md)。
- 界面上只用 [docs/internals/design.md](docs/internals/design.md)「叫法」里的词。代码里的包名和类型名不跟着改：支线是 `task`，自动化是 `routine`，目标是 `Duty`，归档是 `WrapUp`，转交是 `handoff`。

## 仓库现状

一个业务一个目录，它的引擎代码和测试在根目录下的同名包里，画面在 `app/<业务>`。做到哪一期、还差什么见 [docs/internals/roadmap.md](docs/internals/roadmap.md)，系统怎么搭、要加东西动哪几处见 [docs/internals/architecture.md](docs/internals/architecture.md)。

**业务包**（引擎这一边，都做好了）

| 目录 | 管什么 |
| --- | --- |
| `whale` | 鲸鱼、对话记录、草稿、底下的 dsh 会话 |
| `memory` | 记忆，来由怎么判，每一次改动 |
| `task` | 支线，阶段和证据 |
| `routine` | 自动化，哪一刻该跑 |
| `approval` | 审批和提问，一条命令会没掉什么 |
| `spend` | 花费流水和上限 |
| `artifact` | 产物，鲸鱼做出来或改过的文件 |
| `computer` | 替鲸鱼动手的小程序：放在哪、问它有哪些权限、让它去申请，哪些应用谁也不许动 |
| `calendar` | 给鲸鱼用的日历和提醒事项：问那个小程序，工具收什么、答什么，动手之前告诉用户要改哪一项。`calendar/calendartest` 是测试用的假日历 |
| `putback` | 支线动文件夹之前的原件，和把它们放回原样 |
| `page` | 鲸鱼做的网页打开来怎么样，每个文件最近一次的结论。`page/view` 是真的打开它的那一层，`page/build` 把网页和它用到的写进一个文件 |
| `skill` | 装在这台电脑上的技能怎么读、怎么抄给鲸鱼 |
| `connector` | 接给鲸鱼的外部工具，每次调用都从它这里转发，密钥放钥匙串。`connector/chrome` 是鲸鱼的浏览器 |

**把它们串起来的**

| 目录 | 管什么 |
| --- | --- |
| `engine` | 界面唯一能调用的入口。每头鲸鱼一个协程，另外管 dsh 进程、定时、通知 |
| `tools` | 给鲸鱼用的 29 个工具（本机 HTTP 上的两个 MCP 服务：一个常驻，一个用到时才载入） |
| `dsh` | `dsh web` 的协议和进程管理。`dsh/harness` 把它接到引擎要的接口上，`dsh/dshtest` 是测试用的假服务端 |
| `bundle` | 把系统要单独授权的小程序核对签名、放到应用包外面固定的一处 |
| `db` | 打开数据库、跑迁移，升级前备份，失败了放回去。全文索引怎么分词 |

**界面**

| 目录 | 管什么 |
| --- | --- |
| `app` | 窗口和画面，共用控件在 `app/kit`。`app/live` 让界面用上引擎，`app/fake` 是只看界面用的假数据 |
| `theme` | 颜色、字号、圆角、间距、动效参数，全应用只定义这一份 |
| `avatar` | 画鲸鱼头像，同一个种子永远是同一头 |
| `locales` | 界面上的每一句话，英文和简体中文各一份 JSON。`catalog_gen.go` 是生成的，改完 JSON 跑 `make generate` |
| `parity` | 原生对照台：同一组控件用系统的和我们的各画一遍，量出差多少。用法在 [parity/README.md](parity/README.md) |

**程序和发布**

| 目录 | 管什么 |
| --- | --- |
| `cmd/mywhale` | 程序入口，见下面「怎么跑」 |
| `cmd/whalekit` | 给鲸鱼在终端里用的命令，编出来也叫 `mywhale`。`go run` 主程序之前先 `make helpers`，不然鲸鱼没有它 |
| `cmd/finder` | 访达右键菜单里的「交给鲸鱼…」，用 Swift 写，只把选中的路径转交给主程序 |
| `cmd/computer` | 替鲸鱼动手和看屏幕的小程序「MyWhale Computer Use」。Swift 源码不在仓里，编的时候从装好的 dsh 里取，核对过再打一个小补丁，仓里只有算卡片摆在哪的 `GuideSpot.swift` 是我们写的。里面没有业务 |
| `cmd/calendar` | 替鲸鱼读写「日历」和「提醒事项」的小程序「MyWhale Calendar and Reminders」，用 Swift 写。问一句答一句就退出，里面没有业务 |
| `update` | 自动更新：查、下载、核对、换包、退回旧版。`update/updatetest` 是测试用的更新服务 |
| `release` | 打包、签名、公证、上传的脚本和模板 |
| `brand` | 应用图标的源文件和出图脚本 |
| `docs` | 入库文档，见下 |
| `scripts` | 管整个仓的脚本，见下 |

### 怎么跑

界面框架用我们自己打过补丁的 mygo：`go.mod` 把 `github.com/egoist/mygo` 换成 `github.com/liustack/mygo` 的 `mywhale-patches` 分支上的一个提交，克隆下来就能编。要改 mygo：在隔壁 `../mygo` 的 `mywhale-patches` 上提交，本地 `go work init . ../mygo` 先用着（`go.work` 不入库），推到 `liustack/mygo` 后用 `go mod edit -replace github.com/egoist/mygo=github.com/liustack/mygo@<提交>` 加 `go mod tidy` 换版本。

| 命令 | 得到什么 |
| --- | --- |
| `go run ./cmd/mywhale` | 真的应用，要装好并登录 DeepSeek Harness，会花额度，用的是你真的数据 |
| `go run ./cmd/mywhale -data <文件夹>` | 同上，数据放在别处 |
| `go run ./cmd/mywhale -gallery=false` | 真的应用，点文件走系统的快速查看，不带就在画廊里看。后面几条也能带 |
| `go run ./cmd/mywhale -fake` | 只看界面，数据是假的，平常的一天。`-fake=busy` 是各种状态都凑齐的一份。后面加 `-gallery`，每种文件都摆一个 |
| `go run -tags demo ./cmd/mywhale -harness fake -data <文件夹>` | 真引擎、真数据库，加一个假的 dsh。正式程序里没有这个假的 |

## 文档（`docs/`）

1. **目录和开头。** 给用应用的人看的放 `docs/start/`、`docs/guides/`、`docs/reference/`，`audience: user`。给开发这个项目的人看的放 `docs/internals/`，`audience: dev`。每篇开头要有 `summary`（这篇回答什么问题）、`audience`、`order`（在目录里排第几，不能重复，文件名不加数字）、`read_when`（什么时候该读）。给用户看的另有 `description`，写读完能做什么，英文 70 到 160 个字符，中文 25 到 80 个字，纯文字，不带反引号。每个目录有一个 `index.md`，写 `title`、`order`、`audience` 和一句话说这一组放什么。格式见 [scripts/docs-list.sh](scripts/docs-list.sh) 开头的说明。
2. **动手前跑 `make docs`**，按每篇的 read_when 挑要读的。新建之前先看有没有重叠的。提交前跑 `make check-docs`（`make check` 里也有），放错目录、缺字段、中文版过时、链接断了都会失败。
3. **过时的删掉，不归档**，git 历史留着。改了代码让哪篇文档不对了，同一次改掉。
4. **写给读者看。** 写结论和做法，不写推理过程和工作记录。
5. **用户文档中英一对，同一次提交。** 英文是 `<名字>.md`，中文 `<名字>.zh-CN.md` 放旁边，`index.md` 也一样。中文版开头的键和英文版相同（值翻译过来，`audience` 和 `order` 照抄），多一个 `translatedFrom`，值是 `scripts/doc-hash.sh <英文文件>` 打印的那串。英文一改这个值就对不上，改完中文再换成新值。中文版每个标题末尾写 `{#英文标题的 id}`，两种语言的锚点才一样。开发文档保持中文，不配另一种语言。
6. **文风。** 英文短而直接，用日常的词，不造词。中文不用分号，不用破折号作标点，用日常的词，不造词，代码、命令、参数、路径和英文版一字不差。带否定和条件的句子，翻完对着英文再读一遍。开发文档的中文也照这条。
7. **用人们会搜的词。** 用户文档的标题、`summary`、`description`、第一段和小标题，用人们搜这个问题时打的词，自然地写，不堆词。定标题前先查搜索联想：英文用 Google（`https://suggestqueries.google.com/complete/search?client=firefox&q=<词>`），中文用百度（`https://suggestion.baidu.com/su?wd=<词>&action=opensearch`）。没人搜的自造词最多出现一次，当别名提一下。
8. **新标题和 README 的行**，先把新旧并排给用户看过再用。
9. 架构图、流程图用 Mermaid 画，不用字符画。目录树照旧用文本。

开发文档各篇管什么：

- [philosophy.zh-CN.md](docs/start/philosophy.zh-CN.md)（给用户看的，英文版在旁边）：鲸鱼和目标是什么，做成怎么算，它不做什么，界面上用的词。写文案、给功能起名或下定义之前必读。
- [principles.md](docs/internals/principles.md)：承诺什么，两个目标冲突时先顾哪个，出错和打扰人的规矩，不做什么，一个改动怎么判断。
- [architecture.md](docs/internals/architecture.md)：进程、模块、数据怎么流转，从哪些入口进来，代码在哪，要加东西动哪几处。改引擎之前必读。
- [design.md](docs/internals/design.md)：界面设计标准和验收办法。做任何界面、控件、菜单、快捷键、界面文字之前必读。
- [decisions.md](docs/internals/decisions.md)：已定的事、理由、重议条件。
- [roadmap.md](docs/internals/roadmap.md)：要做什么、按什么顺序、每一期做到哪、对照业界哪一家。
- [testing.md](docs/internals/testing.md)：提交前跑什么，测试怎么写，哪些测试不许删。
- [release.md](docs/internals/release.md)：怎么发一个版本，更新装到用户电脑上时发生什么。改打包、更新、数据库迁移之前必读。
- [commit.md](docs/internals/commit.md)：提交规则。

## 已定决策

[docs/internals/decisions.md](docs/internals/decisions.md) 按领域记着已定的事。提议、质疑或列出待讨论的事之前，先读对应的一节。已定的事，除非它的重议条件发生了或用户提出，不再拿出来讨论。用户拍板当天写进去，有对应改动就放进同一个提交。决策不能只留在草稿目录里。

## 草稿目录

计划、设计稿、调研笔记、原始数据放 `.issues/<YYYY-MM-DD-主题>/`，同一件事放一个目录。具体待办和交接写在 `.issues/next.md`，新会话先读它。分期的规划在 [docs/internals/roadmap.md](docs/internals/roadmap.md)，是入库的，不在草稿目录另写一份。

草稿目录不入库（已写入 `.git/info/exclude`）。入库的代码、文档、脚本不引用它，文档里要指就说「草稿目录」（`make check` 守着）。定下来、要长期留的结论整理后写进 `docs/`。

## 写代码和提交

- 新行为和修 bug 先写会失败的测试，看它失败，再写实现。测试只测公开接口。
- 出了问题先找到根因再改，不用兜底值盖住。
- 提交前跑 `make check`。改了界面还要照 [docs/internals/design.md](docs/internals/design.md) 看过图，改了给鲸鱼的话或 dsh 的接法还要跑 `make test-dsh`（花额度）。
- 提交信息用 `<type>[scope]: <摘要>`，英文祈使句，72 个字符以内，末尾不加句号。一个提交只做一件事，按文件名添加，不用 `git add -A`。细则在 [docs/internals/commit.md](docs/internals/commit.md)。
- 文档和提交信息用大白话，不用分号和破折号。

## 品牌名

- 对外一律写 `MyWhale`，大驼峰，一个词，哪种语言都不翻：界面、菜单、窗口标题、应用包 `MyWhale.app`、安装盘、README、用户文档、对外文案。不写 Mywhale、My Whale。
- 机器认的照旧小写：命令 `mywhale`、`mywhale://` 链接、仓库名、目录、Go 模块和包名、程序文件名、钥匙串的服务名。开发文档和代码注释里说到产品两种都行。见 [docs/internals/decisions.md](docs/internals/decisions.md)「品牌名对外写 MyWhale」。
- 应用标识是 `com.liustack.mywhale`。首发以后不能再改。
- 里面的 agent 中文叫「鲸鱼」，英文叫 whale。第一头默认叫「小鲸」。「主鲸鱼」只在文档和代码里用，界面上不出现。
- 底下的程序对用户写全名 DeepSeek Harness，文档和代码里可以写 `dsh`。

## 脚本

- 管整个仓的脚本放根目录 `scripts/`，用短 shell 脚本，在 `Makefile` 里挂命令。现在有 `docs-list.sh`（`make docs`、`make check-docs`）、`check-drafts.sh`（`make check-drafts`）、`logged.sh`（把 `make test-dsh`、`make test-memory` 的输出留一份）和 `sign-helper.sh`（本机签系统要单独授权的小程序）。
- 一个业务自己的脚本留在自己的目录：发布的在 `release/`，图标的在 `brand/`。
- 复杂一点的用 Go 写，放在用它的那个目录里，像 `release/feed`、`parity`。不加 Python 和 Node 工具链。

| 命令 | 做什么 |
| --- | --- |
| `make check` | 提交前跑：文档检查、草稿引用检查、lint、带竞态检查的全部测试，要十来分钟以上 |
| `make helpers` | 编给鲸鱼的命令，开发时用。改了 `cmd/whalekit` 或 `page/build` 要重编 |
| `make computer` | 编出并签好操作电脑的小程序，开发时用。要装着它对应版本的 dsh |
| `make calendar` | 编出并签好日历和提醒事项的小程序，开发时用。改了 `cmd/calendar` 要重编 |
| `make generate` | 改了 `locales/*.json` 之后跑 |
| `make fmt` | 排版 |
| `make test-dsh` `make test-memory` | 用真的 dsh 跑，要登录，花额度 |
| `make test-update` | 用真证书跑更新测试，发版前必过 |
| `make app` `make release` | 打包，发版 |
