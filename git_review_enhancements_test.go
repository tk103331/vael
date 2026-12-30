package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/editor"
)

func TestCommitFirstLineLen(t *testing.T) {
	if n := commitFirstLineLen("feat: add stash"); n != 15 {
		t.Fatalf("got %d, want 15", n)
	}
	if n := commitFirstLineLen("第一行标题\n第二行很长很长很长"); n != 5 {
		t.Fatalf("got %d, want 5", n)
	}
}

func TestParseStashList(t *testing.T) {
	raw := "stash@{0}\x00WIP on main: 1234567 fix bug\x005 minutes ago\nstash@{1}\x00On dev: temp work\x002 hours ago\n"
	entries := parseStashList(raw)
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(entries))
	}
	if entries[0].ref != "stash@{0}" || entries[0].message != "WIP on main: 1234567 fix bug" || entries[0].age != "5 minutes ago" {
		t.Fatalf("unexpected entry[0]: %+v", entries[0])
	}
	if entries[1].ref != "stash@{1}" || entries[1].age != "2 hours ago" {
		t.Fatalf("unexpected entry[1]: %+v", entries[1])
	}
}

func TestSwapDiffSidesAndFoldAll(t *testing.T) {
	a := newApp()
	defer a.shutdown()

	oldBuf := editor.NewBuffer("old")
	newBuf := editor.NewBuffer("new")
	tab := &fileTab{path: "a ↔ b", diff: &editor.DiffState{Old: oldBuf, New: newBuf}}
	a.swapDiffSides(tab)
	if tab.diff.Old != newBuf || tab.diff.New != oldBuf {
		t.Fatalf("expected Old and New to be swapped")
	}

	cd := &commitDiff{
		files: []commitDiffFile{
			{path: "a.go", folded: false},
			{path: "b.go", folded: false},
		},
	}
	a.setCommitDiffFoldAll(cd, true)
	if !cd.files[0].folded || !cd.files[1].folded {
		t.Fatalf("expected all files folded")
	}
	a.setCommitDiffFoldAll(cd, false)
	if cd.files[0].folded || cd.files[1].folded {
		t.Fatalf("expected all files expanded")
	}
}

func TestDiffReviewCommentsFlowAndFormat(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = "/repo"

	oldBuf := editor.NewBuffer("line 1\nline 2\nline 3\n")
	newBuf := editor.NewBuffer("line 1\nline 2 updated\nline 3\n")
	diff := &editor.DiffState{Old: oldBuf, New: newBuf}
	tab := &fileTab{path: "main.go · 工作区", diff: diff}
	a.attachDiffReviewHooks(tab, "/repo/main.go", diff)

	if diff.OnGutterButton == nil || !diff.LineSelection {
		t.Fatalf("expected gutter button and line selection wired")
	}
	diff.OnGutterButton(editor.DiffLineRange{Side: editor.DiffNew, Start: 1, End: 1})
	if a.reviewDraft == nil {
		t.Fatalf("expected active review draft")
	}
	if !strings.Contains(a.reviewDraft.snippet, "+line 2 updated") {
		t.Fatalf("unexpected snippet: %q", a.reviewDraft.snippet)
	}
	a.reviewDraft.body = "这里缺少错误处理"
	a.commitReviewDraft()
	if len(a.reviewComments) != 1 {
		t.Fatalf("expected 1 review comment, got %d", len(a.reviewComments))
	}

	a.syncDiffAnnotations("main.go", diff)
	if len(diff.Annotations) != 1 || diff.Annotations[0].Line != 1 {
		t.Fatalf("expected 1 annotation at line 1, got %+v", diff.Annotations)
	}

	formatted := formatReviewComments(a.reviewComments)
	if !strings.Contains(formatted, "main.go:2") || !strings.Contains(formatted, "这里缺少错误处理") {
		t.Fatalf("unexpected formatted review: %q", formatted)
	}

	a.sendReviewCommentsToAgent()
	if len(a.reviewComments) != 0 {
		t.Fatalf("expected comments cleared after sending to agent")
	}
	if !strings.Contains(a.chat.state.input, "main.go:2") || !strings.Contains(a.chat.state.input, "这里缺少错误处理") {
		t.Fatalf("expected formatted review in agent input, got %q", a.chat.state.input)
	}
}
