package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vael/internal/core"
	"vael/internal/workspace"
)

func TestPanelJumpReturnsKeyboardToSource(t *testing.T) {
	text := "package demo\n" + strings.Repeat("\n", 150) + "func World() {}\n"
	name := strings.Index(text, "World")
	for _, panel := range []string{"outline", "search", "todo", "problems", "symbols"} {
		t.Run(panel, func(t *testing.T) {
			a, _ := testDispatchApp(t)
			a.root = t.TempDir()
			left := &fileTab{path: filepath.Join(a.root, "left.go"), state: &editor.State{Buffer: editor.NewBuffer("package demo")}}
			st := &editor.State{Buffer: editor.NewBuffer(text)}
			right := &fileTab{path: filepath.Join(a.root, "right.go"), state: st}
			a.tabs, a.selected = []*fileTab{left, right}, 0
			a.splitEditor()
			a.focusPaneOn(1)
			st.Select(2, 2)
			tt := ui.NewTester(a.view, 1280, 800)
			tt.Frame()
			match := workspace.SearchMatch{Path: "right.go", Line: 152, Text: "func World() {}", Start: name, End: name + 5}
			label, start, end := "World", match.Start, match.End
			switch panel {
			case "outline":
				a.showRightPanel(panel)
				start, end = strings.Index(text, "func"), strings.Index(text, "func")
			case "search":
				a.searchQuery, a.searchResults.Matches = "World", []workspace.SearchMatch{match}
				a.showLeftPanel(panel)
				label = "right.go:152"
			case "todo":
				a.todoResults.Matches = []workspace.SearchMatch{match}
				a.showBottomPanel(panel)
				label = match.Text
			case "problems":
				label = "missing declaration"
				st.SetDiagnostics(st.Buffer.Version(), []editor.Diagnostic{{Start: start, End: end, Message: label}})
				a.showBottomPanel(panel)
			case "symbols":
				a.symbols = workspace.SymbolsInFile("right.go", text)
				a.showLeftPanel(panel)
				end = start
			}
			tt.Frame()
			tt.Frame()
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if sel := st.Selection(); sel.Anchor != start || sel.Head != end || !st.Focused() || a.active() != right {
				t.Errorf("selection %v, focused %v, pane %d", sel, st.Focused(), a.focusPane)
			}
			if first, last := st.VisibleLines(); first > 151 || last < 151 {
				t.Errorf("destination outside visible lines %d-%d", first, last)
			}
			if len(a.navBack) != 1 {
				t.Errorf("history %v", a.navBack)
			}
			tt.Type("x")
			if got := st.Buffer.String(); got != text[:start]+"x"+text[end:] || left.state.Buffer.Modified() {
				t.Errorf("typing after jump: %q", got)
			}
		})
	}
}

func TestJumpRequestOwnsItsPosition(t *testing.T) {
	a, q := testDispatchApp(t)
	a.root = t.TempDir()
	one := filepath.Join(a.root, "one.go")
	a.quickOpenFile("one.go", 2, 3, "")
	nextPanelUpdate(t, q)()
	if a.message == "" {
		t.Fatal("missing file did not fail")
	}
	const text = "package demo\nfunc One() {}\nfunc Two() {}\n"
	if err := os.WriteFile(one, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	a.openFile(one)
	pumpUntil(t, q, func() bool { return a.tabForPath(one) != nil })
	if pos := a.active().state.Cursor(); pos != 0 {
		t.Errorf("inherited failed jump: %d", pos)
	}
	a.quickOpenFile("one.go", 3, 6, "")
	a.goBack()
	if pos := a.active().state.Cursor(); pos != 0 {
		t.Errorf("back: %d", pos)
	}
	a.goForward()
	if pos := a.active().state.Cursor(); pos != strings.Index(text, "Two") {
		t.Errorf("forward: %d", pos)
	}
}

func TestOutOfOrderSymbolOpens(t *testing.T) {
	a, q := testDispatchApp(t)
	a.root = t.TempDir()
	const text = "package demo\nfunc One() {}\nfunc Two() {}\n"
	for _, name := range []string{"one.go", "two.go"} {
		if err := os.WriteFile(filepath.Join(a.root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a.quickOpenFile("one.go", 0, 0, "One")
	late := nextPanelUpdate(t, q)
	a.quickOpenFile("two.go", 0, 0, "Two")
	nextPanelUpdate(t, q)()
	late()
	for _, name := range []string{"One", "Two"} {
		f := a.tabForPath(filepath.Join(a.root, strings.ToLower(name)+".go"))
		if f == nil || f.state.Cursor() != strings.Index(text, name) {
			t.Errorf("lost destination for %s", name)
		}
	}
	if filepath.Base(a.active().path) != "two.go" {
		t.Error("late result stole focus")
	}
}

func TestLateReadKeepsTheNewerSelectionAndStamp(t *testing.T) {
	a, q := testDispatchApp(t)
	a.root = t.TempDir()
	path := filepath.Join(a.root, "file.txt")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	a.openFileAt(path, 0, 2)
	late := nextPanelUpdate(t, q)
	if err := os.WriteFile(path, []byte("different text"), 0600); err != nil {
		t.Fatal(err)
	}
	a.openFileAt(path, 10, 14)
	nextPanelUpdate(t, q)()
	stamp, st := a.stamps[path], a.active().state
	st.Buffer.Edit(editor.Edit{Text: "!"})
	selection := st.Selection()
	late()
	if a.stamps[path] != stamp || st.Selection() != selection || len(a.tabs) != 1 {
		t.Fatalf("late read changed stamp or selection: %v, %v", a.stamps[path], st.Selection())
	}
}

func TestStackFrameOpensAtStoppedLine(t *testing.T) {
	a, q := testDispatchApp(t)
	a.root = t.TempDir()
	path := filepath.Join(a.root, "other.go")
	if err := os.WriteFile(path, []byte("package demo\n\nfunc Other() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s := &dapSession{app: a, stopped: true, frames: []dapFrame{{}, {Line: 3}}, waiting: make(map[int]func(dapIncoming, error))}
	s.frames[1].Source.Path = path
	a.debug = s
	a.debugStopHere(1)
	defer func() { a.debug = nil }()
	pumpUntil(t, q, func() bool { return a.tabForPath(path) != nil })
	if marks := a.active().state.LineBackgrounds; len(marks) != 1 || marks[0].First != 2 {
		t.Fatalf("missing pause mark %v", marks)
	}
	if pos := a.active().state.CursorPos(); pos.Line != 2 || a.debugLine != 2 || s.frameAt != 1 || len(s.waiting) != 1 {
		t.Fatalf("frame location %v", pos)
	}
}

func TestLSPJumpUsesTargetEncoding(t *testing.T) {
	for _, encoding := range []string{"utf-8", "utf-16", "utf-32", ""} {
		t.Run(encoding, func(t *testing.T) {
			a, q := testDispatchApp(t)
			a.root = t.TempDir()
			path := filepath.Join(a.root, "target.txt")
			const text = "first\n中😀 target\n"
			want := strings.Index(text, "target")
			if err := os.WriteFile(path, []byte(text), 0600); err != nil {
				t.Fatal(err)
			}
			source := &fileTab{path: filepath.Join(a.root, "source.go"), state: &editor.State{Buffer: editor.NewBuffer("package demo")}}
			a.tabs, a.selected = []*fileTab{source}, 0
			goPlugin := &plugin{}
			goPlugin.manifest.Contributes.LanguageServers = []workspace.PluginLanguageServer{{Language: "go", Extensions: []string{".go"}}}
			a.plugins = []*plugin{goPlugin}
			a.lspSet.Languages = map[string]lspSetting{"go": {Enabled: true}}
			conn, err := core.NewClient(&testLSPStream{}).LSP(t.Context(), "", "fake", nil)
			if err != nil {
				t.Fatal(err)
			}
			s := &lspSession{language: "go", encoding: encoding, docs: map[string]*lspDoc{}}
			s.wire = &lspWire{app: a, sess: s, conn: conn, waiting: map[int]func(json.RawMessage, error){}}
			a.lsps[s.language] = s
			pos := positionIn(text, want, encoding)
			result := json.RawMessage(fmt.Sprintf(`[{"uri":%q,"range":{"start":{"line":1,"character":%d}}}]`, fileURI(path), pos.Character))
			if !a.lspDefinition(source, 0) {
				t.Fatal("definition request missing")
			}
			s.wire.waiting[1](result, nil)
			pumpUntil(t, q, func() bool { return a.tabForPath(path) != nil })
			st := a.active().state
			if got := st.Cursor(); got != want {
				t.Errorf("definition at %d, want %d", got, want)
			}
			st.Select(0, 0)
			a.openFile(source.path)
			a.findReferences()
			s.wire.waiting[2](result, nil)
			s.encoding = "utf-8"
			tt := ui.NewTester(a.view, 1000, 680)
			tt.Frame()
			if err := tt.Click("target.txt:2"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if got := st.Cursor(); got != want {
				t.Errorf("reference at %d, want %d", got, want)
			}
		})
	}
}

func TestJumpDoesNotSwitchPanesWhileLoading(t *testing.T) {
	a, q := testDispatchApp(t)
	a.root = t.TempDir()
	for _, name := range []string{"left.go", "right.go"} {
		a.tabs = append(a.tabs, &fileTab{path: filepath.Join(a.root, name), state: &editor.State{Buffer: editor.NewBuffer("package demo")}})
	}
	a.selected = 0
	a.splitEditor()
	a.focusPaneOn(1)
	path := filepath.Join(a.root, "target.txt")
	if err := os.WriteFile(path, []byte("one\ntwo"), 0600); err != nil {
		t.Fatal(err)
	}
	a.openTaskLocation("target.txt", 2, 2)
	late := nextPanelUpdate(t, q)
	a.focusPaneOn(0)
	late()
	if a.active() != a.tabs[0] || a.paneTab(1).path != path || a.paneTab(1).state.Cursor() != 5 {
		t.Error("task jumped into wrong pane or took focus")
	}
}

func TestProjectSymbolTracksUnsavedDeclaration(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	const text = "package demo\nfunc Hello() {}\n"
	st := &editor.State{Buffer: editor.NewBuffer(text)}
	a.tabs, a.selected = []*fileTab{{path: filepath.Join(a.root, "main.go"), state: st}}, 0
	symbol := workspace.SymbolsInFile("main.go", text)[0]
	st.Buffer.Edit(editor.Edit{Text: "// moved\n"})
	a.openSymbol(symbol)
	if st.Cursor() != strings.Index(st.Buffer.String(), "Hello") {
		t.Errorf("stale declaration at %v", st.CursorPos())
	}
}

func TestConcurrentOpensKeepLastSelection(t *testing.T) {
	a, q := testDispatchApp(t)
	a.root = t.TempDir()
	var callbacks []func()
	for _, name := range []string{"one.txt", "two.txt"} {
		path := filepath.Join(a.root, name)
		if err := os.WriteFile(path, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		a.openFile(path)
		callbacks = append(callbacks, nextPanelUpdate(t, q))
	}
	for _, complete := range callbacks {
		complete()
	}
	if len(a.tabs) != 2 || filepath.Base(a.active().path) != "two.txt" {
		t.Fatalf("active tab %q", a.active().path)
	}
}

func TestLateJumpLeavesInputAlone(t *testing.T) {
	for _, target := range []string{"source", "search", "search without an open file"} {
		t.Run(target, func(t *testing.T) {
			a, q := testDispatchApp(t)
			a.root = t.TempDir()
			path := filepath.Join(a.root, "next.txt")
			if err := os.WriteFile(path, []byte("one\ntwo"), 0600); err != nil {
				t.Fatal(err)
			}
			initial := &fileTab{path: filepath.Join(a.root, "old.txt"), state: &editor.State{Buffer: editor.NewBuffer("first")}}
			if target != "search without an open file" {
				a.tabs, a.selected = []*fileTab{initial}, 0
			}
			tt := ui.NewTester(a.view, 1000, 680)
			tt.Frame()
			a.openFileAt(path, 4, 7)
			late := nextPanelUpdate(t, q)
			if target != "source" {
				a.showLeftPanel("search")
				tt.Frame()
			}
			tt.Type("a")
			late()
			tt.Frame()
			tt.Type("b")
			if next := a.tabForPath(path); next == nil || next.state.Buffer.Modified() {
				t.Fatal("target missing or received input")
			}
			if target == "source" {
				if a.active() != initial || initial.state.Buffer.String() != "abfirst" {
					t.Error("late read interrupted editing")
				}
			} else if a.searchQuery != "ab" || target == "search" && a.active() != initial {
				t.Errorf("late read interrupted query %q", a.searchQuery)
			}
		})
	}
}

func TestSameBufferRemembersFocusedPane(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	a.tabs, a.selected = []*fileTab{{path: filepath.Join(a.root, "both.go"), state: &editor.State{Buffer: editor.NewBuffer("package demo")}}}, 0
	a.splitEditor()
	a.focusPaneOn(1)
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	tt.Frame()
	a.showBottomPanel("problems")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if a.focusPane != 1 {
		t.Fatal("shared buffer moved focus to left pane")
	}
}

func TestFirstDefinitionWaitsForProjectSymbols(t *testing.T) {
	a, q := testDispatchApp(t)
	a.root = t.TempDir()
	path := filepath.Join(a.root, "lib.go")
	if err := os.WriteFile(path, []byte("package demo\nfunc Helper() {}"), 0600); err != nil {
		t.Fatal(err)
	}
	source := &fileTab{path: filepath.Join(a.root, "source.go"), state: &editor.State{Buffer: editor.NewBuffer("Helper()")}}
	a.tabs, a.selected = []*fileTab{source}, 0
	a.goToDefinition(source, 1)
	if a.message != "" {
		t.Fatalf("premature failure: %s", a.message)
	}
	pumpUntil(t, q, func() bool { return a.active().path == path })
	if a.active().state.CursorPos().Line != 1 {
		t.Fatal("wrong declaration line")
	}
}

func TestStartupJumpSurvivesSessionRestore(t *testing.T) {
	a, q := testDispatchApp(t)
	a.root = t.TempDir()
	path := filepath.Join(a.root, "launch.txt")
	if err := os.WriteFile(path, []byte("first\nsecond"), 0600); err != nil {
		t.Fatal(err)
	}
	a.restoreFiles(workspace.Session{Root: a.root, Files: []workspace.OpenFile{{Path: path, Cursor: 2}}})
	restore := nextPanelUpdate(t, q)
	a.openFileLine(path, 2, 1)
	open := nextPanelUpdate(t, q)
	restore()
	open()
	if len(a.tabs) != 1 || a.active().state.Cursor() != 6 {
		t.Fatal("session overrode launch position")
	}
}
