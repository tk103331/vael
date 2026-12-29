package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func previewTestTab(t *testing.T, name, text string) (*app, *fileTab) {
	t.Helper()
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	f := &fileTab{path: a.joinPath(a.root, name), original: text, state: &editor.State{Buffer: editor.NewBuffer(text)}}
	a.tabs, a.selected = []*fileTab{f}, 0
	a.showDocumentPreview(f)
	return a, f
}

func TestImageCanvasGesturesAndShortcuts(t *testing.T) {
	a, f := previewTestTab(t, "image.svg", `<svg viewBox="0 0 800 600" xmlns="http://www.w3.org/2000/svg"><rect width="800" height="600" fill="red"/></svg>`)
	tt := ui.NewTester(a.view, 1140, 800)
	tt.Frame()
	r, ok := tt.Find("图片预览区")
	if !ok || r.W < 300 || r.H < 300 {
		t.Fatalf("canvas: %+v %s", r, a.message)
	}
	v := &f.viewport
	x, y := r.X+r.W/2+42, r.Y+r.H/2-25
	fit := v.fit()
	tt.Pinch(x, y, 2)
	if math.Abs(float64(v.zoom()-2*fit)) > .01 || math.Abs(float64(v.x+42)) > 1 || math.Abs(float64(v.y-25)) > 1 {
		t.Fatalf("pinch moved the anchor: %+v", v)
	}
	tt.Press(x, y)
	tt.Move(x+65, y+20)
	tt.Release(x+65, y+20)
	if v.x < 21 || v.y < 43 {
		t.Fatalf("drag: %+v", v)
	}
	tt.Scroll(x, y, 20, 25)
	if math.Abs(float64(v.x-3)) > 1 || math.Abs(float64(v.y-20)) > 1 {
		t.Fatalf("pan: %+v", v)
	}
	tt.HoldModifiers(ui.Cmd)
	tt.Wheel(x, y, 0, -50)
	tt.HoldModifiers(0)
	if v.zoom() <= 2*fit {
		t.Fatalf("wheel zoom: %+v", v)
	}
	tt.Advance(time.Second)
	tt.ClickAt(x, y)
	tt.ClickAt(x, y)
	if v.scale != 0 || v.x != 0 || v.y != 0 {
		t.Fatalf("double click did not fit: %+v", v)
	}
	if err := tt.Click("1:1"); err != nil || v.scale != 1 {
		t.Fatalf("native size: %+v %v", v, err)
	}
	font := a.fontSize
	a.zoomView(1)
	if v.scale != 1.25 || a.fontSize != font {
		t.Fatalf("shortcut: %+v", v)
	}
	a.zoomView(0)
	if v.scale != 0 || a.fontSize != font {
		t.Fatal("reset changed font")
	}
	if err := tt.Click("放大图片"); err != nil || v.zoom() <= fit {
		t.Fatalf("zoom button: %+v %v", v, err)
	}
	if err := tt.Click("适应窗口"); err != nil || v.scale != 0 {
		t.Fatal(err)
	}
	a.showDocumentSource(f, 0)
	a.zoomView(1)
	if v.scale != 0 || a.fontSize == font {
		t.Fatal("source editor did not regain zoom")
	}
	a.showDocumentPreviewInline(f)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("放大图片"); err != nil || v.scale == 0 {
		t.Fatalf("inline: %+v %v", v, err)
	}
}

func TestMarkdownDocumentSymbols(t *testing.T) {
	text := "---\ntitle: draft\n---\n\n# 一 **二**\n\n```md\n# Hidden\n```\n\nTitle\n-----\n\n### [Visible](url) ###\n"
	for _, src := range []string{text, strings.ReplaceAll(text, "\n", "\r\n")} {
		snapshot := editor.NewBuffer(src).Snapshot()
		got := documentSymbols("file.MD", snapshot)
		if len(got) != 3 || got[0].Name != "一 二" || got[0].Line != 5 || got[0].Kind != "H1" || got[1].Name != "Title" || got[1].Line != 11 || got[1].Kind != "H2" || got[2].Name != "Visible" || got[2].Line != 14 || got[2].Offset != strings.Index(snapshot.String(), "###") {
			t.Fatalf("headings: %+v", got)
		}
	}
}

func TestMarkdownOutlineKeepsPreviewAndFindsDuplicates(t *testing.T) {
	text := "# Intro\n\n## Again\n\n" + strings.Repeat("More content.\n\n", 60) + "## Again\n\n### Last\n"
	a, f := previewTestTab(t, "guide.md", text)
	tt := ui.NewTester(func(c *ui.Context) { c.DisableAnimations(); a.view(c) }, 1150, 640)
	if err := tt.Click("文档大纲"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("H3") {
		t.Fatal("missing outline")
	}
	if err := tt.Click("Last"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if f.view != viewMarkdown || f.markdown.scroll.Y < 300 {
		t.Fatalf("jump: %v %v", f.view, f.markdown.scroll.Y)
	}
	symbols := f.localSymbols()
	a.symbolJump(f, symbols[1])
	tt.Frame()
	if f.markdown.scroll.Y > 200 {
		t.Fatalf("first heading: %v", f.markdown.scroll.Y)
	}
	a.symbolJump(f, symbols[2])
	tt.Frame()
	if f.markdown.scroll.Y < 300 || f.state.CursorPos().Line != symbols[2].Line-1 {
		t.Fatalf("second heading: %v %v", f.markdown.scroll.Y, f.state.CursorPos())
	}
	f.state.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "# Changed\n"})
	tt.Frame()
	if !tt.HasText("Changed") {
		t.Fatal("outline did not follow edits")
	}
}

func TestMarkdownTaskEditsAreUndoable(t *testing.T) {
	text := "# Today\n\n```\n- [ ] ignore\n```\n\n- [ ] apple\n  - [X] banana\n"
	a, f := previewTestTab(t, "tasks.md", text)
	f.preview = true
	tt := ui.NewTester(a.view, 1000, 800)
	toggle := func(name string) {
		t.Helper()
		for _, el := range tt.AccessAll() {
			if el.Role == ui.RoleCheckBox && el.Name == name {
				r := el.Bounds
				tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
				tt.Frame()
				return
			}
		}
		t.Fatalf("missing task %q", name)
	}
	toggle("apple")
	want := strings.Replace(text, "[ ] apple", "[x] apple", 1)
	b := f.state.Buffer
	if f.preview || !b.Modified() || b.String() != want {
		t.Fatalf("first edit: %q", b.String())
	}
	toggle("banana")
	if b.String() != strings.Replace(want, "[X]", "[ ]", 1) {
		t.Fatal(b.String())
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if b.String() != want {
		t.Fatal("undo shortcut did not undo the last task edit")
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	if !b.Undo() || b.String() != want || !b.Undo() || b.String() != text {
		t.Fatal("undo failed")
	}
	f.state.ReadOnly = true
	f.toggleMarkdownTask(7, true)
	if b.String() != text || f.markdownOptions().OnTask != nil {
		t.Fatal("read-only task modified")
	}
}

func TestImageSplitFocusRoutesZoomToRightPane(t *testing.T) {
	a, f := previewTestTab(t, "right.svg", `<svg viewBox="0 0 40 40"><circle cx="20" cy="20" r="12"/></svg>`)
	left := &fileTab{path: a.joinPath(a.root, "left.go"), state: &editor.State{Buffer: editor.NewBuffer("package demo")}}
	a.tabs = []*fileTab{left, f}
	a.splitEditor()
	a.focusPaneOn(0)
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	if err := tt.Click("图片预览区"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.active() != f {
		t.Fatal("click did not focus image pane")
	}
	a.zoomView(1)
	if f.viewport.scale == 0 {
		t.Fatal("shortcut missed right pane")
	}
}

func TestMarkdownInlineNavigationAndTaskSave(t *testing.T) {
	a, queue := testDispatchApp(t)
	a.root = t.TempDir()
	const src = "# Intro\n\n> - [ ] nested\n\n## Destination\n"
	path := filepath.Join(a.root, "guide.md")
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	a.openFile(path)
	pumpUntil(t, queue, func() bool { return a.active() != nil })
	f := a.active()
	a.showDocumentPreviewInline(f)
	a.showRightPanel("outline")
	tt := ui.NewTester(a.view, 1420, 760)
	tt.Frame()
	// The same title is visible in the source, preview and outline.
	var row ui.Rect
	for _, el := range tt.AccessAll() {
		if el.Name == "Destination" && el.Bounds.X > row.X {
			row = el.Bounds
		}
	}
	if row.W == 0 {
		t.Fatal("missing outline entry")
	}
	tt.ClickAt(row.X+row.W/2, row.Y+row.H/2)
	tt.Frame()
	if !f.inlinePreview || !f.state.Focused() || f.state.CursorPos().Line != 4 {
		t.Fatalf("inline jump: %v %v %v", f.inlinePreview, f.state.Focused(), f.state.CursorPos())
	}
	for _, el := range tt.AccessAll() {
		if el.Role == ui.RoleCheckBox && el.Name == "nested" {
			r := el.Bounds
			tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			break
		}
	}
	if !f.state.Buffer.Modified() {
		t.Fatal("inline task did not edit buffer")
	}
	a.save()
	pumpUntil(t, queue, func() bool { return !f.saving })
	got, err := os.ReadFile(path)
	if err != nil || string(got) != strings.Replace(src, "[ ]", "[x]", 1) {
		t.Fatalf("saved: %q %v", got, err)
	}
}
