<h1 align="center"><img src="brand/mywhale-banner.png" alt="MyWhale"></h1>

<p align="center"><b>A goal-driven personal agent.</b><br>
把心里的事跟一头鲸鱼说。<br>
它把目标记在心上，不声不响地办到底。</p>

<p align="center">
  <a href="./README.md">English</a> ·
  <a href="#进展">进展</a> ·
  <a href="docs/start/philosophy.zh-CN.md">鲸鱼是什么</a> ·
  <a href="docs/internals/principles.md">原则</a> ·
  <a href="docs/internals/roadmap.md">规划</a>
</p>

<p align="center">
  <a href="https://x.com/liustack"><img src="https://img.shields.io/badge/follow-%40liustack-black?style=flat-square&logo=x&logoColor=white" alt="在 X 上关注 @liustack"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue?style=flat-square" alt="MIT 许可证"></a>
  <img src="https://img.shields.io/badge/Not%20backed%20by-Y%20Combinator-FF6600?style=flat-square&logo=ycombinator&logoColor=white" alt="没有 Y Combinator 投资">
</p>

心里挂着一件事：想让某个状态成真，或者想守住它。发 1.4，三月底去东京，每个月账对得上。聊天框帮你答一个问题，这件事还是你自己挂着。

MyWhale 是一个 Mac 应用，里面每头鲸鱼守一个目标。你只是说话，它记下目标、记住来龙去脉，该做的自己做，该问的才来问你。

> **还很早，是个实验。** 0.1.3 在 [Releases](https://github.com/liustack/mywhale/releases/latest) 里能下载，只支持 Apple 芯片的 Mac，要先装好并登录 DeepSeek Harness。哪些能用、哪些还没好，见[进展](#进展)。

## 哪些现在就能查

AI 说的话不能全信，介绍 AI 的 README 也一样。下面几条规则已经写成代码，每条都有测试，也都有管不到的地方。

| 你可能担心 | 怎么挡 | 挡不住什么 | 自己看 |
| :-- | :-- | :-- | :-- |
| 没做完，却说做完了 | 应用自己去看：文件在不在，是不是开工之后改的。拿不出凭据的，只标成「它说做完了」 | 文件写得好不好。这个还得你看 | [task_test.go](task/task_test.go) |
| 把它猜的、网上看来的，当成你说的记下来 | 它说「这是你说的」，应用会去聊天记录里找原话，找不到就不算。刚读过网页，它就不能改动你亲口说过的那些记忆 | 它隔了几轮再转述网页上的话，所以记忆旁边会放着原话，方便你核对 | [write_test.go](memory/write_test.go)、[whale_test.go](memory/whale_test.go) |
| 电脑睡了一觉，醒来把错过的活连做三遍 | 错过几次都只补一次，并记下错过了几次。过期太久的不补 | 电脑睡着的时候它干不了活 | [run_test.go](routine/run_test.go) |

它聊久了还记得多少，现在没有数字。打算每次发版前都考一遍：埋 20 个约定，经过几轮折腾，再看它答对几个。

## 用之前该知道的

- **只有 Mac 版。** Windows 和 Linux 第一版不做。
- **干活的是 DeepSeek Harness**，DeepSeek 自家的 AI 干活程序。你要先装好它，用自己的 DeepSeek 账号登录，模型用量算在你的账号上。不支持别家的。
- **聊天记录和记忆存在你的电脑上，但模型不在。** 你说的话会发给 DeepSeek 去处理。MyWhale 自己不上传任何东西。
- **你交给它的文件夹，它改文件、删文件不会逐次问你。** 越出这个范围才会先问。第一次用，给它一个丢了也不心疼的文件夹。
- **不做群聊，也不做指派任务的看板。** 你来是为了把一件事放下，不是为了多管几个人。
- **不打分，也不打卡。** 这里的目标不会变成进度条和催你的提醒。你看到的是事情在往前走，不是一张考核表。

这是个实验项目，和 DeepSeek 公司没有关系。

## 进展

0.1.3 签了名、过了公证，能自己更新。记忆、聊天记录、支线、自动化、审批和花费记账都写好了并有测试。鲸鱼开的支线做完了、或到了它约好的时间，它会自己接着做，花到每天的上限就停。让鲸鱼几天里自己把目标往前推，还在讨论。

想知道有新版本，在这个仓库点 Watch，选 Custom，再勾上 Releases，出新版时 GitHub 会通知你。每一期做什么、做到哪了，看[规划](docs/internals/roadmap.md)。

## 想看细一点

| 文档 | 写什么 |
| :-- | :-- |
| [鲸鱼是什么](docs/start/philosophy.zh-CN.md) | 为什么一头鲸鱼守一个目标，为什么没有「新建对话」 |
| [原则](docs/internals/principles.md) | 两件事冲突时先顾哪个，哪些事再划算也不做 |
| [决策](docs/internals/decisions.md) | 定下的每件事，为什么，什么情况下会改主意 |
| [架构](docs/internals/architecture.md) | 系统怎么搭，数据存在哪 |
| [界面设计标准](docs/internals/design.md) | 界面做到什么样才算过关 |

## 许可

[MIT](LICENSE)
