package main

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"vael/internal/workspace"
)

type markdownPreviewState struct {
	scroll   ui.ScrollState
	target   int
	pending  bool
	sequence uint64
}

// Use the renderer's parser for Setext and ATX headings, inline markup,
// front matter and fences. Keep prose out of project-wide code searches.
func documentSymbols(path string, snapshot editor.Snapshot) []workspace.Symbol {
	text := snapshot.String()
	if !markdownExt(path) {
		return workspace.SymbolsInFile(path, text)
	}
	doc := parser.New(parser.Default | parser.ExtFrontmatter)
	doc.Set(text)
	var headings []workspace.Symbol
	for i := 1; i < doc.Len(); i++ {
		b := doc.Block(i)
		if b.Kind != parser.Heading {
			continue
		}
		name := strings.TrimSpace(parser.PlainText(doc.Inlines(i)))
		if name == "" {
			continue
		}
		headings = append(headings, workspace.Symbol{
			Path: path, Kind: "H" + strconv.Itoa(b.Level), Name: name, Offset: b.Start, Line: snapshot.LineOf(b.Start) + 1, Column: 1,
		})
	}
	return headings
}

// Slugs cannot distinguish repeated headings. Address the parsed block
// by its source offset for outline jumps, leaving ordinary links alone.
func (a *app) jumpMarkdownPreview(f *fileTab, symbol workspace.Symbol) bool {
	if !markdownExt(f.path) || !(f.view == viewMarkdown || f.inlinePreview || a.splitPreviewPath == f.path) {
		return false
	}
	from := a.currentLocation()
	f.markdown.target, f.markdown.pending = symbol.Offset, true
	f.markdown.sequence++
	f.state.Select(symbol.Offset, symbol.Offset)
	if f.inlinePreview {
		a.panelFocus = "editor"
	}
	a.rememberNavigation(from, f.path)
	return true
}

func (f *fileTab) markdownOptions() *markdown.Options {
	o := &markdown.Options{}
	o.EnableFrontmatter()
	if f.markdown.pending {
		// Consume the request once so later edits don't reset scrolling.
		f.markdown.pending = false
		offset := f.markdown.target
		o.Anchor, o.AnchorVersion = "vael-heading", f.markdown.sequence
		o.AnchorBlock = func(d *parser.Document, name string) int {
			if name == o.Anchor {
				for i := 1; i < d.Len(); i++ {
					if b := d.Block(i); b.Kind == parser.Heading && b.Start == offset {
						return i
					}
				}
			}
			return -1
		}
	}
	if f.state != nil && !f.state.ReadOnly {
		o.OnTask = f.toggleMarkdownTask
	}
	return o
}

// OnTask already identifies a real list item, including quoted and nested
// tasks. Replace only the marker, keeping the rest and the undo history.
func (f *fileTab) toggleMarkdownTask(line int, checked bool) {
	if f.state == nil || f.state.ReadOnly {
		return
	}
	buffer := f.state.Buffer
	snapshot := buffer.Snapshot()
	if line < 1 || line > snapshot.LineCount() {
		return
	}
	text := snapshot.Line(line - 1)
	idx := strings.IndexByte(text, '[')
	if idx < 0 || idx+2 >= len(text) || text[idx+2] != ']' {
		return
	}
	old, next := text[idx+1], " "
	if checked && old == ' ' {
		next = "x"
	} else if checked || (old != 'x' && old != 'X') {
		return
	}
	start := snapshot.LineStart(line-1) + idx + 1
	buffer.Edit(editor.Edit{Start: start, End: start + 1, Text: next})
	f.preview = false
}
