package chat

import "slices"

// Fresh 把一张空白页当成一条还没有主的对话。发出第一句，鲸鱼才有，话已经在它那里了。
// 没发成，话还在输入框里，再发一次就是再试一次。
type Fresh struct {
	Conversations
	// Text 是上次写了一半的。
	Text string
	// Begun 收到刚建好的那头。
	Begun func(whale int64)
	// Hang 把输入区里的文件夹挂到刚建好的那头的目标上。它们不随第一句发出去。
	Hang func(whale int64, folders []string)
}

// Entries 一条都没有。
func (Fresh) Entries(int64, int64, int) []Entry { return nil }

// Watch 没有什么会变。
func (Fresh) Watch(int64, int, func(Event)) ([]Entry, Pace, func()) { return nil, Resting, func() {} }

// Draft 是上次写了一半的，SaveDraft 不用记，跟着窗口的样子一起存。
func (f Fresh) Draft(int64) string    { return f.Text }
func (Fresh) SaveDraft(int64, string) {}

// Send 用这一句建一头鲸鱼。
func (f Fresh) Send(_ int64, d Draft) error {
	var folders []string
	d.Attachments = slices.DeleteFunc(slices.Clone(d.Attachments), func(a Attachment) bool {
		if a.Folder {
			folders = append(folders, a.Path)
		}
		return a.Folder
	})
	id, err := f.Begin(d)
	if err != nil {
		return err
	}
	f.Hang(id, folders)
	f.Begun(id)
	return nil
}
