# 应用图标

把做好的图标放在这里，文件名 `AppIcon.icns`。发布脚本会把它放进应用，并在 `Info.plist` 里写上。

- 没有这个文件时，`make app` 照样能打出应用，用系统的默认图标。`make release` 会停下。
- 从一张 1024×1024 的 PNG 做 `.icns`：用 `sips` 缩出 16、32、128、256、512 各一倍和两倍的尺寸，放进 `AppIcon.iconset`，再跑 `iconutil -c icns AppIcon.iconset`。
