package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type reviewComment struct {
	id        int
	file      string
	side      editor.DiffSide
	startLine int // 0-based inclusive
	endLine   int // 0-based inclusive
	snippet   string
	body      string
}

type reviewDraft struct {
	file      string
	side      editor.DiffSide
	startLine int
	endLine   int
	snippet   string
	body      string
	editID    int // 0 for new comment, >0 when editing an existing one
	focus     bool
}

func (a *app) reviewDisplayPath(path string) string {
	if path == "" {
		return ""
	}
	if a.root != "" {
		if rel, err := a.relativePath(a.root, path); err == nil && rel != "" && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(path)
}

func extractDiffSnippet(diff *editor.DiffState, r editor.DiffLineRange) string {
	if diff == nil {
		return ""
	}
	buf := diff.New
	prefix := "+"
	if r.Side == editor.DiffOld {
		buf = diff.Old
		prefix = "-"
	}
	if buf == nil {
		return ""
	}
	count := buf.LineCount()
	if count == 0 {
		return ""
	}
	start := max(0, min(r.Start, count-1))
	end := max(start, min(r.End, count-1))
	if end-start > 20 {
		end = start + 20
	}
	var lines []string
	for i := start; i <= end; i++ {
		lines = append(lines, prefix+buf.Line(i))
	}
	return strings.Join(lines, "\n")
}

// attachDiffReviewHooks wires MyGo's native gutter + button and inline
// annotation rendering onto a DiffState for file.
func (a *app) attachDiffReviewHooks(tab *fileTab, filePath string, diff *editor.DiffState) {
	if diff == nil {
		return
	}
	display := a.reviewDisplayPath(filePath)
	if tab != nil && tab.diffFile == "" {
		tab.diffFile = display
	}
	diff.LineSelection = true
	diff.OnGutterButton = func(r editor.DiffLineRange) {
		a.startDiffReviewDraft(display, diff, r)
	}
	diff.RenderAnnotation = func(c *ui.Context, ann editor.DiffAnnotation) {
		a.renderDiffReviewAnnotation(c, ann)
	}
	a.syncDiffAnnotations(display, diff)
}

func (a *app) startDiffReviewDraft(file string, diff *editor.DiffState, r editor.DiffLineRange) {
	start, end := r.Start, r.End
	if end < start {
		start, end = end, start
	}
	a.reviewDraft = &reviewDraft{
		file:      file,
		side:      r.Side,
		startLine: start,
		endLine:   end,
		snippet:   extractDiffSnippet(diff, editor.DiffLineRange{Side: r.Side, Start: start, End: end}),
		focus:     true,
	}
}

// syncDiffAnnotations builds the DiffAnnotation slice for file so saved
// comments and the active draft appear directly under their diff lines.
func (a *app) syncDiffAnnotations(file string, diff *editor.DiffState) {
	if diff == nil {
		return
	}
	display := a.reviewDisplayPath(file)
	if diff.OnGutterButton == nil {
		diff.LineSelection = true
		diff.OnGutterButton = func(r editor.DiffLineRange) {
			a.startDiffReviewDraft(display, diff, r)
		}
		diff.RenderAnnotation = func(c *ui.Context, ann editor.DiffAnnotation) {
			a.renderDiffReviewAnnotation(c, ann)
		}
	}
	var anns []editor.DiffAnnotation
	editingID := 0
	if a.reviewDraft != nil && a.reviewDraft.editID > 0 {
		editingID = a.reviewDraft.editID
	}
	for _, rc := range a.reviewComments {
		if rc.file != display || rc.id == editingID {
			continue
		}
		anns = append(anns, editor.DiffAnnotation{
			Side:   rc.side,
			Line:   rc.endLine,
			Height: 74,
			Key:    rc.id,
		})
	}
	if d := a.reviewDraft; d != nil && d.file == display {
		anns = append(anns, editor.DiffAnnotation{
			Side:   d.side,
			Line:   d.endLine,
			Height: 110,
			Key:    "draft",
		})
	}
	diff.Annotations = anns
}

func reviewLineLabel(side editor.DiffSide, start, end int) string {
	prefix := "L"
	if side == editor.DiffOld {
		prefix = "旧 L"
	}
	if start == end {
		return fmt.Sprintf("%s%d", prefix, start+1)
	}
	return fmt.Sprintf("%s%d-%d", prefix, start+1, end+1)
}

func (a *app) commitReviewDraft() {
	d := a.reviewDraft
	if d == nil {
		return
	}
	body := strings.TrimSpace(d.body)
	if body == "" {
		// Allow empty body to collect the referenced code snippet alone.
		body = "请检查此处改动。"
	}
	if d.editID > 0 {
		for i := range a.reviewComments {
			if a.reviewComments[i].id == d.editID {
				a.reviewComments[i].body = body
				break
			}
		}
	} else {
		a.reviewCommentSeq++
		a.reviewComments = append(a.reviewComments, reviewComment{
			id:        a.reviewCommentSeq,
			file:      d.file,
			side:      d.side,
			startLine: d.startLine,
			endLine:   d.endLine,
			snippet:   d.snippet,
			body:      body,
		})
	}
	a.reviewDraft = nil
}

func (a *app) deleteReviewComment(id int) {
	a.reviewComments = slices.DeleteFunc(a.reviewComments, func(c reviewComment) bool {
		return c.id == id
	})
	if a.reviewDraft != nil && a.reviewDraft.editID == id {
		a.reviewDraft = nil
	}
}

func (a *app) renderDiffReviewAnnotation(c *ui.Context, ann editor.DiffAnnotation) {
	p := a.colors()
	if key, ok := ann.Key.(string); ok && key == "draft" {
		d := a.reviewDraft
		if d == nil {
			return
		}
		ui.Column(c).Fill().Padding(8, 12).Gap(6).Background(p.card).
			Border(1, p.accent).Radius(6).Children(func() {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				title := "添加审查批注"
				if d.editID > 0 {
					title = "编辑审查批注"
				}
				ui.Text(c, title).FontSize(11).FontWeight(650).TextColor(p.accent)
				ui.Text(c, reviewLineLabel(d.side, d.startLine, d.endLine)).Font("monospace").FontSize(10.5).TextColor(p.muted)
				ui.Spacer(c)
				ui.Text(c, "Enter 保存 · Esc 取消").FontSize(10).TextColor(p.muted)
			})
			input := ui.TextInput(c.Key("review-draft"), &d.body).FillWidth().Height(28).Padding(2, 8).
				Placeholder("输入审查意见（留空则仅收集该代码片段）…").Label("审查批注")
			if d.focus {
				input.Focus()
				d.focus = false
			}
			if input.Shortcut(0, ui.KeyEscape) {
				a.reviewDraft = nil
				return
			}
			submitted := input.Submitted()
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, "取消").Height(24).Clicked() {
					a.reviewDraft = nil
					return
				}
				if ui.PrimaryButton(c, "保存批注").Height(24).Clicked() || submitted {
					a.commitReviewDraft()
					return
				}
			})
		})
		return
	}
	id, ok := ann.Key.(int)
	if !ok {
		return
	}
	var found *reviewComment
	for i := range a.reviewComments {
		if a.reviewComments[i].id == id {
			found = &a.reviewComments[i]
			break
		}
	}
	if found == nil {
		return
	}
	comment := *found
	ui.Column(c).Fill().Padding(6, 12).Gap(4).Background(p.wash).
		Border(1, p.edge).Radius(6).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "审查批注").FontSize(10.5).FontWeight(650).TextColor(p.accent)
			ui.Text(c, reviewLineLabel(comment.side, comment.startLine, comment.endLine)).Font("monospace").FontSize(10).TextColor(p.muted)
			ui.Spacer(c)
			if smallIconButton(c, pencilIcon, "编辑批注", p) {
				a.reviewDraft = &reviewDraft{
					file:      comment.file,
					side:      comment.side,
					startLine: comment.startLine,
					endLine:   comment.endLine,
					snippet:   comment.snippet,
					body:      comment.body,
					editID:    comment.id,
					focus:     true,
				}
			}
			if smallIconButton(c, trashIcon, "删除批注", p) {
				a.deleteReviewComment(comment.id)
			}
		})
		ui.Text(c, comment.body).FontSize(12).TextColor(p.text).SingleLine().Ellipsis("…").Tooltip(comment.body)
	})
}

// formatReviewComments renders all collected review comments into a structured
// prompt suitable for an ACP Agent conversation, a terminal agent, or clipboard.
func formatReviewComments(comments []reviewComment) string {
	if len(comments) == 0 {
		return ""
	}
	var out strings.Builder
	for i, rc := range comments {
		if i > 0 {
			out.WriteString("\n\n")
		}
		lineRange := fmt.Sprintf("%d", rc.startLine+1)
		if rc.endLine > rc.startLine {
			lineRange = fmt.Sprintf("%d-%d", rc.startLine+1, rc.endLine+1)
		}
		if len(comments) > 1 {
			fmt.Fprintf(&out, "%d. ", i+1)
		}
		fmt.Fprintf(&out, "%s:%s\n", rc.file, lineRange)
		if strings.TrimSpace(rc.snippet) != "" {
			out.WriteString("```diff\n")
			out.WriteString(rc.snippet)
			if !strings.HasSuffix(rc.snippet, "\n") {
				out.WriteByte('\n')
			}
			out.WriteString("```\n")
		}
		out.WriteString(rc.body)
	}
	return out.String()
}

func (a *app) sendReviewCommentsToAgent() {
	if a.reviewDraft != nil && strings.TrimSpace(a.reviewDraft.body) != "" {
		a.commitReviewDraft()
	}
	if len(a.reviewComments) == 0 {
		a.message, a.messageKind = "当前没有待发送的审查批注。", "info"
		return
	}
	formatted := formatReviewComments(a.reviewComments)
	count := len(a.reviewComments)
	if strings.TrimSpace(a.chat.state.input) != "" {
		a.chat.state.input = strings.TrimRight(a.chat.state.input, "\n") + "\n\n" + formatted
	} else {
		a.chat.state.input = formatted
	}
	a.chat.state.caretPending = len(a.chat.state.input)
	a.reviewComments = nil
	a.reviewDraft = nil
	a.showRightPanel("agent")
	if tab := a.chatActive(); tab != nil {
		a.openChatTab(tab)
	}
	a.message, a.messageKind = fmt.Sprintf("已将 %d 条审查批注填入 Agent 对话框。", count), "success"
}

func (a *app) sendReviewCommentsToTerminal() {
	if a.reviewDraft != nil && strings.TrimSpace(a.reviewDraft.body) != "" {
		a.commitReviewDraft()
	}
	if len(a.reviewComments) == 0 {
		a.message, a.messageKind = "当前没有待发送的审查批注。", "info"
		return
	}
	formatted := formatReviewComments(a.reviewComments)
	count := len(a.reviewComments)
	if t := a.currentTerminal(); t != nil && t.term != nil {
		t.term.Paste(formatted)
		a.reviewComments = nil
		a.reviewDraft = nil
		a.showTerminal()
		a.message, a.messageKind = fmt.Sprintf("已将 %d 条审查批注粘贴到终端（未自动回车）。", count), "success"
		return
	}
	mygo.Clipboard.WriteText(formatted)
	a.message, a.messageKind = fmt.Sprintf("当前未打开终端，已将 %d 条审查批注复制到剪贴板。", count), "info"
}

func (a *app) copyReviewComments() {
	if a.reviewDraft != nil && strings.TrimSpace(a.reviewDraft.body) != "" {
		a.commitReviewDraft()
	}
	if len(a.reviewComments) == 0 {
		a.message, a.messageKind = "当前没有审查批注可复制。", "info"
		return
	}
	formatted := formatReviewComments(a.reviewComments)
	mygo.Clipboard.WriteText(formatted)
	a.message, a.messageKind = fmt.Sprintf("已复制 %d 条审查批注到剪贴板。", len(a.reviewComments)), "success"
}

func (a *app) clearReviewComments() {
	a.reviewComments = nil
	a.reviewDraft = nil
	a.message, a.messageKind = "已清空全部审查批注。", "info"
}

// addEditorReviewComment opens a modal to attach a review comment for the
// selected lines (or current line) of the active file editor.
func (a *app) addEditorReviewComment() {
	f := a.active()
	if f == nil || f.state == nil || f.diff != nil {
		a.message, a.messageKind = "请先打开一个代码文件。", "info"
		return
	}
	sel := f.state.Selection()
	startPos := f.state.Buffer.Pos(sel.Start())
	endPos := f.state.Buffer.Pos(sel.End())
	startLine, endLine := startPos.Line, endPos.Line
	if endLine < startLine {
		startLine, endLine = endLine, startLine
	}
	var snippetLines []string
	for i := startLine; i <= endLine && i < f.state.Buffer.LineCount() && i-startLine <= 20; i++ {
		snippetLines = append(snippetLines, " "+f.state.Buffer.Line(i))
	}
	a.editorReviewPrompt = &reviewDraft{
		file:      a.reviewDisplayPath(f.path),
		side:      editor.DiffNew,
		startLine: startLine,
		endLine:   endLine,
		snippet:   strings.Join(snippetLines, "\n"),
	}
}

func (a *app) editorReviewPromptView(c *ui.Context, p palette) {
	if a.editorReviewPrompt == nil {
		return
	}
	open := true
	d := a.editorReviewPrompt
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(480).Padding(18).Gap(10).Children(func() {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "添加审查批注").FontSize(15).FontWeight(650).Grow(1)
				ui.Text(c, d.file+":"+reviewLineLabel(d.side, d.startLine, d.endLine)).
					Font("monospace").FontSize(10.5).TextColor(p.muted).SingleLine().Ellipsis("…")
			})
			input := ui.TextInput(c, &d.body).FillWidth().Placeholder("输入审查意见（留空则仅收集代码片段）…").AutoFocus()
			submitted := input.Submitted()
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, "取消").Clicked() {
					open = false
				}
				if ui.PrimaryButton(c, "添加到审查列表").Clicked() || submitted {
					body := strings.TrimSpace(d.body)
					if body == "" {
						body = "请检查这段代码。"
					}
					a.reviewCommentSeq++
					a.reviewComments = append(a.reviewComments, reviewComment{
						id:        a.reviewCommentSeq,
						file:      d.file,
						side:      d.side,
						startLine: d.startLine,
						endLine:   d.endLine,
						snippet:   d.snippet,
						body:      body,
					})
					a.message, a.messageKind = fmt.Sprintf("已添加审查批注（共 %d 条）。", len(a.reviewComments)), "success"
					open = false
				}
			})
		})
	})
	if !open {
		a.editorReviewPrompt = nil
	}
}

func (a *app) diffReviewToolbarControls(c *ui.Context, p palette) {
	if len(a.reviewComments) == 0 {
		return
	}
	label := fmt.Sprintf("发送 %d 条批注", len(a.reviewComments))
	btn := ui.ButtonBase(c).Height(24).Padding(0, 8).Radius(5).Gap(4).
		Background(p.selected).AlignItems(ui.Center).Label(label)
	if btn.Hovered() {
		btn.Background(p.edge)
	}
	btn.Children(func() {
		ui.Icon(c, agentIcon).Size(11, 11).TextColor(p.accent)
		ui.Text(c, label).FontSize(11).TextColor(p.text)
		ui.Icon(c, chevronDownIcon).Size(9, 9).TextColor(p.muted)
	})
	btn.Tooltip("将收集的 Diff 审查批注发送到 Agent、终端或剪贴板")
	btn.Menu(func(m *ui.Menu) {
		if m.Item("发送到 Agent 对话").Chosen() {
			a.sendReviewCommentsToAgent()
		}
		if m.Item("发送到终端（不自动回车）").Chosen() {
			a.sendReviewCommentsToTerminal()
		}
		if m.Item("复制到剪贴板").Chosen() {
			a.copyReviewComments()
		}
		m.Separator()
		if m.Item("清空全部批注").Chosen() {
			a.clearReviewComments()
		}
	})
}
