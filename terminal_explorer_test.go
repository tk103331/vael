package main

import (
	"testing"
)

func TestParseTerminalLink(t *testing.T) {
	cases := []struct {
		raw       string
		path      string
		line, col int
		ok        bool
	}{
		{"main.go:42:5", "main.go", 42, 5, true},
		{"./internal/core/client.go:18", "./internal/core/client.go", 18, 0, true},
		{"/Users/tk/app.go:7:1", "/Users/tk/app.go", 7, 1, true},
		{"~/notes.md", "~/notes.md", 0, 0, true},
		{"(src/foo.ts:10:3)", "src/foo.ts", 10, 3, true},
		{"https://github.com/sorrycc/Mayoi", "", 0, 0, false},
		{"http://localhost:8080/api", "", 0, 0, false},
		{"mailto:a@b.com", "", 0, 0, false},
		{"", "", 0, 0, false},
	}
	for _, tc := range cases {
		p, l, c, ok := parseTerminalLink(tc.raw)
		if ok != tc.ok || p != tc.path || l != tc.line || c != tc.col {
			t.Errorf("parseTerminalLink(%q) = (%q, %d, %d, %v), want (%q, %d, %d, %v)",
				tc.raw, p, l, c, ok, tc.path, tc.line, tc.col, tc.ok)
		}
	}
}

func TestCollapseAllFoldersKeepsRoot(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = "/tmp/project"
	a.expanded = map[string]bool{
		"/tmp/project":         true,
		"/tmp/project/src":     true,
		"/tmp/project/src/pkg": true,
	}
	a.collapseAllFolders()
	if !a.expanded["/tmp/project"] {
		t.Fatalf("expected root to stay expanded")
	}
	if len(a.expanded) != 1 {
		t.Fatalf("expected only root expanded, got %v", a.expanded)
	}
}
