package i18n

// P3Features holds labels for the request editor.
type P3Features struct {
	EditorFind          string
	EditorFindHint      string
	EditorReplace       string
	EditorReplaceOne    string
	EditorReplaceAll    string
	EditorCase          string
	EditorFoldAll       string
	EditorUnfoldAll     string
	EditorFoldLine      string
	EditorUnfoldLine    string
	EditorMatches       string
	EditorWord          string
	EditorWrap          string
	EditorPrevMatch     string
	EditorNextMatch     string
	EditorCloseFind     string
	EditorReplaceToggle string
	EditorMatchCount    string
	EditorDropFiles     string
	EditorDropHint      string
	EditorFileAttached  string
}

var p3Zh = P3Features{
	EditorFind:          "查找",
	EditorFindHint:      "查找内容",
	EditorReplace:       "替换",
	EditorReplaceOne:    "替换当前",
	EditorReplaceAll:    "全部替换",
	EditorCase:          "区分大小写",
	EditorFoldAll:       "折叠块",
	EditorUnfoldAll:     "全部展开",
	EditorFoldLine:      "折叠 %s（第 %d 行）",
	EditorUnfoldLine:    "展开 %s（第 %d 行）",
	EditorMatches:       "匹配",
	EditorWord:          "全词匹配",
	EditorWrap:          "自动换行",
	EditorPrevMatch:     "上一处",
	EditorNextMatch:     "下一处",
	EditorCloseFind:     "关闭搜索",
	EditorReplaceToggle: "展开替换",
	EditorMatchCount:    "%d/%d",
	EditorDropFiles:     "拖拽或选择文件上传",
	EditorDropHint:      "支持将本地文件附加到当前请求体",
	EditorFileAttached:  "已附加文件",
}

var p3En = P3Features{
	EditorFind:          "Find",
	EditorFindHint:      "Find what",
	EditorReplace:       "Replace",
	EditorReplaceOne:    "Replace",
	EditorReplaceAll:    "Replace All",
	EditorCase:          "Match Case",
	EditorFoldAll:       "Fold Blocks",
	EditorUnfoldAll:     "Unfold All",
	EditorFoldLine:      "Collapse %s (line %d)",
	EditorUnfoldLine:    "Expand %s (line %d)",
	EditorMatches:       "Matches",
	EditorWord:          "Whole Word",
	EditorWrap:          "Wrap lines",
	EditorPrevMatch:     "Previous match",
	EditorNextMatch:     "Next match",
	EditorCloseFind:     "Close search",
	EditorReplaceToggle: "Toggle replace",
	EditorMatchCount:    "%d/%d",
	EditorDropFiles:     "Drop or Choose File to Upload",
	EditorDropHint:      "Attach local files directly to the request body",
	EditorFileAttached:  "File attached",
}
