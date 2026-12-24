// Package avatar 给一个名字，画一头独一无二的鲸鱼头像。
//
// 同一个名字永远得到同一头鲸鱼。换状态、换尺寸不换长相。
//
//	a, err := avatar.New("小蓝", avatar.Options{State: avatar.Working, Size: 64})
//	svg := a.SVG(avatar.SVGOptions{Animated: true, Title: "小蓝"})
//
// # 存什么
//
// 存名字和版本号（新建时用 [Latest]）。画法以后会出新版本，
// 存着旧版本号的鲸鱼不会变样。Options.Version 不写永远等于 [V1]。
// 改名就会换脸。想让头像跟着鲸鱼走，拿不会变的编号当名字传进来。
//
// # 自己画
//
// 不想用 SVG 的话，照着 [Avatar] 的结构画：先按 Frame 裁剪，再从前往后画 Parts。
// 每个部件先画 Shapes，再画 Children。坐标都在 0 到 [Canvas] 之间，
// 按实际大小等比缩放。Path.String 是标准的 SVG 路径数据，大多数绘图接口能直接读。
// 只用到路径、裁剪、线性渐变、径向渐变和圆头描边，没有模糊、滤镜和文字。
//
// # 让它动
//
// Avatar.Motions 写着哪个部件、改什么属性、按什么节奏。变换作用在整个部件上，
// 包括它的子部件，绕着 Part.Pivot 转和缩放。动效都从静止姿态出发再回来，
// 不播放时画面就是完整的。系统开了「减弱动态效果」就忽略 Motions，
// 或者用 [Avatar.Still]。平时只有偶尔眨眼，而且每头鲸鱼错开时间，一列头像不会一起动。
//
// # 小尺寸
//
// Options.Size 传屏幕上的实际像素（二倍屏上 32 点就是 64）。
// 24 像素以内只留剪影、肚皮、眼睛和状态标记，48 像素以内去掉喉褶、腮红这些细节。
package avatar
