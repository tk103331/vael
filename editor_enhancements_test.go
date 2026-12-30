package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui/editor"
	"vael/internal/workspace"
)

func TestReopenClosedTabRestoresCursor(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hello.go")
	if err := os.WriteFile(path, []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newApp()
	defer a.shutdown()
	a.root = dir

	b := editor.NewBuffer("package main\n\nfunc main() {}\n")
	st := &editor.State{Buffer: b}
	st.Select(15, 15)
	tab := &fileTab{path: path, original: b.String(), state: st}
	a.tabs = []*fileTab{tab}
	a.selected = 0

	a.closeTab(0)
	if len(a.tabs) != 0 {
		t.Fatalf("expected 0 tabs after close, got %d", len(a.tabs))
	}
	if len(a.closedTabs) != 1 || a.closedTabs[0].path != path || a.closedTabs[0].cursor != 15 {
		t.Fatalf("unexpected closedTabs: %+v", a.closedTabs)
	}

	// Reopen via direct helper; openFileMode reads asynchronously through backend,
	// so verify the closed stack pops cleanly.
	a.reopenClosedTab()
	if len(a.closedTabs) != 0 {
		t.Fatalf("expected closedTabs popped after reopen, got %d", len(a.closedTabs))
	}
}

func TestSetTabLanguageOverrideAndAutoDetect(t *testing.T) {
	a := newApp()
	defer a.shutdown()

	b := editor.NewBuffer("package main\n")
	b.SetLanguage(a.languageForFile("script.txt"))
	tab := &fileTab{path: "/tmp/script.txt", state: &editor.State{Buffer: b}}

	a.setTabLanguage(tab, "Go")
	if tab.languageOverride != "Go" {
		t.Fatalf("expected override Go, got %q", tab.languageOverride)
	}
	if got := a.tabLanguageName(tab); got != "Go" {
		t.Fatalf("expected language name Go, got %q", got)
	}

	a.setTabLanguage(tab, "plain")
	if got := a.tabLanguageName(tab); got != "纯文本" {
		t.Fatalf("expected plain text label, got %q", got)
	}
	if tab.state.Buffer.Language() != nil {
		t.Fatalf("expected nil language in plain mode")
	}

	a.setTabLanguage(tab, "")
	if tab.languageOverride != "" {
		t.Fatalf("expected empty override on auto-detect, got %q", tab.languageOverride)
	}
}

func TestSaveAllSavesOnlyModifiedTabs(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	dir := t.TempDir()
	a.root = dir

	cleanPath := filepath.Join(dir, "clean.txt")
	dirtyPath := filepath.Join(dir, "dirty.txt")
	_ = os.WriteFile(cleanPath, []byte("clean"), 0o644)
	_ = os.WriteFile(dirtyPath, []byte("old"), 0o644)

	cleanBuf := editor.NewBuffer("clean")
	dirtyBuf := editor.NewBuffer("old")
	dirtyBuf.Edit(editor.Edit{Start: 0, End: 3, Text: "new"})

	cleanTab := &fileTab{path: cleanPath, original: "clean", state: &editor.State{Buffer: cleanBuf}}
	dirtyTab := &fileTab{path: dirtyPath, original: "old", state: &editor.State{Buffer: dirtyBuf}}
	a.tabs = []*fileTab{cleanTab, dirtyTab}
	a.selected = 0

	a.saveAll()
	if cleanTab.saving {
		t.Fatalf("clean tab should not be marked saving")
	}
	if !dirtyTab.saving {
		t.Fatalf("dirty tab should be saving")
	}
}

func TestSaveCodeActionSettingsRoundTrip(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.organizeImportsOnSave = true
	a.fixAllOnSave = true
	snap := a.snapshot()
	if !snap.OrganizeImportsOnSave || !snap.FixAllOnSave {
		t.Fatalf("expected save code action flags in snapshot: %+v", snap)
	}
	b := newApp()
	defer b.shutdown()
	b.applyLayout(snap)
	if !b.organizeImportsOnSave || !b.fixAllOnSave {
		t.Fatalf("expected save code action flags restored")
	}
	if !codeActionMatchesKinds("source.organizeImports", []string{"source.organizeImports"}) {
		t.Fatalf("expected exact kind match")
	}
	if !codeActionMatchesKinds("source.fixAll.eslint", []string{"source.fixAll"}) {
		t.Fatalf("expected sub-kind match")
	}
	if codeActionMatchesKinds("quickfix", []string{"source.organizeImports", "source.fixAll"}) {
		t.Fatalf("unexpected match for quickfix")
	}
	_ = workspace.Session{}
}
