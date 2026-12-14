package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vael/internal/core"
	"vael/internal/workspace"
)

func TestCommandPaletteKeyboardToPanel(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	st := &editor.State{Buffer: editor.NewBuffer("func Example() {}")}
	a.tabs, a.selected = []*fileTab{{path: filepath.Join(a.root, "main.go"), state: st}}, 0
	a.sidebar, a.searchQuery = false, "old"
	tt := ui.NewTester(a.view, 1000, 680)
	tt.Frame()
	a.paletteOpen = true
	tt.Frame()
	tt.Type("搜索：")
	tt.Key(0, ui.KeyDown)
	matches := matchCommands(a.commands(), a.paletteQuery, a.commandUses)
	if len(matches) < 2 || matches[1].title != "搜索：项目全文搜索" || a.paletteSelected != 1 {
		t.Fatal("search command not highlighted")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.paletteOpen || a.section != "search" || !tt.Focused("项目搜索文本") || a.commandUses["搜索：项目全文搜索"] != 1 {
		t.Fatal("Enter did not open and focus project search exactly once")
	}
	tt.Type("Example")
	if st.Buffer.Modified() || a.searchQuery != "Example" {
		t.Fatalf("typing missed search: %q", a.searchQuery)
	}
	if err := tt.Click("搜索路径过滤"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("*.go")
	if a.searchPath != "*.go" {
		t.Fatal("search stole focus on redraw")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Type("x")
	if !st.Buffer.Modified() || a.searchPath != "*.go" || !a.sidebar {
		t.Fatal("Escape did not return to the editor with the search intact")
	}
}

func TestPanelInputFocus(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	st := &editor.State{Buffer: editor.NewBuffer("func Example() {}")}
	a.tabs, a.selected = []*fileTab{{path: filepath.Join(a.root, "main.go"), state: st}}, 0
	a.symbols = []workspace.Symbol{{Name: "Example"}}
	a.repo, a.commits, a.branches = &workspace.Repository{Root: a.root}, []string{}, []string{}
	a.connection = &core.Connection{Kind: "ssh", Target: "example.invalid", Root: a.root}
	a.logLoaded = true
	a.searchQuery = "original"
	tt := ui.NewTester(a.view, 1200, 780)
	tt.Frame()
	for _, tc := range []struct{ title, label string }{
		{"搜索：项目全文搜索", "项目搜索文本"}, {"搜索：全部替换…", "项目替换文本"},
		{"搜索：项目符号", "项目符号搜索"}, {"任务：运行命令…", "任务命令"},
		{"视图：问题", "筛选问题"}, {"视图：大纲", "筛选大纲"}, {"Git：提交已暂存的更改", "提交信息"},
		{"Git：查看日志", "搜索提交"}, {"环境：端口转发", "远程端口"},
	} {
		for _, cmd := range a.commands() {
			if cmd.title == tc.title {
				cmd.run()
				break
			}
		}
		tt.Frame()
		tt.Frame()
		if !tt.Focused(tc.label) {
			t.Errorf("%s did not focus %s", tc.title, tc.label)
		}
		tt.Type("x")
		if st.Buffer.Modified() || a.task.running || a.gitBusy || a.replacing || a.confirm != nil {
			t.Fatalf("%s input affected editor or started an action", tc.title)
		}
	}
	if a.searchQuery != "x" || a.replaceWith != "x" || a.taskCommand != "x" || a.commit != "x" || a.problemQuery != "x" || a.symbolQuery != "x" || a.logQuery != "x" || a.forwardRemote != "x" {
		t.Fatal("input routed to wrong tool")
	}
	if err := tt.Click("main.go"); err != nil {
		t.Fatal(err)
	}
	tt.Type("y")
	if !st.Buffer.Modified() {
		t.Fatal("clicking the active tab did not return focus to its source")
	}
}

func TestPanelFilterClearRetainsFocus(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root, a.filter = t.TempDir(), "old"
	tt := ui.NewTester(a.view, 900, 580)
	tt.Frame()
	if err := tt.Click("清空筛选文件"); err != nil {
		t.Fatal(err)
	}
	tt.Type("new")
	if a.filter != "new" {
		t.Fatalf("filter lost keyboard after clearing: %q", a.filter)
	}
}

func TestPickerArrowKeys(t *testing.T) {
	for _, mode := range []string{"palette", "files", "recent", "symbols", "declarations"} {
		a, _ := testDispatchApp(t)
		a.root = t.TempDir()
		var code strings.Builder
		for i := range 16 {
			f := "entry" + itoa(100+i) + ".go"
			code.WriteString("func Fn" + itoa(100+i) + "() {}\n")
			a.index.Files = append(a.index.Files, f)
			a.recentFiles = append(a.recentFiles, filepath.Join(a.root, f))
			a.symbols = append(a.symbols, workspace.Symbol{Path: f, Name: f})
		}
		var selected *int
		target := "entry115.go"
		switch mode {
		case "palette":
			a.paletteOpen, selected = true, &a.paletteSelected
			target = matchCommands(a.commands(), "", nil)[15].title
		case "files":
			a.quickOpen, selected = true, &a.quickSelected
		case "recent":
			a.recentOpen, selected = true, &a.recentSelected
		case "symbols":
			a.workspaceSymbolsOpen, selected = true, &a.workspaceSymbolSelected
		case "declarations":
			a.tabs = []*fileTab{{path: filepath.Join(a.root, "one.go"), state: &editor.State{Buffer: editor.NewBuffer(code.String())}}}
			a.selected = 0
			a.quickOpen, a.quickQuery, selected = true, "@", &a.quickSelected
			target = "Fn115"
		}
		tt := ui.NewTester(a.view, 640, 380)
		tt.Frame()
		tt.Frame()
		for i, key := range []ui.Key{ui.KeyDown, ui.KeyDown, ui.KeyUp} {
			tt.Key(0, key)
			if *selected != []int{1, 2, 1}[i] {
				t.Errorf("%s key %d selected %d", mode, i, *selected)
				break
			}
		}
		for range 14 {
			tt.Key(0, ui.KeyDown)
		}
		if r, ok := tt.Find(target); !ok || *selected != 15 || r.H < 18 || r.Y+r.H > 380 {
			t.Errorf("%s selected row outside the viewport: %d %+v", mode, *selected, r)
		}
		tt.Type("zzz-no-match")
		tt.Key(0, ui.KeyEnter)
		if !(a.paletteOpen || a.quickOpen || a.workspaceSymbolsOpen || a.recentOpen) {
			t.Errorf("%s submitted an empty result", mode)
		}
	}
}

func TestEscapeReturnsToSelectedSplit(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	for _, name := range []string{"left.go", "right.go"} {
		a.tabs = append(a.tabs, &fileTab{path: filepath.Join(a.root, name), state: &editor.State{Buffer: editor.NewBuffer("package main")}})
	}
	a.selected = 0
	a.splitEditor()
	a.focusPaneOn(1)
	tt := ui.NewTester(a.view, 1280, 800)
	tt.Frame()
	a.showBottomPanel("problems")
	tt.Frame()
	tt.Type("test")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Type("x")
	if a.problemQuery != "test" || a.tabs[0].state.Buffer.Modified() || !a.tabs[1].state.Buffer.Modified() {
		t.Fatal("keyboard did not return to the right pane")
	}
}

func TestSelectionAfterClosingTabs(t *testing.T) {
	for _, tc := range []struct{ selected, closed, remaining, want int }{{1, 0, 2, 0}, {1, 1, 2, 1}, {2, 2, 2, 1}, {0, 0, 0, -1}, {0, 1, 1, 0}} {
		if got := selectionAfterClose(tc.selected, tc.closed, tc.remaining); got != tc.want {
			t.Errorf("%+v: selected %d", tc, got)
		}
	}
}

func TestProjectPanelsReset(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	a.task = task{running: true, command: "build", output: "previous output"}
	a.symbols = []workspace.Symbol{{Name: "Old"}}
	a.symbolsLoading = true
	a.httpStatus, a.httpResponse, a.httpError, a.httpRequestURL = "200 OK", "old response", "old error", "GET old"
	a.remoteBranches = []string{"origin/previous"}
	a.logShown = []logCommit{{Subject: "old"}}
	a.upstream = "origin/main"
	a.useProject(a.backend, nil, t.TempDir())
	if a.task.running || a.task.output != "" || a.symbolsLoading || len(a.symbols) != 0 || a.httpResponse != "" || a.httpRequestURL != "" || a.httpStatus != "" || a.httpError != "" || len(a.remoteBranches) != 0 || a.upstream != "" || len(a.logShown) != 0 {
		t.Fatal("previous project data survived switching projects")
	}
}

func TestVisiblePanelsUseNewProjectIndex(t *testing.T) {
	a, q := testDispatchApp(t)
	a.section, a.bottomTab, a.showBottom = "symbols", "todo", true
	tt := ui.NewTester(a.view, 1100, 720)
	for _, source := range []string{"package main\n// TODO new project\nfunc Next() {}\n", "package main\n"} {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "next.go"), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
		a.useProject(a.backend, nil, root)
		pumpUntil(t, q, func() bool { return !a.indexing })
		tt.Frame()
		pumpUntil(t, q, func() bool { return !a.symbolsLoading && !a.todoLoading })
		if strings.Contains(source, "Next") {
			if len(a.symbols) != 1 || a.symbols[0].Name != "Next" || len(a.todoResults.Matches) != 1 {
				t.Fatal("panels did not refresh for the new project")
			}
		} else if len(a.symbols) != 0 || len(a.todoResults.Matches) != 0 {
			t.Fatal("old results survived switching projects")
		}
		tt.Frame()
		if a.symbolsLoading || a.todoLoading {
			t.Fatal("redrawing repeated a scan")
		}
	}
}

func TestPanelSplitLimits(t *testing.T) {
	for _, tc := range []struct {
		width       int
		side, share float32
		right       bool
	}{{640, 248, 24, true}, {640, 640, 72, false}, {900, 50, 75, true}, {1200, 248, 10, true}, {560, 248, 90, true}} {
		a, _ := testDispatchApp(t)
		a.root, a.section, a.searchQuery = t.TempDir(), "search", "query"
		a.connection = &core.Connection{Kind: "ssh", Target: "example.invalid", Root: a.root}
		a.showBottom, a.bottomTab, a.activitySize = true, "ports", 32
		a.sideWidth, a.rightShare, a.rightPanel, a.editorShare = tc.side, tc.share, tc.right, 90
		tt := ui.NewTester(a.view, 1280, 840)
		tt.Frame()
		tt.SetSize(tc.width, 380)
		for range 3 {
			tt.Frame()
		}
		// A little narrower than the measured text, since fonts differ between platforms.
		for label, width := range map[string]float32{"全部替换": 54, "搜索": 32, "本地端口": 45, "远程端口": 45, "远程主机": 68, "添加": 32, "隐藏面板": 25} {
			if r, ok := tt.Find(label); !ok || r.W < width || r.H < 24 || r.X+r.W > float32(tc.width) {
				t.Errorf("%+v: %s clipped: %+v", tc, label, r)
			}
		}
		tt.SetSize(1280, 840)
		tt.Frame()
		if a.sideWidth != tc.side || a.rightShare != tc.share || a.editorShare != 90 {
			t.Error("resizing changed the saved layout")
		}
	}
}

func TestPanelDividerDragAndReset(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.rightPanel, a.showBottom = true, true
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	tt.Frame()
	for _, tc := range []struct {
		label string
		value *float32
	}{{"左侧面板分隔条", &a.sideWidth}, {"右侧面板分隔条", &a.rightShare}, {"底部面板分隔条", &a.editorShare}} {
		r, ok := tt.Find(tc.label)
		if !ok {
			t.Fatalf("missing %s", tc.label)
		}
		before := *tc.value
		x, y := r.X+r.W/2, r.Y+r.H/2
		dx, dy := float32(-60), float32(0)
		switch tc.value {
		case &a.sideWidth:
			x = r.X + before + 0.5
		case &a.rightShare:
			x = r.X + (r.W-1)*before/100 + 0.5
		case &a.editorShare:
			y = r.Y + (r.H-1)*before/100 + 0.5
			dx, dy = 0, -60
		}
		tt.Press(x, y)
		x, y = x+dx, y+dy
		tt.Move(x, y)
		tt.Release(x, y)
		if *tc.value >= before-4 {
			t.Fatalf("%s did not move: %v", tc.label, *tc.value)
		}
		tt.Advance(time.Second)
		tt.ClickAt(x, y)
		tt.ClickAt(x, y)
		tt.Frame()
		if *tc.value != before {
			t.Fatalf("%s did not reset: %v", tc.label, *tc.value)
		}
	}
	a.editorShare = 1
	tt.SetSize(640, 380)
	tt.Frame()
	area, _ := tt.Find("底部面板分隔条")
	hide, _ := tt.Find("隐藏面板")
	if hide.Y-area.Y < 120 || a.editorShare != 1 {
		t.Fatal("editor collapsed or preference changed")
	}
}

func TestPanelStripFollowsSelection(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.showTerminal()
	a.activitySize = 32
	tt := ui.NewTester(a.view, 640, 380)
	tt.Frame()
	for _, cmd := range a.commands() {
		if cmd.title == "调试：面板" {
			cmd.run()
		}
	}
	tt.Frame()
	tt.Frame()
	debug, ok := tt.Find("面板：调试")
	if !ok || debug.H != 32 || a.bottomTab != "debug" {
		t.Fatalf("selected panel hidden: %+v", debug)
	}
	tt.Scroll(debug.X+10, debug.Y+10, 0, -800)
	tt.Frame()
	tt.Frame()
	if first, _ := tt.Find("面板：终端"); first.H != 32 {
		t.Fatal("manual scroll was undone")
	}
	a.bottomTab = "http-client"
	tt.Frame()
	tt.Frame()
	if r, _ := tt.Find("面板：HTTP Client"); r.H != 32 {
		t.Fatalf("HTTP panel hidden: %+v", r)
	}
	a.showTerminal()
	tt.Frame()
	tt.Frame()
	if first, _ := tt.Find("面板：终端"); first.H != 32 {
		t.Fatal("first panel hidden")
	}
	tt.SetSize(1100, 800)
	a.debug = &dapSession{app: a, terminated: true}
	tt.Frame()
	if err := tt.Click("调试 · 已结束"); err != nil || a.bottomTab != "debug" {
		t.Fatalf("debug status did not reveal the panel: %v", err)
	}
	tt.SetSize(640, 380)
	tt.Frame()
	tt.Frame()
	if r, _ := tt.Find("面板：调试"); r.H != 32 {
		t.Errorf("resizing hid the selection: %+v", r)
	}
	a.showBottom = false
	tt.Frame()
	a.showBottom = true
	tt.Frame()
	tt.Frame()
	if r, _ := tt.Find("面板：调试"); r.H != 32 {
		t.Error("reopening hid the selection")
	}
}

func TestPanelLayoutRoundTrip(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.rightPanel, a.rightSection, a.rightShare = true, "agent", 63
	a.editorShare = 81
	a.showLog()
	if a.editorShare != 81 {
		t.Error("opening the log changed editor height")
	}
	a.gitTab = "worktrees"
	path := filepath.Join(t.TempDir(), "session.json")
	if err := workspace.SaveSession(path, a.snapshot()); err != nil {
		t.Fatal(err)
	}
	s, err := workspace.LoadSession(path)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := testDispatchApp(t)
	b.applyLayout(s)
	if !b.rightPanel || b.rightSection != "agent" || b.rightShare != 63 || !b.showBottom || b.bottomTab != "git" || b.gitTab != "worktrees" {
		t.Fatal("lost panel selection or width")
	}
	tt := ui.NewTester(b.view, 1280, 840)
	tt.Frame()
	tt.Frame()
	if len(b.tabs) != 0 || b.chat.rt.starting || len(b.terms) != 0 || b.httpLoading || b.debug != nil {
		t.Fatal("restoring panels activated a tool")
	}
}

func TestPanelLayoutFallback(t *testing.T) {
	a, _ := testDispatchApp(t)
	for _, session := range []workspace.Session{
		{Terminal: true, RightPanel: true},
		{Terminal: true, RightPanel: true, RightSection: "files", BottomTab: "outline", GitTab: "unknown", RightShare: 110},
		{Terminal: true, RightPanel: true, RightSection: "unknown", BottomTab: "missing", RightShare: -2},
	} {
		a.applyLayout(session)
		if !a.showBottom || !a.rightPanel || a.rightSection != "outline" || a.bottomTab != "terminal" || a.gitTab != "" || a.rightShare != 72 {
			t.Fatal("invalid or missing options overrode layout defaults")
		}
	}
}

func TestPanelCommandsRevealTools(t *testing.T) {
	a, _ := testDispatchApp(t)
	for _, cmd := range a.commands() {
		switch cmd.title {
		case "搜索：项目全文搜索", "视图：大纲", "视图：问题":
			a.zen = true
			cmd.run()
			if a.zen {
				t.Errorf("%s remained hidden", cmd.title)
			}
		}
	}
	if !a.sidebar || a.section != "search" || !a.rightPanel || a.rightSection != "outline" || !a.showBottom || a.bottomTab != "problems" {
		t.Fatal("commands selected the wrong tools")
	}
	// An invalid connection fails validation before any shell is started.
	a.root, a.connection = t.TempDir(), &core.Connection{Kind: "invalid"}
	a.newTerminal()
	if a.bottomTab != "terminal" || !a.showBottom || len(a.terms) != 0 || a.message == "" {
		t.Fatal("terminal action left another panel active")
	}
	a.zen = true
	a.toggleTerminal()
	if a.zen || !a.showBottom {
		t.Fatal("terminal shortcut hid an already invisible panel")
	}
	a.toggleTerminal()
	if a.showBottom {
		t.Fatal("terminal shortcut did not hide the visible panel")
	}
}

func TestNarrowPanelActions(t *testing.T) {
	for _, tc := range []struct {
		tab    string
		labels []string
	}{{"ports", []string{"本地端口", "远程端口", "远程主机", "添加"}}, {"debug", []string{"调试配置", "开始调试 (F5)"}}, {"git", []string{"刷新日志", "显示提交详情", "搜索提交"}}, {"http-client", []string{"取消请求"}}, {"todo", []string{"重新扫描 TODO"}}} {
		t.Run(tc.tab, func(t *testing.T) {
			a, _ := testDispatchApp(t)
			a.root = t.TempDir()
			a.showBottom, a.bottomTab, a.rightPanel = true, tc.tab, true
			a.connection = &core.Connection{Kind: "ssh", Target: "example.invalid", Root: a.root}
			a.forwardRemote = "70000"
			a.repo = &workspace.Repository{Root: a.root, Branch: "main"}
			a.logLoaded = true
			a.branches = []string{"main"}
			a.dapConfigRoot = a.root
			a.dapConfigCache = []dapConfig{{Name: strings.Repeat("LongName", 8), Type: "go"}}
			a.httpRequestURL = strings.Repeat("test", 50)
			a.httpLoading = true
			tt := ui.NewTester(a.view, 640, 480)
			tt.Frame()
			tt.Frame()
			tt.Frame()
			hide, _ := tt.Find("隐藏面板")
			for _, name := range append(tc.labels, "隐藏面板") {
				r, ok := tt.Find(name)
				if !ok || r.H < 18 || r.W < 18 || r.X+r.W > hide.X+hide.W+6 || r.Y+r.H > 452 {
					t.Errorf("%s clipped %+v", name, r)
				}
			}
			if tc.tab == "ports" {
				if err := tt.Click("添加"); err != nil || a.messageKind != "error" && !tt.HasText("请输入有效的远程端口") || len(a.forwards) > 0 {
					t.Errorf("invalid port: %v %v", err, tt.Texts())
				}
			}
		})
	}
}

func TestPluginPanelScrollAndSelection(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.rightPanel, a.rightSection = true, "plugin"
	a.pluginViews = map[string][]pluginNode{}
	for i := range 15 {
		name := "Test Plugin " + itoa(i)
		a.plugins = append(a.plugins, &plugin{loaded: true, manifest: workspace.PluginManifest{Name: name}})
		for j := range 40 {
			a.pluginViews[name] = append(a.pluginViews[name], pluginNode{Type: "text", Text: name + " row " + itoa(j)})
		}
	}
	tt := ui.NewTester(a.view, 640, 380)
	tt.Frame()
	tt.Frame()
	first, _ := tt.Find("Test Plugin 0")
	row, _ := tt.Find("Test Plugin 0 row 0")
	tt.Scroll(row.X+6, row.Y+4, 0, 4000)
	tt.Frame()
	if last, ok := tt.Find("Test Plugin 0 row 39"); !ok || last.H < 10 || last.Y+last.H > 352 {
		t.Errorf("plugin content clipped: %+v", last)
	}
	tt.Scroll(first.X+8, first.Y+6, 4000, 0)
	tt.Frame()
	if err := tt.Click("Test Plugin 14"); err != nil || a.pluginPanelPlugin != "Test Plugin 14" {
		t.Fatalf("last plugin unreachable: %v", err)
	}
	tt.Frame()
	if r, ok := tt.Find("Test Plugin 14 row 0"); !ok || r.H < 10 {
		t.Fatal("new plugin inherited scroll offset")
	}
	a.plugins[len(a.plugins)-1].disabled = true
	tt.Frame()
	if a.pluginPanelPlugin == "Test Plugin 14" {
		t.Fatal("disabled plugin still selected")
	}
}

func TestOutlineFilterAndEdits(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.rightPanel = true
	b := editor.NewBuffer("func First() {}\nfunc Second() {}\n")
	a.tabs = []*fileTab{{path: "main.go", state: &editor.State{Buffer: b}}}
	a.selected = 0
	tt := ui.NewTester(a.view, 900, 520)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("筛选大纲"); err != nil {
		t.Fatal(err)
	}
	tt.Type("sec")
	tt.Frame()
	if tt.HasText("First") || !tt.HasText("Second") {
		t.Fatal("outline filter did not narrow rows")
	}
	b.Set("func Section() {}\n")
	tt.Frame()
	if !tt.HasText("Section") || tt.HasText("Second") {
		t.Fatal("outline stale after edit")
	}
}

// Hold callbacks until the next operation has started, as on a busy UI thread.
func nextPanelUpdate(t *testing.T, queue chan func()) func() {
	t.Helper()
	select {
	case fn := <-queue:
		return fn
	case <-time.After(5 * time.Second):
		t.Fatal("no update received")
		return nil
	}
}

func TestStoppedTaskCannotFinishItsSuccessor(t *testing.T) {
	a, q := testDispatchApp(t)
	a.root = t.TempDir()
	a.runTask("echo old")
	output, finish := nextPanelUpdate(t, q), nextPanelUpdate(t, q)
	a.stopTask()
	if !a.task.canceled || a.task.running {
		t.Fatal("task did not stop")
	}
	a.runTask("echo new")
	output()
	finish()
	if a.task.output != "" || !a.task.running || a.taskCancel == nil {
		t.Fatalf("late callbacks changed the new task: %+v", a.task)
	}
	pumpUntil(t, q, func() bool { return !a.task.running })
	if strings.TrimSpace(a.task.output) != "new" || len(a.taskHistory) != 1 {
		t.Fatalf("unexpected output/history: %q %v", a.task.output, a.taskHistory)
	}
}

func TestHTTPPanelOwnsItsResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"answer":42}`)) }))
	defer server.Close()
	a, q := testDispatchApp(t)
	a.root = t.TempDir()
	a.showBottom, a.bottomTab = true, "http-client"
	b := editor.NewBuffer("GET " + server.URL)
	a.tabs = []*fileTab{{path: "example.http", state: &editor.State{Buffer: b}}}
	a.selected = 0
	tt := ui.NewTester(a.view, 640, 480)
	tt.Frame()
	if err := tt.Click("运行当前请求"); err != nil {
		t.Fatal(err)
	}
	pumpUntil(t, q, func() bool { return !a.httpLoading })
	if a.httpStatus != "200 OK" || !strings.Contains(a.httpResponse, `"answer": 42`) {
		t.Fatalf("status=%q error=%q response=%q", a.httpStatus, a.httpError, a.httpResponse)
	}
	a.runHTTPAtCursor()
	late := nextPanelUpdate(t, q)
	tt.Frame()
	if err := tt.Click("取消请求"); err != nil {
		t.Fatal(err)
	}
	late()
	if a.httpLoading || a.httpResponse != "" || a.httpStatus != "已取消" {
		t.Fatal("late HTTP response after cancel")
	}
	a.runHTTPAtCursor()
	late = nextPanelUpdate(t, q)
	b.Set("# no request")
	a.runHTTPAtCursor()
	late()
	if a.httpError == "" || a.httpLoading || a.httpStatus != "" || a.httpResponse != "" || a.httpRequestURL != "" {
		t.Fatal("late HTTP result obscured the parse error")
	}
	tt.Frame()
	if err := tt.Click("清空响应"); err != nil || a.httpError != "" {
		t.Fatalf("clear: %v", err)
	}
	expired, cancel := context.WithDeadline(a.projectCtx, time.Now().Add(-time.Second))
	defer cancel()
	a.projectCtx = expired
	a.sendHTTPRequest(httpFileRequest{method: "GET", url: server.URL})
	pumpUntil(t, q, func() bool { return !a.httpLoading })
	if !strings.Contains(a.httpError, "超时") {
		t.Fatalf("timeout not reported: %s", a.httpError)
	}
}

func TestTodoFilterAndUnsavedTarget(t *testing.T) {
	a, q := testDispatchApp(t)
	a.root = t.TempDir()
	path := filepath.Join(a.root, "main.go")
	if err := os.WriteFile(path, []byte("// fixme later\n// TODO now\n"), 0600); err != nil {
		t.Fatal(err)
	}
	b := editor.NewBuffer("// fixme later\n// TODO now\n")
	b.Edit(editor.Edit{Text: "changed "})
	a.tabs = []*fileTab{{path: path, state: &editor.State{Buffer: b}}}
	a.selected = 0
	a.showTodos()
	pumpUntil(t, q, func() bool { return !a.todoLoading })
	if len(a.todoResults.Matches) != 2 {
		t.Fatalf("scan: %+v %s", a.todoResults, a.todoError)
	}
	tt := ui.NewTester(a.view, 640, 480)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("筛选 TODO"); err != nil {
		t.Fatal(err)
	}
	tt.Type("FIXME")
	tt.Frame()
	if tt.HasText("// TODO now") {
		t.Fatal("filter did not narrow rows")
	}
	if err := tt.Click(a.todoResults.Matches[0].Text); err != nil || !tt.HasText("此文件有未保存的修改，搜索位置基于磁盘版本，请在编辑器中查找对应文本。") {
		t.Fatalf("stale offset: %v %q", err, a.message)
	}
	if err := tt.Click("清空筛选 TODO"); err != nil || a.todoQuery != "" {
		t.Fatalf("clear: %v", err)
	}
}

func TestEmptyHistoryAndCommitRefresh(t *testing.T) {
	a, q := testDispatchApp(t)
	a.root = gitRepository(t)
	a.repo = &workspace.Repository{Root: a.root, Branch: "main"}
	a.section = "commit"
	tt := ui.NewTester(a.view, 800, 600)
	tt.Frame()
	pumpUntil(t, q, func() bool { return !a.branchesLoading && !a.commitsLoading })
	tt.Frame()
	tt.Frame()
	if a.branches == nil || a.commits == nil || a.branchesLoading || a.commitsLoading {
		t.Fatal("empty repository reloaded on repaint")
	}
	if err := os.WriteFile(filepath.Join(a.root, "file.txt"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", a.root, "add", "file.txt").CombinedOutput(); err != nil {
		t.Fatalf("git add: %s", out)
	}
	a.commit = "first"
	tt.Frame()
	if err := tt.Click("提交已暂存的更改"); err != nil || !a.gitBusy {
		t.Fatalf("commit not started: %v", err)
	}
	a.commit = "next draft"
	pumpUntil(t, q, func() bool { return !a.gitBusy })
	tt.Frame()
	pumpUntil(t, q, func() bool { return !a.commitsLoading })
	if a.commit != "next draft" || len(a.commits) != 1 || !strings.Contains(a.commits[0], "first") {
		t.Fatalf("draft=%q history=%v message=%s", a.commit, a.commits, a.message)
	}
}

func TestTaskOutputWithLongLists(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	a.section = "tasks"
	a.task = task{command: "go test ./...", output: "first output", isTest: true}
	for i := range 30 {
		a.detectedRunConfigs = append(a.detectedRunConfigs, workspace.RunConfiguration{Name: "build-" + itoa(i)})
		a.taskHistory = append(a.taskHistory, "history-"+itoa(i))
		a.task.tests = append(a.task.tests, taskTestResult{Name: "test-" + itoa(i), Status: "通过"})
	}
	a.runConfigurations = workspace.RunConfigurationStore{a.root: a.detectedRunConfigs}
	tt := ui.NewTester(a.view, 640, 480)
	tt.Frame()
	tt.Frame()
	r, _ := tt.Find("first output")
	if r.H < 12 {
		t.Fatalf("output clipped: %+v", r)
	}
	first, _ := tt.Find("通过  test-0")
	if first.H < 12 {
		t.Fatalf("test results not reachable: %+v", first)
	}
	tt.Scroll(first.X+4, first.Y+4, 0, 6000)
	tt.Frame()
	if last, ok := tt.Find("history-29"); !ok || last.H < 12 {
		t.Errorf("history unreachable: %+v", last)
	}
	if after, _ := tt.Find("first output"); after != r {
		t.Errorf("config scroll moved output: %+v", after)
	}
}

func TestDebugLongConfigMenu(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	a.dapConfigRoot = a.root
	a.showBottom, a.bottomTab, a.rightPanel = true, "debug", true
	for i := range 45 {
		a.dapConfigCache = append(a.dapConfigCache, dapConfig{Name: "debug-service-" + itoa(i), Type: "go"})
	}
	tt := ui.NewTester(a.view, 640, 480)
	tt.Frame()
	tt.Frame()
	r, _ := tt.Find("没有调试会话")
	tt.Scroll(r.X+4, r.Y+3, 0, 8000)
	tt.Frame()
	if end, ok := tt.Find("调试工具…"); !ok || end.H < 12 {
		t.Errorf("tools not reachable: %+v", end)
	}
	if err := tt.Click("调试配置"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	first, _ := tt.Find(dapConfigLabel(a.dapConfigCache[0]))
	tt.Scroll(first.X+4, first.Y+2, 0, 8000)
	tt.Frame()
	if err := tt.Click(dapConfigLabel(a.dapConfigCache[44])); err != nil || a.debugConfigIndex != 44 {
		t.Fatalf("last config: %v first=%+v index=%d", err, first, a.debugConfigIndex)
	}
}

func TestCompactDebugSession(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	a.showBottom, a.bottomTab, a.rightPanel = true, "debug", true
	a.dapConfigRoot = a.root
	a.dapConfigCache = []dapConfig{{Name: strings.Repeat("service-", 10), Type: "go"}}
	a.debug = &dapSession{app: a, stopped: true, reason: "breakpoint", exceptionFilters: []dapExceptionFilter{{Filter: "test"}}, frames: []dapFrame{{Name: "worker.main"}}, variables: []dapVariable{{Name: "counter", Value: "42"}}}
	a.debugLog = []string{"test debug output"}
	tt := ui.NewTester(a.view, 640, 480)
	tt.Frame()
	tt.Frame()
	tt.Frame()
	for _, label := range []string{"继续 (F5)", "单步跳过 (F10)", "单步进入 (F11)", "单步跳出 (Shift+F11)", "停止 (Shift+F5)", "调用栈"} {
		if r, ok := tt.Find(label); !ok || r.W < 16 || r.H < 10 {
			t.Errorf("%s: %+v", label, r)
		}
	}
	if err := tt.Click("变量"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if r, _ := tt.Find("counter"); r.H < 10 {
		t.Errorf("variable missing: %+v", r)
	}
	r, _ := tt.Find("counter")
	tt.Scroll(r.X+4, r.Y+3, 0, 1000)
	tt.Frame()
	if input, _ := tt.Find("求值表达式"); input.H < 18 {
		t.Errorf("evaluation clipped: %+v", input)
	}
	if err := tt.Click("日志"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if r, _ := tt.Find("test debug output"); r.H < 10 {
		t.Errorf("log missing: %+v", r)
	}
}

func TestCompactLogListAndDetails(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	a.showBottom, a.bottomTab, a.rightPanel = true, "git", true
	a.repo = &workspace.Repository{Root: a.root, Branch: "main"}
	a.logLoaded = true
	a.logSelected = 0
	for i := range 40 {
		a.logCommits = append(a.logCommits, logCommit{Subject: "subject-" + itoa(i), Hash: "abcd" + itoa(i), Row: i})
		a.branches = append(a.branches, "branch-"+itoa(i))
	}
	a.logDetail = &logDetail{Body: "test detail"}
	tt := ui.NewTester(a.view, 640, 480)
	tt.Frame()
	tt.Frame()
	tt.Frame()
	r, _ := tt.Find("subject-0")
	tt.Scroll(r.X+4, r.Y+2, 0, 5000)
	tt.Frame()
	if last, _ := tt.Find("subject-39"); last.H < 18 {
		t.Fatalf("last commit unreachable: %+v", last)
	}
	if err := tt.Click("显示提交详情"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("更改的文件") {
		t.Fatal("detail was not opened")
	}
	if err := tt.Click("显示提交详情"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.logDetailOn || a.logBranchHidden {
		t.Fatal("compact mode changed desktop preferences")
	}
	if err := tt.Click("分支"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	r, _ = tt.Find("branch-0")
	tt.Scroll(r.X+4, r.Y+2, 0, 5000)
	tt.Frame()
	if last, _ := tt.Find("branch-39"); last.H < 12 {
		t.Fatalf("last branch unreachable: %+v", last)
	}
}

func TestPanelFiltersClearAndReset(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	a.rightPanel, a.rightSection = true, "agent"
	a.chatTabs = []*chatTab{{id: "one", title: "first session"}}
	a.chatSelect(0)
	a.chat.rt.sessionsLoaded = true
	a.entries[a.root] = []workspace.Entry{{Name: "main.go", Path: filepath.Join(a.root, "main.go")}}
	a.filter, a.chatListQuery = "missing", "missing"
	tt := ui.NewTester(a.view, 640, 480)
	tt.Frame()
	tt.Frame()
	for _, label := range []string{"清空筛选文件", "清空搜索会话"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if a.filter != "" || a.chatListQuery != "" || !tt.HasText("main.go") || !tt.HasText("first session") {
		t.Fatalf("list not restored: %v", tt.Texts())
	}
	a.showBottom, a.bottomTab = true, "problems"
	b := editor.NewBuffer("main")
	st := &editor.State{Buffer: b}
	st.SetDiagnostics(b.Version(), []editor.Diagnostic{{Start: 0, End: 1, Message: "first issue", Source: "lint"}, {Start: 1, End: 2, Message: "second issue", Source: "compiler"}})
	a.tabs = []*fileTab{{path: filepath.Join(a.root, "main.go"), state: st}}
	a.selected = 0
	tt.Frame()
	tt.Frame()
	if err := tt.Click("筛选问题"); err != nil {
		t.Fatal(err)
	}
	tt.Type("LINT")
	tt.Frame()
	if !tt.HasText("first issue") || tt.HasText("second issue") {
		t.Fatal("diagnostics did not filter by source")
	}
	if err := tt.Click("清空筛选问题"); err != nil || !tt.HasText("second issue") {
		t.Fatalf("clear diagnostics: %v", err)
	}
}

func TestPanelReconnectKeepsDrafts(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	a.taskCommand, a.symbolQuery, a.searchQuery, a.commit = "build", "symbol", "query", "draft"
	a.task = task{command: "build", running: true, output: "partial"}
	a.symbolsLoading = true
	a.httpLoading = true
	a.installReconnected(core.NewLocal())
	if a.taskCommand != "build" || a.task.output != "partial" || !a.task.canceled || a.task.running || a.symbolQuery != "symbol" || a.symbolsLoading || a.commit != "draft" || a.searchQuery != "query" || a.httpLoading || a.httpStatus != "已取消" {
		t.Fatal("reconnect lost drafts or kept stale loading state")
	}
}

func TestPluginInputSurvivesFramesAndDemoIsIsolated(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.rightPanel, a.rightSection = true, "plugin"
	a.plugins = []*plugin{{loaded: true, manifest: workspace.PluginManifest{Name: "test"}}}
	a.pluginViews = map[string][]pluginNode{"test": {{Type: "column", Children: []pluginNode{{Type: "input", Text: "plugin query"}}}}}
	tt := ui.NewTester(a.view, 640, 380)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("plugin query"); err != nil {
		t.Fatal(err)
	}
	tt.Type("draft")
	tt.Frame()
	tt.Frame()
	if got := a.pluginViews["test"][0].Children[0].Value; got != "draft" {
		t.Fatalf("input reset: %q", got)
	}
	a.rightSection = "plugin-demo"
	tt.Frame()
	tt.Frame()
	r, _ := tt.Find("提交摘要")
	tt.Scroll(r.X+2, r.Y+2, 0, 2000)
	tt.Frame()
	if err := tt.Click("查看差异"); err != nil || a.pluginDemoClick != "diff" || a.pluginPanelDemo {
		t.Fatalf("demo click: %v command=%q", err, a.pluginDemoClick)
	}
}

func TestPanelSearchInvalidatesOldRequest(t *testing.T) {
	a, q := testDispatchApp(t)
	a.root = t.TempDir()
	a.section = "search"
	a.searchQuery = "old"
	path := filepath.Join(a.root, "main.txt")
	if err := os.WriteFile(path, []byte("old value"), 0600); err != nil {
		t.Fatal(err)
	}
	a.beginSearch()
	late := nextPanelUpdate(t, q)
	tt := ui.NewTester(a.view, 640, 480)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("停止"); err != nil {
		t.Fatal(err)
	}
	late()
	if a.searching || len(a.searchResults.Matches) > 0 {
		t.Fatal("canceled search restored stale results")
	}
	if err := tt.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	pumpUntil(t, q, func() bool { return !a.searching })
	tt.Frame()
	if len(a.searchResults.Matches) != 1 {
		t.Fatalf("matches: %+v", a.searchResults)
	}
	if err := tt.Click("Aa"); err != nil || len(a.searchResults.Matches) > 0 {
		t.Fatalf("options left stale matches: %v", err)
	}
	if err := tt.Click("全部替换"); err != nil || a.confirm == nil || a.replacing {
		t.Fatalf("missing confirmation: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "old value" {
		t.Fatal("modified file before confirmation")
	}
}

func TestCompactWorktreeRow(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	a.repo = &workspace.Repository{Root: a.root, Branch: "main"}
	a.showBottom, a.bottomTab, a.gitTab, a.rightPanel = true, "git", "worktrees", true
	a.worktrees = []workspace.Worktree{{Path: filepath.Join(a.root, "feature"), Branch: strings.Repeat("feature-", 20)}}
	tt := ui.NewTester(a.view, 640, 380)
	tt.Frame()
	tt.Frame()
	r, _ := tt.Find("移除前 Git 会检查未提交的更改。")
	tt.Scroll(r.X+3, r.Y+2, 0, 2000)
	tt.Frame()
	for _, label := range []string{"打开", "与当前工作区比较", "迁移未提交改动到当前工作区", "锁定 Worktree", "移除", "刷新 Worktree"} {
		if b, ok := tt.Find(label); !ok || b.W < 18 || b.H < 12 {
			t.Errorf("%s: %+v", label, b)
		}
	}
}

func TestPanelPortsReconnectAndStop(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	a.connection = &core.Connection{Kind: core.KindSSH, Target: "example.invalid", Root: a.root}
	if err := a.addPortForward(0, "127.0.0.1", 8080); err != nil {
		t.Fatal(err)
	}
	old := a.forwards[0]
	a.installReconnected(core.NewLocal())
	if len(a.forwards) != 1 || a.forwards[0] == old || a.forwards[0].LocalPort != old.LocalPort {
		t.Fatal("reconnect did not restore the loopback port")
	}
	a.showBottom, a.bottomTab, a.rightPanel = true, "ports", true
	tt := ui.NewTester(a.view, 640, 380)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("停止转发 " + itoa(old.LocalPort)); err != nil || len(a.forwards) != 0 {
		t.Fatalf("stop forward: %v", err)
	}
}

func TestLatestLogFilterWins(t *testing.T) {
	a, q := testDispatchApp(t)
	a.root = gitRepository(t)
	a.repo = &workspace.Repository{Root: a.root}
	if out, err := exec.Command("git", "-C", a.root, "commit", "--allow-empty", "-m", "test").CombinedOutput(); err != nil {
		t.Fatalf("git commit: %s", out)
	}
	a.loadLog()
	late := nextPanelUpdate(t, q)
	a.logPath = "does-not-exist"
	a.loadLog()
	late()
	if !a.logLoading || len(a.logCommits) != 0 || a.logCancel == nil {
		t.Fatal("old result replaced newer log filter")
	}
	pumpUntil(t, q, func() bool { return !a.logLoading })
	if !a.logLoaded || len(a.logCommits) != 0 || a.logSelected != -1 || a.logDetail != nil {
		t.Fatal("unexpected results for unmatched filter")
	}
}
