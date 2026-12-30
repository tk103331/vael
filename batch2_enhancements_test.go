package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vael/internal/workspace"
)

func TestLSPLocationsDecoding(t *testing.T) {
	single := json.RawMessage(`{"uri":"file:///tmp/a.go","range":{"start":{"line":4,"character":2},"end":{"line":4,"character":8}}}`)
	if places := lspLocations(single); len(places) != 1 || places[0].path != "/tmp/a.go" || places[0].line != 4 || places[0].character != 2 {
		t.Fatalf("unexpected single location: %+v", places)
	}
	links := json.RawMessage(`[{"targetUri":"file:///tmp/b.go","targetRange":{"start":{"line":10,"character":0},"end":{"line":12,"character":0}},"targetSelectionRange":{"start":{"line":10,"character":5},"end":{"line":10,"character":9}}}]`)
	if places := lspLocations(links); len(places) != 1 || places[0].path != "/tmp/b.go" || places[0].line != 10 || places[0].character != 5 {
		t.Fatalf("unexpected locationLink: %+v", places)
	}
}

func TestMarkdownWordStats(t *testing.T) {
	md := "---\ntitle: demo\n---\n\n# 标题\n\n你好世界 hello world!\n"
	words, mins := markdownWordStats(md)
	// 标题(2) + 你好世界(4) + hello(1) + world(1) = 8
	if words != 8 || mins != 1 {
		t.Fatalf("got (%d, %d), want (8, 1)", words, mins)
	}
	if w, m := markdownWordStats(""); w != 0 || m != 0 {
		t.Fatalf("expected (0, 0) for empty doc, got (%d, %d)", w, m)
	}
}

func TestUntitledAndPasteLanguageDetection(t *testing.T) {
	cases := []struct {
		text string
		want string
	}{
		{`{"name":"vael","ok":true}`, "JSON"},
		{"#!/usr/bin/env bash\necho hi\n", "Shell"},
		{"package main\n\nfunc main() {}\n", "Go"},
		{"<!DOCTYPE html><html><body>hi</body></html>", "HTML"},
		{"SELECT id, name FROM users WHERE active = 1;", "SQL"},
		{"def hello(x):\n    return x + 1\n", "Python"},
		{"export type User = {\n  id: string;\n}\n", "TypeScript"},
	}
	for _, tc := range cases {
		if got := detectLanguageFromContent(tc.text); got != tc.want {
			t.Errorf("detectLanguageFromContent(%q) = %q, want %q", tc.text, got, tc.want)
		}
	}

	a := newApp()
	defer a.shutdown()
	a.newUntitledTab()
	if len(a.tabs) != 1 || !a.tabs[0].untitled {
		t.Fatalf("expected 1 untitled tab")
	}
	tab := a.tabs[0]
	tab.state.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: `{"a": 1}`})
	a.maybeAutoDetectLanguage(tab)
	if lang := tab.state.Buffer.Language(); lang == nil || !strings.EqualFold(lang.Name, "JSON") {
		t.Fatalf("expected JSON auto-detected, got %v", lang)
	}
	// Emptying an untitled tab marks it clean again.
	tab.state.Buffer.Edit(editor.Edit{Start: 0, End: tab.state.Buffer.Len(), Text: ""})
	a.maybeAutoDetectLanguage(tab)
	if tab.state.Buffer.Modified() {
		t.Fatalf("expected emptied untitled tab to become clean")
	}
}

func TestChangeTreeCompaction(t *testing.T) {
	changes := []workspace.Change{
		{Code: " M", Path: "internal/core/client.go"},
		{Code: " M", Path: "internal/core/server.go"},
		{Code: "??", Path: "README.md"},
	}
	root := buildChangeTree(changes)
	if len(root.files) != 1 || root.files[0].Path != "README.md" {
		t.Fatalf("unexpected root files: %+v", root.files)
	}
	if len(root.children) != 1 || root.children[0].name != "internal/core" || len(root.children[0].files) != 2 {
		t.Fatalf("expected compacted internal/core folder, got %+v", root.children)
	}
}

func TestSanitizeDiffForAIAndCleanOutput(t *testing.T) {
	if !isSecretDiffFile(".env.production") || !isSecretDiffFile("certs/server.key") || isSecretDiffFile("main.go") {
		t.Fatalf("secret file detection failed")
	}
	raw := "diff --git a/.env b/.env\n+API_KEY=supersecret\ndiff --git a/main.go b/main.go\n+fmt.Println(1)\n"
	sanitized := sanitizeDiffForAI(raw, 1000)
	if strings.Contains(sanitized, "supersecret") {
		t.Fatalf("secret leaked into AI diff:\n%s", sanitized)
	}
	if !strings.Contains(sanitized, "fmt.Println(1)") {
		t.Fatalf("normal code missing from sanitized diff:\n%s", sanitized)
	}
	if got := cleanAICommitOutput("```\nfeat: add jsonl viewer\n```"); got != "feat: add jsonl viewer" {
		t.Fatalf("unexpected cleaned output: %q", got)
	}
}

func TestParseJSONLAndBatch2UIRender(t *testing.T) {
	raw := "{\"id\":1,\"name\":\"Alice\",\"ok\":true}\n{\"id\":2,\"name\":\"Bob\",\"role\":\"admin\"}\n{broken json}\n"
	cols, rows := parseJSONL(raw)
	if len(cols) != 4 || cols[0] != "id" || cols[1] != "name" || cols[2] != "ok" || cols[3] != "role" {
		t.Fatalf("unexpected columns: %v", cols)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	if rows[0].cells["name"] != "Alice" || rows[1].cells["role"] != "admin" {
		t.Fatalf("unexpected cells: %+v %+v", rows[0].cells, rows[1].cells)
	}
	if rows[2].parseErr == "" {
		t.Fatalf("expected parse error on malformed row")
	}

	// Render JSONL table view, Commit tree view, and Save As dialog via MyGo Tester.
	a := newApp()
	defer a.shutdown()
	dir := t.TempDir()
	a.root = dir
	a.repo = &workspace.Repository{
		Root:   dir,
		Branch: "main",
		Changes: []workspace.Change{
			{Code: " M", Path: "internal/core/client.go"},
			{Code: "M ", Path: "README.md"},
		},
	}
	a.commitTreeMode = true
	a.section = "commit"

	buf := editor.NewBuffer(raw)
	tab := &fileTab{path: dir + "/events.jsonl", view: viewJSONL, state: &editor.State{Buffer: buf}}
	a.tabs = []*fileTab{tab}
	a.selected = 0

	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	a.openSaveAs(tab)
	tt.Frame()
}
