package i18n

// Tabs holds the strings of the request tabs bar. Owned by that feature's PR.
type Tabs struct {
	Title          string
	New            string
	NewSymbol      string
	Close          string
	CloseSymbol    string
	CloseOthers    string
	CloseRight     string
	CloseSaved     string
	CopyURL        string
	CopyError      string
	AllTabs        string
	Count          string
	HiddenLeft     string
	HiddenRight    string
	ScrollLeft     string
	ScrollRight    string
	Duplicate      string
	DirtySymbol    string
	ConfirmTitle   string
	ConfirmDiscard string
	Discard        string
	Cancel         string
}

var tabsZh = Tabs{
	Title: "新标签页", New: "新建标签页", NewSymbol: "+",
	Close: "关闭", CloseSymbol: "×", CloseOthers: "关闭其他标签页", Duplicate: "复制标签页",
	CloseRight: "关闭右侧标签页", CloseSaved: "关闭已保存的标签页", CopyURL: "复制 URL", CopyError: "复制失败", AllTabs: "所有标签页",
	Count:       "当前 %d 个标签页",
	HiddenLeft:  "左侧隐藏 %d 个",
	HiddenRight: "右侧隐藏 %d 个",
	ScrollLeft:  "向左滚动标签页", ScrollRight: "向右滚动标签页",
	DirtySymbol: "●", ConfirmTitle: "放弃未保存的更改？",
	ConfirmDiscard: "此标签页有未保存的更改。关闭后将丢失这些更改。",
	Discard:        "放弃更改", Cancel: "取消",
}

var tabsEn = Tabs{
	Title: "New tab", New: "New tab", NewSymbol: "+",
	Close: "Close", CloseSymbol: "×", CloseOthers: "Close others", Duplicate: "Duplicate",
	CloseRight: "Close tabs to the right", CloseSaved: "Close saved tabs", CopyURL: "Copy URL", CopyError: "Copy failed", AllTabs: "All tabs",
	Count:       "%d tabs",
	HiddenLeft:  "%d hidden on the left",
	HiddenRight: "%d hidden on the right",
	ScrollLeft:  "Scroll tabs left", ScrollRight: "Scroll tabs right",
	DirtySymbol: "●", ConfirmTitle: "Discard unsaved changes?",
	ConfirmDiscard: "This tab has unsaved changes. Closing it will discard them.",
	Discard:        "Discard", Cancel: "Cancel",
}
