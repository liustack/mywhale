---
summary: '界面设计标准：要超过苹果自带应用，具体到结构、层级、菜单和快捷键、文字、撤销、手感、跟随系统、各种状态、做工，以及每一期怎么验收'
read_when:
  - 设计或改动任何界面、控件、菜单、快捷键、动效、文案之前
  - 拿不准一个功能该一直显示、按场景出现还是收起来的时候
  - 评审界面截图或录屏之前
---

# 界面设计标准

目标是超过苹果自带应用。分两步理解：苹果自带应用做到的，全部做到。它们没做到或做得不彻底的地方，我们做彻底（见最后一节）。

苹果原文逐字照录，链接都是 developer.apple.com。标「我们的判断」的是综合几条原文得出的。

## 0. 怎么用

原则是权衡用的工具，不是逐条套的公式。每加一样东西都在向用户要时间、注意力和信任，所以先问「能不能不加」。

> "Every feature you add to your product, asks something of the person using it. It asks for their time, their attention, and their trust." "So choosing what to build, is often a matter of deciding what not to include."
> [WWDC26 Principles of great design](https://developer.apple.com/videos/play/wwdc2026/250/)

## 1. 有主见：替用户做选择

> "Aim to provide default settings that give the best experience to the largest number of people." "Minimize the number of settings you offer."
> [Settings](https://developer.apple.com/design/human-interface-guidelines/settings)

1. 每件事给一个对大多数人最好的默认，直接能用。
2. 能自己判断的不问。非问不可时一次只问一件事。
3. 和某头鲸鱼有关的选项放在那头鲸鱼旁边，不进设置。设置只放很少改的全局项。
4. 改鲸鱼的做法靠对话，不靠表单。

## 2. 层级和渐进式披露

> "Simplicity isn't minimalism. Aim for a focused, useful experience that keeps the important things close by and lets the others fall away."
> [Design principles](https://developer.apple.com/design/human-interface-guidelines/design-principles)

功能分三层露出：

| 层 | 放什么 | mywhale 里是什么 |
| --- | --- | --- |
| 一直看得见 | 主任务最常用的那一小部分 | 鲸鱼列表、对话、输入框、等你处理的数量 |
| 到了场景才出现 | 作用在某个对象上的动作，放在对象旁边 | 鲸鱼在干活时才有停止。有待审批时才有批准和拒绝。有长活时才有长活栏 |
| 主动打开才有 | 高级的、很少用的 | 记忆页、例行任务页、技能、花费明细、设置 |

不设「专业模式」开关。主任务最常用的不藏，不把功能全收进一个地方假装简洁。

## 3. 菜单栏、工具栏、快捷键

> "Make every toolbar item available as a command in the menu bar." "Excluding commands from the menu bar, even infrequently used or advanced commands, risks making them difficult for everyone to find."
> [Toolbars](https://developer.apple.com/design/human-interface-guidelines/toolbars)，[The menu bar](https://developer.apple.com/design/human-interface-guidelines/the-menu-bar)

1. 菜单栏是全集：所有命令都在菜单栏里。不可用时置灰，不隐藏。
2. 工具栏是精选：分组不超过三个，主操作只有一个，放在右端。设置按钮不进工具栏。
3. 快捷键只给最常用的命令，不改系统标准快捷键，同类软件已有约定的沿用。
4. 只靠悬停才出现的控件，必须在菜单栏或右键菜单里有同样的入口。

约定的快捷键：

| 键 | 做什么 |
| --- | --- |
| Cmd+K | 搜索和跳转 |
| Cmd+N | 新鲸鱼 |
| Cmd+1 到 9 | 切到第几头鲸鱼 |
| Cmd+句点 | 让当前鲸鱼停下 |
| Cmd+F | 在这条对话里找 |
| 上箭头（输入框为空时） | 改上一句 |
| Cmd+Return / Cmd+Delete | 批准 / 拒绝眼前这张审批 |
| Cmd+Option+S / Cmd+Option+I | 收起左栏 / 右栏 |
| Cmd+逗号 | 设置 |

另有一个随时唤出窗口的全局快捷键，用户能改。

## 4. 内容优先，层级靠布局

> "Instead of relying on decoration, hierarchy should be expressed through layout and grouping."
> [WWDC25 Get to know the new design system](https://developer.apple.com/videos/play/wwdc2025/356/)

> "Use Liquid Glass effects sparingly." "Don't use Liquid Glass in the content layer."
> [Materials](https://developer.apple.com/design/human-interface-guidelines/materials)

1. 对话是主角，控件浮在上面，让位于内容。
2. 层级靠位置、顺序、分组和留白，不靠底色、边框、阴影堆出来。
3. 标题栏和工具栏合成一体。红绿灯落在侧边栏里，不压住任何控件。
4. 材质跟着系统这一代走：侧边栏和浮在对话上的工具栏用系统的玻璃材质，对话内容不用。
5. 窗口失去焦点时，侧栏材质、选中色、按钮一起变灰，和「邮件」一致。
6. 三栏：左边鲸鱼列表，中间对话，右边可收起的侧栏。窗口变窄时先收右栏，再收左栏。

## 5. 文字

> "A well-designed experience removes the unnecessary, with every element earning its place."
> [Design principles](https://developer.apple.com/design/human-interface-guidelines/design-principles)

> "A specific button title like 'Erase,' 'Convert,' 'Clear,' or 'Delete' helps people understand the action they're taking."
> [Alerts](https://developer.apple.com/design/human-interface-guidelines/alerts)

1. 每个字都要回答用户此刻的一个问题，回答不了就删。
2. 同一个动作在整个产品里只用一个词。词表见 [philosophy.md](philosophy.md)。
3. 按钮写具体动词和对象，不写「确定」「好」。
4. 界面里不出现解释型文案（「我将」「这里会」），帮助文本和空状态除外。
5. 会话、上下文、压缩、令牌这些词不上界面。

## 6. 敢试靠撤销，少打断

> "Avoid displaying alerts for common, undoable actions, even when they're destructive."
> [Alerts](https://developer.apple.com/design/human-interface-guidelines/alerts)

1. 能撤销的操作不弹确认框。删一条记忆、撤掉一次整理、取消一件长活，都是做完给一个能撤销的提示条。
2. 只有收不回的才确认：删一头鲸鱼，清空全部记忆。
3. 鲸鱼要做有后果的事，先把要做什么亮出来，人批准后才做。审批卡片的默认按钮是拒绝。

## 7. 引导

> "Ideally, people can understand your app or game simply by experiencing it, but if onboarding is necessary, design a flow that's fast, fun, and optional."
> [Onboarding](https://developer.apple.com/design/human-interface-guidelines/onboarding)

1. 打开就能说话。第一屏就是主鲸鱼和一个输入框。
2. 非做不可的设置往后推，到用到时再问。系统权限也在第一次用到时再要，并说明为什么。
3. 没装 DeepSeek Harness 或没登录，是唯一挡在前面的一步，一屏说清下一步点哪里。

## 8. 手感

这一节是「我们的判断」，依据苹果 WWDC18《Designing Fluid Interfaces》的做法。

**响应**

- 按下的那一帧就有反馈，不等松开。
- 消息一发出就出现在对话里，不等引擎回话。它有三种状态：发送中、已送达、没发出去（可重试）。
- 等待超过 1 秒要说清正在做什么。鲸鱼的工具活动默认折成一行，能展开。

**动效**

- 默认用不回弹的弹簧。只有带着手势速度的动作（拖、甩）才回弹。
- 所有动效都能中途打断和反向，从屏幕上当前的位置接着走，没有跳变。
- 东西从哪来回哪去。右栏从右边进就从右边出，弹层从触发它的按钮长出来。
- 拖拽松手时，手的速度交给弹簧接着走。
- 滚到头是有阻尼的回弹，不是硬停。

**对话**

- 流式回复时文字不跳。你在底部时自动跟随，往上翻了就不抢滚动位置。
- 回看历史时，上面加载旧消息，眼前内容一个像素不动。离开底部后出现「回到最新」，带未读条数。
- 能跨多条消息拖选，复制带格式。
- 每头鲸鱼各留一份没发出去的草稿。

**启动**

- 重开应用，窗口位置、选中的鲸鱼、滚动位置、草稿都回到上次的样子。

## 9. 跟随系统

- 字体用系统字体，中文落到苹方。图标用 SF Symbols，同一行里尺寸和线宽一致。
- 深色和浅色、强调色、文字大小、减弱动态效果、降低透明度、增强对比度，全部跟着系统设置走，切换时立刻生效。
- 减弱动态效果时，位移和弹簧换成淡入淡出，不是关掉反馈。
- 中文输入法组字、听写、表情面板、查询、翻译、朗读在输入框和消息里都能用。
- 产物能用空格键快速预览，能直接拖到访达和别的应用。
- VoiceOver 能读完整一轮对话并完成一次审批。流式回复按句读，不逐字打断。新卡片出现时播报。
- 不碰鼠标能完成全部主要操作。

## 10. 每种状态都要设计

每一种都要有画面，并写明用户下一步点哪里：没有消息、鲸鱼在想、在干活、在等你、被卡住、做完了、断网、没装 DeepSeek Harness、登录过期、额度用完、模型出错、记忆暂时不可用。

鲸鱼的头像就是它的状态。列表里扫一眼就知道哪头在忙、哪头在等你。

## 11. 做工

> "Care about every detail." "Quality sets the tone."
> [Design principles](https://developer.apple.com/design/human-interface-guidelines/design-principles)

1. 颜色、字号、圆角、间距、弹簧参数只在 `theme` 包里定义一次。同一种控件只有一种高度、圆角和颜色。界面代码里不写死数值。
2. 一行里的文字和图标对齐到同一条中线。
3. 中英混排的间距、行首行尾的标点、代码和中文的基线，出样张逐项核对。
4. 交付前用 2 倍截图逐处核对，不拿缩略图下结论。

## 12. 比苹果自带应用多做的

「信息」「备忘录」「邮件」是对照物。下面这些它们没做或没做彻底，我们要做到：

| 项 | 怎么验 |
| --- | --- |
| 每一个动效都能中途打断反向 | 录屏逐帧，相邻两帧的位移没有突变 |
| 每一个操作都有键盘路径 | 拔掉鼠标走完全部主要操作 |
| 重开后连滚动位置和草稿都还在 | 强杀应用再打开，对比截图 |
| 长对话不掉帧 | 一千条消息，流式回复加滚动，每帧耗时低于 8 毫秒 |
| 每种出错状态都告诉你下一步 | 第 10 节的状态逐个截图 |
| AI 做的事都能对账 | 每张完成卡片点得开证据，每次主动行为点得回来由 |

## 13. 每一期怎么验收

1. 界面逻辑用 mygo 的无窗口测试跑，外观用基准截图比对，浅色深色各一套。
2. 每个动效录屏，慢放逐帧看。
3. 开着 VoiceOver 走一遍这一期的主流程。
4. 和「信息」「备忘录」并排截 2 倍图，列出看得出差别的地方，逐条消掉。
5. 重跑一遍旧的主流程：发消息、流式、停止、审批、重启接着聊。

## 14. 加一个控件或一句字之前，过一遍

1. 它服务的是不是主任务？不是就别放在一直看得见的地方。
2. 它该在哪一层？
3. 菜单栏里有没有它的入口？有没有键盘路径？
4. 能不能给个默认值，不问用户？
5. 能撤销吗？能撤销就别弹确认。
6. 每个字都有用吗？同一个动作是不是用了同一个词？
7. 数值是不是从 `theme` 取的？
8. 它动起来能被打断吗？减弱动态效果时是什么样？
