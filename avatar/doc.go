// Package avatar 给一个名字，画一头它自己的鲸鱼：圆角方框里一片水，水上浮着一头鲸。
//
// 同一个名字永远得到同一头。换状态、换尺寸不换长相。
//
//	p, err := avatar.New("小鲸", avatar.Options{State: avatar.Working, Size: 80})
//	svg := p.SVG(avatar.SVGOptions{Animated: true, Title: "小鲸"})
//
// # 存什么
//
// 存名字和版本号（新建时用 [Latest]）。画法以后会出新版本，
// 存着旧版本号的鲸鱼不会变样。Options.Version 不写永远等于 [V2]。
// 改名就会换脸。想让头像跟着鲸鱼走，拿不会变的编号当名字传进来。
//
// # 自己画
//
// 不想用 SVG 的话，照着 [Portrait] 画：裁成圆角方框（圆角是边长乘 [Corner]），
// 铺上 Top 到 Bottom 的背景，再从前往后填 Layers。坐标都在 0 到 [Canvas] 之间，
// 按实际大小等比缩放。Path.String 是标准的 SVG 路径数据，大多数绘图接口能直接读。
// 只用到路径填充和竖直渐变，没有裁剪、描边、模糊和文字。
//
// # 让它动
//
// Swims 为真的图层先绕 [Pivot] 转 Pose.Turn 度（正的是逆时针），再挪 Pose.X 和 Pose.Y。
// 同一头鲸鱼换状态时图层的数量、顺序和形状都不变，只有做完了会闭上眼睛，
// 所以界面把 Pose 从旧值过渡到新值，它就游过去了。
// Sway 不为空时叠一个正弦晃动。系统开了「减弱动态效果」就不理它，或者用 [Portrait.Still]。
//
// # 小尺寸
//
// Options.Size 传屏幕上的实际像素（二倍屏上 40 点就是 80）。
// 40 像素以内只留身体、肚皮、眼睛、角和水，88 像素以内去掉花纹，眼睛都会放大。
package avatar
