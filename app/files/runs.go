package files

import (
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
)

// runs 是打开就会跑起来、装东西或者改系统设置的那些后缀。它们不进快速查看，也不用默认应用打开，
// 只在访达里亮出来：鲸鱼写的东西要不要跑，不能靠点一下名字就算你同意。
// 快速查看自己带一颗「用某某打开」，进去了就绕过了这一条，所以连看都不进。
var runs = []string{
	".app", ".command", ".tool", ".terminal", // 应用，和终端里直接跑的
	".sh", ".zsh", ".bash", ".py", ".rb", ".pl", ".js", // 脚本
	".scpt", ".scptd", ".applescript", ".workflow", ".action", ".shortcut", // 自动化
	".pkg", ".mpkg", ".dmg", ".jar", // 安装包
	".fileloc", ".inetloc", ".webloc", // 指到别处的，那边是什么看不出来
	".mobileconfig", ".prefpane", // 改系统设置的
}

// papers 是常见的文稿、图和影音。别的文件带着可执行权限就当会跑起来，它们不算：
// 从 U 盘拷来的文件全都带着这个权限。
var papers = []string{
	".txt", ".md", ".rtf", ".pdf", ".csv", ".json", ".xml", ".html", ".htm", ".log",
	".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".pages", ".numbers", ".key",
	".png", ".jpg", ".jpeg", ".gif", ".heic", ".webp", ".tiff", ".svg",
	".mp3", ".m4a", ".wav", ".mp4", ".mov", ".zip",
}

func among(list []string, path string) bool {
	return slices.Contains(list, strings.ToLower(filepath.Ext(path)))
}

// launches 报告一个文件打开了会不会跑起来。path 是替身时要连它指着的那一个一起问。
func launches(path string, info fs.FileInfo) bool {
	return among(runs, path) || info.Mode().IsRegular() && info.Mode()&0o111 != 0 && !among(papers, path)
}
