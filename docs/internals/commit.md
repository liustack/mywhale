---
summary: '提交信息怎么写，一个提交放什么，哪些文件不进提交'
audience: dev
order: 9
read_when:
  - 提交之前
---

# 提交

## 格式

`<type>[scope]: <祈使句摘要>`，摘要不超过 72 个字符，末尾不加句号，英文。破坏性变更用 `!` 或 `BREAKING CHANGE:` 脚注。

type 只用：`feat` `fix` `docs` `style` `refactor` `perf` `test` `build` `ci` `chore` `revert`。scope 用目录名：`dsh`、`whale`、`memory`、`task`、`routine`、`approval`、`engine`、`tools`、`theme`、`app`。

## 一个提交只做一件事

- 能单独验证，能单独回退。
- 行为变化和它的测试放在同一个提交。
- 纯重构、格式化不和行为变化混在一起。
- 拍板的决定写进 [decisions.md](decisions.md)，有对应改动就放进同一个提交。
- 不写含糊的摘要（如 WIP），不带无关的生成文件。

## 不进提交

- 草稿目录（见根 AGENTS.md）里的任何东西。
- 构建产物、截图、临时文件。
- 密钥和本机配置（`.env`、凭据文件）。

按文件名添加，不用 `git add -A` 或 `git add .`。
