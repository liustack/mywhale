---
summary: '怎么发一个版本：第一次准备什么，每次走哪几步，脚本查什么，出错怎么办，更新装到用户电脑上时发生什么'
audience: dev
order: 8
read_when:
  - 发版本之前
  - 改打包、签名、更新或数据库迁移的代码之前
  - 换随包的库，或者打包因为许可证停下的时候
  - 用户说更新装不上或装完打不开的时候
---

# 发布

推一个 `v<版本>` 的标签，GitHub 的机器跑 `make release`：打包、签名、公证、检查，传到 GitHub Releases 留成草稿。你下载草稿里的 DMG 试过，再一条命令公开。密钥放在仓库的 Secrets 里。在一台有证书的 Mac 上直接跑 `make release` 也行，是同一个脚本。第一个版本是 0.1.0（2026-12-28）。

```mermaid
flowchart LR
    tag["推 v0.1.0 标签"] --> ci["GitHub 的机器<br>make release"]
    ci --> draft["Releases 上的草稿"]
    draft --> try["下载 DMG，照清单试"]
    try --> pub["gh release edit --draft=false"]
    pub --> apps["装好的应用查到更新"]
```

## 第一次之前

GitHub 上发版要在仓库的 Secrets 里放六样，名字和隔壁 summono 的一样，多一个 `UPDATE_KEY`。只做一次，照着跑：

```bash
cd ~/projects/mywhale

# 1. 证书。先在「钥匙串访问」→「我的证书」里右键 Developer ID Application，
#    导出成 ~/Desktop/devid.p12，设一个密码。
base64 -i ~/Desktop/devid.p12 | gh secret set MAC_CERT_P12
gh secret set MAC_CERT_PASSWORD            # 粘贴刚设的密码
rm ~/Desktop/devid.p12

# 2. 公证。
gh secret set APPLE_ID                     # 公证用的 Apple ID
gh secret set APPLE_APP_SPECIFIC_PASSWORD  # account.apple.com →「登录与安全」→ App 专用密码
gh secret set APPLE_TEAM_ID                # 证书名字括号里那 10 位

# 3. 更新密钥。一辈子只做一次。
make update-key
security find-generic-password -s mywhale-update-key -w | gh secret set UPDATE_KEY
git add release/update-keys.pub
git commit -m "build(release): add the public update key"
git push

# 4. 看六个都在。
gh secret list
```

不带值的 `gh secret set` 会问你要，输入不显示，也不进命令历史。

`release/ci-keychain.sh` 在那台机器上建一个只活这一次的钥匙串，把这六样放进去，后面的脚本和在自己的 Mac 上一样找。那台机器用 `xcode-27`，因为操作电脑的小程序要 macOS 27.3 的 SDK。对应版本的 DeepSeek Harness 由流程自己装。

想先看那台机器编不编得出来：在 GitHub 的 Actions 里手动跑 release 这个流程。手动跑只打一个不带证书的包，不用密钥，什么都不上传。

在自己的 Mac 上发版要下面这些。缺了东西，`make release` 会一次列全并停下，什么都不动。

| 要什么 | 怎么来 |
| --- | --- |
| Developer ID Application 证书 | 在苹果开发者网站申请，装进钥匙串。有好几个时用 `SIGN_IDENTITY=<SHA-1>` 指定 |
| 公证凭据 | `xcrun notarytool store-credentials <名字>` 存进钥匙串。默认找 `swanslides-notary`，别的名字用 `NOTARY_PROFILE=` 指定 |
| 更新密钥 | `make update-key`，只做一次。公钥写进 `release/update-keys.pub`，要提交。私钥进钥匙串 |
| 应用图标 | `brand/mywhale.car`（分层的，macOS 26 起用）和 `brand/mywhale.icns`（更早的系统用），`brand/build.sh` 出图 |
| Swift 编译器 | 装 Xcode，或者 `xcode-select --install`。编访达右键菜单、操作电脑的和读写日历的小程序用，`make app` 也要。操作电脑的那个还要 macOS 27.3 以上的 SDK |
| 对应版本的 DeepSeek Harness | 操作电脑的小程序从它带的源码编，版本在 `cmd/computer/harness-version`。装在别处的用 `DSH_PACKAGE=<目录>` 指定。`make app` 也要 |
| GitHub 登录 | `gh auth login` |

下面三样，发出第一个版本以后就不好改了，先想清楚：

- **应用标识**（`release/Info.plist` 里的 `CFBundleIdentifier`）。装好的应用只收同一个标识的更新。
- **更新密钥。** 装好的应用只认它内置的公钥。私钥丢了，它们再也收不到更新，只能让用户重新下载。`make update-key` 之后马上备份：在「钥匙串访问」里找到 `mywhale-update-key`，把密码存进密码管理器。
- **更新地址**（`UPDATE_FEED`）。装好的应用只去它出厂时的那个地址查。

更新密钥放在登录钥匙串里时，这台 Mac 上用你的账号跑的程序都读得到。想更稳，就另建一个带密码的钥匙串，`make update-key` 和 `make release` 都带上 `UPDATE_KEYCHAIN=<文件>`，用之前解锁，用完锁上。

要换更新密钥：先发一个版本，`update-keys.pub` 里新旧两行公钥都写上，用旧私钥签。等用户都装上它，再换新私钥签。

## 每次发版

1. 改 `release/version`。写成 `1.2.3`，只能往上加。
2. 写 `release/notes/<版本>/en.md` 和 `release/notes/<版本>/zh-Hans.md`，两份都要有。用户在更新提示里看到的是界面那种语言的一份，GitHub 的 Releases 页上两份都放，英文在前。写他会感觉到的变化，不写改了哪些代码。
3. 有迁移数据库的改动，拿一份真实的旧数据试一遍升级。迁移发出去以后不能再改，只能往后加。
4. 跑 `make check`、`make test-update`（用真证书签的小应用走一遍换包和退回）、`make test-memory`、`make test-page`、`make test-browser`。
5. 提交，推到 GitHub。
6. 打标签并推上去：`git tag v<版本> && git push origin v<版本>`。标签和 `release/version` 对不上，流程会停。公证要等苹果几分钟。
7. 流程跑完，Releases 里多一个草稿。下载里面的 DMG，拖进「应用程序」，打开用一下。照 [testing.md](testing.md) 的「要用签过名的包在真机上验」走一遍。
8. 公开：`gh release edit v<版本> --draft=false --latest`。公开之前装好的应用看不到它。

试出毛病就删掉草稿和标签（`gh release delete v<版本> --cleanup-tag`），改好了从第 5 步再来，版本号不用变。

在自己的 Mac 上发：第 6 步换成 `make release NO_UPLOAD=1`（打包、签名、公证，不上传），第 7 步看 `dist/<版本>/` 里的 DMG，第 8 步换成 `make release UPLOAD_ONLY=1`（把第 6 步的东西重新查一遍再上传，要求还停在同一个提交上）。公开时 GitHub 会建出标签，推标签的那条流程跟着起来，用 `gh run cancel <编号>` 取消它。不取消它也只会停在「这个版本已经在 GitHub 上」，不会再传一份。

发完之后，打开一个装着上一版的应用，点「检查更新」，确认更新成功、鲸鱼和对话都在。

## 脚本查什么

下面任何一条不满足就停下，不上传：

- 包从一个提交打出来，没有没提交的改动，提交已经在 GitHub 上。脚本关掉 `go.work`，只按入库的 `go.mod` 编。`go.mod` 要是从隔壁目录取模块，那个目录也不能有没提交的改动，用的哪个提交记在 `dist/<版本>/modules.txt`。mygo 现在取的是 GitHub 上 `liustack/mygo` 的一个提交，不走这条。
- 版本号在 GitHub 上还没有（草稿也算），并且高于已发布的最新版。
- 应用里只有五个程序：主程序，`Contents/Helpers/mywhale`（给鲸鱼的命令），`Contents/Helpers/MyWhale Computer Use.app`（操作电脑），`Contents/Helpers/MyWhale Calendar and Reminders.app`（日历和提醒事项），`Contents/PlugIns/FinderMenu.appex`（访达右键菜单）。都用 Developer ID 签名，开了强化运行时，带苹果的时间戳。除了给鲸鱼的命令，都查过不能被别的程序调试。
- 后四个先签，应用最后签。应用的签名盖着它们，签完应用再动里面的，签名就对不上。
- 访达右键菜单带着沙盒权限，标识是应用的标识加 `.finder`，版本号和应用一样。差一样访达就不加载，而且什么都不说。
- 操作电脑的小程序标识是应用的标识加 `.computer`，签名里写的也是它，版本号和应用一样，对应的 dsh 版本和 `cmd/computer/harness-version` 一样。系统的授权跟着标识和签名走，这两样发出去以后不能改，改了用户要重新允许。
- 读写日历的小程序标识是应用的标识加 `.calendar`，规矩同上。它还要带着日历的权限声明（`cmd/calendar/entitlements.plist`），少了系统不问用户就直接不让。里面写着只有这个应用叫得动它，空着的不发。
- Gatekeeper（macOS 打开应用前的检查）认可应用和 DMG 都公证过。公证票据附在上面，断网也能打开。
- 版本号真的进了程序。
- 应用里每一样别人的东西，许可证都在致谢里（见「别人的东西和许可证」）。
- zip 和 DMG 都没超过大小上限，现在是 31 MB（`release/release.sh` 里的 `BUDGET_MB`）。要调高就在提交里写明理由。
- zip 里的应用和查过的那个一模一样，更新信息照装好的应用那套查法验过。

上传时先在 GitHub 上建草稿，文件传齐了再公开，所以装好的应用不会读到指向空文件的更新信息。GitHub 的流程停在草稿上（`DRAFT_ONLY=1`），等人试过再公开。在自己的 Mac 上 `UPLOAD_ONLY=1` 是传齐了接着公开，因为那时已经试过了。

## 出错了

| 情况 | 怎么办 |
| --- | --- |
| 公证没通过 | 看 `dist/<版本>/notary-app-log.json`（DMG 是 `notary-dmg-log.json`），苹果在里面写了哪个文件、什么原因 |
| 上传到一半断了 | GitHub 上会留下一个草稿。删掉它，再跑 `make release UPLOAD_ONLY=1` |
| GitHub 的流程红了 | 点开看是哪一步。说缺哪个名字的，是那个 Secret 没设。改好以后删掉标签和草稿，重新推标签 |
| 发出去的版本有问题 | 马上改好，发一个更高的版本号。装好的应用不收比自己旧的版本，把旧版重新标成最新没有用 |
| 还没修好，先不想让人更新 | 在 GitHub 上把有问题的版本改回草稿。已经装上的不受影响 |

## 平时打包

| 命令 | 得到什么 |
| --- | --- |
| `make app` | 只能在这台电脑上用的应用（`dist/<版本>/MyWhale.app`），不要证书。开发版，不查更新 |
| `make release TRIAL=1` | 真的签名和打包，不公证，不能上传。改完打包脚本用它试。要证书、更新密钥和两种语言的发布说明 |
| `make helpers` | 只编给鲸鱼的命令，放进 `build/helpers/`，`go run ./cmd/mywhale` 时用它 |

入口程序在别处时用 `MAIN=<目录>`。能从外面改的变量都列在 `release/release.sh` 开头。默认只出苹果芯片版，`ARCH=amd64` 能打出 Intel 版，但一次发版只带一种芯片。

## 别人的东西和许可证

打包时 `release/licenses` 把许可证拼成一份文本，用户在「帮助」菜单的「致谢」里打开。`make app` 打的包也有，直接 `go run` 的没有，那一项是灰的。

- Go 模块从编好的两个程序里读，没有手写的清单。每个用到的包，从它所在的文件夹往上找到模块的根，一路的许可证和声明都收，声明里指到的别处的许可证也收。Go 自己的也在里面。
- 不是 Go 的库从 `page/build/lib` 和 `connector/chrome/lib` 收，操作电脑的小程序用到的从 `cmd/computer/licenses` 收，一个库一个文件夹，里面要有许可证。放在别处的看不到，新加一处要在 `release/release.sh` 里再写一个 `-libraries`。
- 找不到许可证的，GPL、AGPL、LGPL、SSPL 这类要求更多的，还有它不认得的，都停下来说是哪个。认许可证只看标题和几句固定的话。
- 停下来以后先想能不能不用它。看过原文确实能带的，写进 `release/licenses/main.go` 的 `excused`，带上理由，理由会印在致谢里。现在一个都没有。

## 换随包的库

`mywhale page build` 带的库在 `page/build/lib`，和许可证放在一起，照作者发布的原样，不改。换 three.js 的版本：

1. 用 `npm pack three` 取包，在临时文件夹里解开。
2. 换掉 `page/build/lib/three` 里的每一个文件，包括 `LICENSE`。附件在包的 `examples/jsm`，它们互相引的也要带上。
3. 改 `page/build/library.go` 的 `ThreeVersion`。对不上时测试会红。
4. 跑 `go test ./page/build` 和 `make test-page`，看一眼例子的截图。

## 换浏览器用的 Playwright

鲸鱼的浏览器靠 Playwright 操作，两个包照 npm 上发布的原样放在 `connector/chrome/lib`，随应用带上，用户那里什么都不下载。版本是定死的，换版本要重新试过：

1. 用 `npm pack @playwright/mcp@<版本>` 和它 `package.json` 里写的那个 `playwright-core` 取包，换掉 `lib` 里的两个 `.tgz`。许可证从包里抄出来放在旁边，哪个对哪个看 `playwright_test.go`。
2. 改 `connector/chrome/playwright.go` 的文件名和校验值，校验值用 `npm view <包>@<版本> dist.integrity` 查。对不上时测试会红。
3. 看一遍它的工具清单有没有新的、改名的。新的要在 `app/connectors/tools.go` 起名字，能改东西的要想清楚归哪一类。
4. 跑 `go test ./connector/...` 和 `make test-browser`，再照 [testing.md](testing.md)「要看着窗口验的：浏览器」走一遍。

## 更新装到用户电脑上时

代码在 `update` 目录，取舍写在 `update/doc.go`。升级数据库在 `db/upgrade.go`。

1. 应用每天查一次更新信息，有新版就在后台下载。用户可以关掉自动检查。更新信息的签名、下载的大小和内容、版本号、应用标识、开发者签名，有一样不对就不装。
2. 界面上怎么说，看是谁在查。
   - 应用自己查的：查和下载都不出声，下载好了右上角多一颗「更新」，菜单里「检查更新…」变成「重启更新…」，不打断。
   - 用户点了「检查更新…」：主窗口正中马上开一张小窗口，在查、已经是最新的、发现了哪一版和改了什么、下载到哪、下载好了，都说在这一张上，没成也说在这里，能再试。「收起」以后缩成右上角那一颗，点它又回来。
   - 点「重启更新」后，等手上的支线和对话做完才退出，那张小窗口写在等谁，能取消。没点的话，下次打开应用时先装好再开窗，用户推迟了或关了自动检查就不装。
3. 应用退出后，一个辅助程序把新旧两个应用一步对调。任何时刻断电，那里都是一个完整的应用。
4. 新版第一次打开时，先备份数据库再升级它。备份不成就不升级。
5. 新版的窗口出来了才算成功，底下一条提示说更新到了哪一版，点「看看」是这一版改了什么。说明跟着程序走（`release/notes` 编了进去），不联网也有，以后点「检查更新…」也看得到。在窗口出来之前崩溃、打不开或升级数据库失败，辅助程序把数据和旧版一起放回去，重新打开旧版，并告诉用户一次。退回过的版本不会再自动装。

数据库的备份留最近三份。最近一次更新的记录在更新目录的 `helper.log`。
