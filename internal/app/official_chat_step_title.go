package app

import (
	"encoding/json"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// chatToolActivity mirrors process-activity.ts activity(name). The category is
// UI state, not model input; the message log stays unchanged.
func chatToolActivity(name string) string {
	switch {
	case name == "read":
		return "read"
	case name == "readImage":
		return "readImage"
	case name == "read_image":
		return "readImage"
	case name == "grep" || name == "glob" || strings.HasSuffix(name, "_inspect"):
		return "search"
	case name == "write":
		return "write"
	case name == "edit" || name == "apply_patch":
		return "edit"
	case name == "bash" || name == "pwsh" || name == "exec_command" || name == "write_stdin" || strings.HasPrefix(name, "terminal_"):
		return "commands"
	case name == "run_code":
		return "code"
	case name == "web_search":
		return "webSearch"
	case name == "web_fetch":
		return "webFetch"
	case name == "subagent" || strings.HasPrefix(name, "subagent_"):
		return "subagents"
	case name == "todo_write" || name == "create_goal" || name == "update_goal" || name == "get_goal":
		return "plan"
	case name == "ask_user_question" || name == "request_user_input":
		return "questions"
	default:
		return "tools"
	}
}

func chatStepIcon(activity string) string {
	switch activity {
	case "read", "readImage", "webFetch":
		return "browse-outline-regular"
	case "search":
		return "search-outline-regular"
	case "write", "edit":
		return "edit-outline-regular"
	case "commands":
		return "api-outline-regular"
	case "code":
		return "code-outline-regular"
	case "webSearch":
		return "globe-outline-regular"
	case "subagents":
		return "users-outline-regular"
	case "plan":
		return "checklist-outline-regular"
	case "questions":
		return "question-outline-regular"
	case "tools":
		return "sparkle-regular"
	case "context":
		return "context-injection-outline-regular"
	default:
		return "think-outline-regular"
	}
}

// chatToolDetail is process-activity.ts liveToolDetail: the first matching
// display field of the latest running call, normalized and bounded.
func chatToolDetail(tool *toolRecord) string {
	if tool == nil || len(tool.Args) == 0 {
		return ""
	}
	var args map[string]any
	if json.Unmarshal(tool.Args, &args) != nil {
		return ""
	}
	for _, key := range []string{
		"title", "description", "objective", "task", "task_name", "name", "question", "questions",
		"prompt", "message", "command", "cmd", "queries", "query", "pattern", "url", "uri",
		"file_path", "path", "target", "action", "status",
	} {
		raw, ok := args[key]
		if !ok {
			continue
		}
		var text string
		switch value := raw.(type) {
		case string:
			text = value
		case []any:
			allStrings := true
			parts := make([]string, 0, len(value))
			for _, item := range value {
				s, ok := item.(string)
				if !ok {
					allStrings = false
					break
				}
				parts = append(parts, s)
			}
			if allStrings {
				text = strings.Join(parts, ", ")
			}
		}
		text = strings.Join(strings.Fields(text), " ")
		if text == "" {
			continue
		}
		runes := []rune(text)
		if len(runes) > 160 {
			text = string(runes[:159]) + "…"
		}
		return text
	}
	return ""
}

func chatReasoningDetail(messages []transcriptMessage) string {
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m.Kind != "reasoning" || m.Text == "" {
			continue
		}
		text, hidden := reasoningDisplayText(m.Text)
		if hidden || text == "" {
			continue
		}
		summary := strings.TrimSpace(latestParagraphFirstLine(text))
		if summary == "" {
			summary = strings.TrimSpace(firstLineOf(text))
		}
		summary = strings.Join(strings.Fields(summary), " ")
		if summary != "" {
			runes := []rune(summary)
			if len(runes) > 160 {
				summary = string(runes[:159]) + "…"
			}
			return summary
		}
	}
	return ""
}

func lowerFirst(label string) string {
	r, size := utf8.DecodeRuneInString(label)
	if r == utf8.RuneError && size == 0 {
		return label
	}
	return string(unicode.ToLower(r)) + label[size:]
}

func chatStepDoneLabel(c *ui.Context, activity string) string {
	switch activity {
	case "read":
		return officialText(c, "已读取文件")
	case "readImage":
		return officialText(c, "已读取图片")
	case "write":
		return officialText(c, "已写入文件")
	case "search":
		return officialText(c, "已搜索代码")
	case "edit":
		return officialText(c, "修改了文件")
	case "commands":
		return officialText(c, "执行了命令")
	case "code":
		return officialText(c, "运行了代码")
	case "webSearch":
		return officialText(c, "已搜索网页")
	case "webFetch":
		return officialText(c, "已访问网页")
	case "subagents":
		return officialText(c, "已协调子智能体")
	case "plan":
		return officialText(c, "更新了计划")
	case "questions":
		return officialText(c, "向用户提出了问题")
	case "tools":
		return officialText(c, "已调用工具")
	case "context":
		return officialText(c, "已注入上下文")
	default:
		return officialText(c, "已完成分析")
	}
}

func chatStepActiveLabel(c *ui.Context, activity string) string {
	switch activity {
	case "read":
		return officialText(c, "正在读取文件")
	case "readImage":
		return officialText(c, "正在读取图片")
	case "write":
		return officialText(c, "正在写入文件")
	case "search":
		return officialText(c, "正在搜索代码")
	case "edit":
		return officialText(c, "正在编辑文件")
	case "commands":
		return officialText(c, "正在运行命令")
	case "code":
		return officialText(c, "正在运行代码")
	case "webSearch":
		return officialText(c, "正在搜索网页")
	case "webFetch":
		return officialText(c, "正在访问网页")
	case "subagents":
		return officialText(c, "正在协调子智能体")
	case "plan":
		return officialText(c, "正在更新计划")
	case "questions":
		return officialText(c, "等待你的操作")
	case "tools":
		return officialText(c, "正在调用工具")
	default:
		return officialText(c, "正在分析请求")
	}
}

func chatStepPrepareLabel(c *ui.Context, activity string) string {
	switch activity {
	case "read":
		return officialText(c, "准备读取文件")
	case "readImage":
		return officialText(c, "准备读取图片")
	case "write":
		return officialText(c, "准备写入文件")
	case "search":
		return officialText(c, "准备搜索代码")
	case "edit":
		return officialText(c, "准备编辑文件")
	case "commands":
		return officialText(c, "准备运行命令")
	case "code":
		return officialText(c, "准备运行代码")
	case "webSearch":
		return officialText(c, "准备搜索网页")
	case "webFetch":
		return officialText(c, "准备访问网页")
	case "subagents":
		return officialText(c, "准备协调子智能体")
	case "plan":
		return officialText(c, "准备更新计划")
	case "questions":
		return officialText(c, "准备提问")
	default:
		return officialText(c, "准备调用工具")
	}
}

func chatStepSeparator(c *ui.Context) (prefix, comma string) {
	language := officialLanguageID(c.Locale())
	switch {
	case language == "" || language == "zh":
		return "已", "，"
	case language == "ja":
		return "", "、"
	default:
		return "", ", "
	}
}

// chatStepTitle composes the visible title and leading glyph of a projected
// work-step group. Closed groups rank the tools by count and keep at most three
// categories; live groups use the latest running call and its detail when the
// policy asks for it. Pure context groups name injection without exposing the
// injected body.
func chatStepTitle(c *ui.Context, messages []transcriptMessage, closed, detail bool) (title, icon string) {
	if !closed {
		// A live header needs only the last running call. Avoid ranking all
		// previous calls and decoding their arguments on every animation frame.
		active := "thinking"
		var current *toolRecord
		for i := len(messages) - 1; i >= 0; i-- {
			tool := messages[i].Tool
			if tool != nil && (tool.Status == "running" || tool.Status == "preparing") {
				current, active = tool, chatToolActivity(tool.Name)
				break
			}
		}
		if current != nil && current.Status == "preparing" {
			title = chatStepPrepareLabel(c, active)
		} else {
			title = chatStepActiveLabel(c, active)
		}
		if detail {
			detailText := chatToolDetail(current)
			if detailText == "" && active == "thinking" {
				detailText = chatReasoningDetail(messages)
			}
			if detailText != "" {
				title += " · " + detailText
			}
		}
		return title, chatStepIcon(active)
	}
	counts := make(map[string]int)
	var order []string
	seenCalls := make(map[string]bool)
	allContext := len(messages) > 0
	for _, m := range messages {
		if m.Context == nil {
			allContext = false
		}
		if tool := m.Tool; tool != nil {
			key := tool.CallID
			if key == "" {
				key = m.ID
			}
			if !seenCalls[key] {
				seenCalls[key] = true
				activity := chatToolActivity(tool.Name)
				if counts[activity] == 0 {
					order = append(order, activity)
				}
				counts[activity]++
			}
		}
	}
	if allContext {
		counts = map[string]int{"context": len(messages)}
		order = []string{"context"}
	}
	sort.SliceStable(order, func(i, j int) bool { return counts[order[i]] > counts[order[j]] })
	leading := "thinking"
	if len(order) > 0 {
		leading = order[0]
	}
	icon = chatStepIcon(leading)
	if len(order) == 0 {
		return chatStepDoneLabel(c, "thinking"), icon
	}
	labels := make([]string, 0, min(3, len(order)))
	for i := 0; i < len(order) && i < 3; i++ {
		labels = append(labels, chatStepDoneLabel(c, order[i]))
	}
	prefix, comma := chatStepSeparator(c)
	switch len(labels) {
	case 1:
		title = labels[0]
	case 2:
		second := labels[1]
		if prefix != "" && strings.HasPrefix(labels[0], prefix) && strings.HasPrefix(second, prefix) {
			second = second[len(prefix):]
		}
		title = officialTemplate(c, "{first}并{second}", "first", labels[0], "second", lowerFirst(second))
	default:
		parts := make([]string, 0, len(labels))
		parts = append(parts, labels[0])
		for _, label := range labels[1:] {
			parts = append(parts, lowerFirst(label))
		}
		title = strings.Join(parts, comma)
		if len(order) > 3 {
			title = officialTemplate(c, "{title}等", "title", title)
		}
	}
	return title, icon
}
