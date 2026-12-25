# mywhale

装在自己电脑上的桌面应用。主鲸鱼什么都接，其余每头鲸鱼管一件事，底下干活的是 DeepSeek Harness（`dsh`）。只支持 dsh，界面用 egoist/mygo 的原生界面，全部是 Go，不用 cgo。

## 目录

按业务分目录，一个业务的引擎代码、界面、测试都在自己的目录里。

| 目录 | 管什么 |
| --- | --- |
| `cmd/mywhale` | 程序入口。`-fake` 只看界面，演的是平常的一天，`-fake=busy` 是各种状态都凑齐的那一份，`go run -tags demo ./cmd/mywhale -harness fake -data <文件夹>` 是真引擎真数据库加演的 dsh，正式程序里没有演的这份 |
| `dsh` | `dsh web` 的协议和进程管理。`dsh/dshtest` 是测试用的假服务端，`dsh/harness` 把它接到引擎要的接口上 |
| `db` | 打开数据库、跑迁移，升级前备份，失败了放回去 |
| `whale` | 鲸鱼、对话记录、底下的 dsh 会话 |
| `memory` | 记忆 |
| `task` | 长活 |
| `routine` | 例行任务 |
| `approval` | 审批和提问 |
| `skill` | 技能库，和技能落到鲸鱼文件夹里的样子 |
| `connector` | 接给鲸鱼的外部工具，密钥放钥匙串 |
| `engine` | 把上面串起来，界面唯一能调用的入口 |
| `tools` | 挂给 dsh 的工具（MCP 服务） |
| `avatar` | 按名字生成鲸鱼头像 |
| `theme` | 颜色、字号、圆角、间距、动效参数，全应用只定义这一份 |
| `app` | 窗口和界面。`app/live` 让界面用上引擎，`app/fake` 是只看界面用的假数据 |
| `locales` | 界面上的每一句话，英文和简体中文各一份 JSON。`catalog_gen.go` 是生成的，改完 JSON 跑 `make generate` |
| `update` | 自动更新：查、下载、核对、换包、退回旧版。`update/updatetest` 是测试用的更新服务 |
| `release` | 打包、签名、公证、上传的脚本和模板 |

界面只调用 `engine`，不直接碰数据库和 dsh。

## 文档（`docs/`）

动手之前先读对应的那份。

| 文档 | 写什么 | 什么时候读 |
| --- | --- | --- |
| [philosophy.md](docs/philosophy.md) | 鲸鱼是什么，用户要懂的概念和叫法 | 起名、下定义、写文案之前 |
| [principles.md](docs/principles.md) | 承诺什么，冲突时的顺序，不做什么 | 判断一个改动该不该做 |
| [decisions.md](docs/decisions.md) | 已定的事、理由、重议条件 | 提议或质疑任何做法之前 |
| [architecture.md](docs/architecture.md) | 系统怎么搭，数据怎么存，怎么接 dsh | 改引擎之前 |
| [design.md](docs/design.md) | 界面设计标准和验收办法 | 改任何界面之前 |
| [roadmap.md](docs/roadmap.md) | 要做什么、顺序、状态、对照谁 | 开始新的一期，或提议新功能之前 |
| [testing.md](docs/testing.md) | 提交前跑什么，测试怎么写 | 写测试和提交之前 |
| [release.md](docs/release.md) | 怎么发一个版本，更新装到用户电脑上时发生什么 | 发版本，或改打包、更新、迁移之前 |
| [commit.md](docs/commit.md) | 提交规则 | 提交之前 |

已定的事除非它的重议条件发生了或用户提出，不再拿出来讨论。用户拍板当天写进 `docs/decisions.md`，决定不能只留在草稿目录里。

## 规矩

- 草稿目录是 `.issues/`，不入库。入库的文件不引用里面的内容。定下来要长期留的结论整理后写进 `docs/`。手上具体的待办和交接写在草稿目录的 `next.md`。
- 新行为和修 bug 先写会失败的测试，看它失败，再写实现。测试只测公开接口。
- 颜色、字号、圆角、间距、动效参数只从 `theme` 取，界面代码里不写死数值。
- 给用户看的字放进 `locales/` 的目录，代码里不写死，也不拿半句拼。引擎不产出句子，只给代号和数据。
- 数据库只用 `github.com/liustack/sqlite`。
- 内部模块之间不做防御式兜底，靠类型和测试。只在真实边界（用户输入、dsh 进程、文件系统、网络）处理错误。
- 提交前跑 `make check`。提交信息用 `<type>[scope]: <摘要>`。
- 文档和提交信息用大白话，不用分号和破折号。
