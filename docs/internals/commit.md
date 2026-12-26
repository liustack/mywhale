---
summary: '提交信息怎么写，一个提交放什么，哪些东西不进提交'
audience: dev
order: 9
read_when:
  - 提交之前
  - 拿不准一个改动该拆成几个提交的时候
---

# 提交

提交前跑 `make check`（其他要跑的见 [testing.md](testing.md)）。

## 格式

`<type>[scope]: <祈使句摘要>`。摘要用英文，不超过 72 个字符，末尾不加句号。破坏性变更用 `!` 或 `BREAKING CHANGE:` 脚注。

- type 只用：`feat` `fix` `docs` `style` `refactor` `perf` `test` `build` `ci` `chore` `revert`。
- scope 用目录名，比如 `engine`、`app`、`memory`、`tools`。

## 一个提交只做一件事

- 每个提交都能单独验证、单独回退。
- 行为变化和它的测试放在同一个提交。
- 纯重构、格式化不和行为变化混在一起。
- 拍板的决定写进 [decisions.md](decisions.md)，有对应改动就放进同一个提交。
- 不写含糊的摘要（如 WIP）。

## 不进提交

- 草稿目录（见根 AGENTS.md）里的东西。
- 构建产物、截图、临时文件、无关的生成文件。
- 密钥和本机配置（`.env`、凭据文件）。

按文件名添加，不用 `git add -A` 或 `git add .`。
