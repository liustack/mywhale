// Package folders 是你交给鲸鱼的文件夹：除了各自的那一个，它们还能改哪里的东西。
package folders

// Folder 是交出去的一个文件夹。交给一头就是交给全部鲸鱼，DeepSeek Harness 只有一份名单。
type Folder struct {
	Path   string
	Whales []int64 // 是经过哪几头交出去的，删掉一头，只经过它的那些也跟着收回
}

// Cabinet 是全部交出去的文件夹。
type Cabinet interface {
	Folders() []Folder
	Watch(fn func()) (stop func())
	// Add 经过一头鲸鱼交出一个文件夹。有鲸鱼在忙的话，等它们忙完才打开。
	Add(whale int64, path string) error
	// Remove 从所有鲸鱼那里收回。
	Remove(path string) error
	// Drop 只从一头鲸鱼那里收回，别的鲸鱼挂着的照旧。
	Drop(whale int64, path string) error
}
