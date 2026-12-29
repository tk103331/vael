package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func scriptTestTab(path, text string) *fileTab {
	return &fileTab{path: path, original: text, state: &editor.State{Buffer: editor.NewBuffer(text)}}
}

func TestScriptInterpreterAndArguments(t *testing.T) {
	for _, tc := range []struct {
		file, first string
		want        []string
	}{
		{"main.go", "", nil},
		{"a.sh", "#!/usr/bin/env bash", []string{"bash", "a.sh"}},
		{"b.sh", "#!/bin/zsh -e", []string{"zsh", "b.sh"}},
		{"c.sh", "#!/unknown/interpreter", []string{"sh", "c.sh"}},
		{"file ' ;.fish", "", []string{"fish", "file ' ;.fish"}},
		{"file.ps1", "", []string{"pwsh", "-NoProfile", "-File", "file.ps1"}},
	} {
		if got := scriptCommand(scriptTestTab(tc.file, tc.first), "", false); !slices.Equal(got, tc.want) {
			t.Errorf("%q: %q", tc.file, got)
		}
	}
	root := t.TempDir()
	venv := filepath.Join(root, ".venv", "Scripts")
	if err := os.MkdirAll(venv, 0755); err != nil {
		t.Fatal(err)
	}
	commitDiffWrite(t, venv, "python.exe", "")
	if got := scriptCommand(scriptTestTab("x.py", ""), root, true); !slices.Equal(got, []string{filepath.Join(venv, "python.exe"), "x.py"}) {
		t.Fatal(got)
	}
}

func TestProjectPythonUsesVirtualEnvironmentAndLiteralPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX launcher")
	}
	root := t.TempDir()
	file := filepath.Join(root, "file ' $(echo bad);.py")
	argv := scriptCommand(scriptTestTab(file, ""), root, false)
	run := func(want string) {
		t.Helper()
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil || string(out) != want+"|"+file {
			t.Fatalf("%q %v, want %q", out, err, want)
		}
	}
	for _, dir := range []string{"venv", ".venv"} {
		bin := filepath.Join(root, dir, "bin")
		if err := os.MkdirAll(bin, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bin, "python"), []byte(`#!/bin/sh
[ "${PATH%%:*}" = "$VIRTUAL_ENV/bin" ] || exit 1
printf '%s|%s' "${VIRTUAL_ENV##*/}" "$1"
`), 0755); err != nil {
			t.Fatal(err)
		}
		run(dir)
	}
}

func TestRunScriptWaitsForSaveAndRejectsConflicts(t *testing.T) {
	a, queue := testDispatchApp(t)
	a.root = t.TempDir()
	commitDiffWrite(t, a.root, "test.sh", "old")
	tab := scriptTestTab(filepath.Join(a.root, "test.sh"), "old")
	a.tabs, a.selected = []*fileTab{tab}, 0
	tab.state.Buffer.Edit(editor.Edit{Start: 0, End: 3, Text: "new"})
	a.runCurrentScript()
	if a.confirm == nil || len(a.terms) > 0 || tab.saving {
		t.Fatal("expected a save prompt before launching")
	}
	commitDiffWrite(t, a.root, "test.sh", "external edit")
	a.confirm.action()
	pumpUntil(t, queue, func() bool { return !tab.saving })
	if !tab.state.Buffer.Modified() || a.messageKind != "error" || len(a.terms) > 0 || a.showBottom {
		t.Fatalf("ran after failed save: %s", a.message)
	}
	if data, _ := os.ReadFile(tab.path); string(data) != "external edit" {
		t.Fatal(string(data))
	}
	a.confirm = nil
	a.stale[tab.path] = "external edit"
	a.runCurrentScript()
	if a.confirm != nil || a.showBottom {
		t.Fatal("ran with stale content")
	}
}

func TestRunScriptIgnoresEditDuringSave(t *testing.T) {
	a, queue := testDispatchApp(t)
	a.root = t.TempDir()
	commitDiffWrite(t, a.root, "test.py", "old")
	tab := scriptTestTab(filepath.Join(a.root, "test.py"), "old")
	a.tabs, a.selected = []*fileTab{tab}, 0
	tab.state.Buffer.Edit(editor.Edit{Start: 0, End: 3, Text: "new"})
	a.runCurrentScript()
	a.confirm.action()
	tab.state.Buffer.Edit(editor.Edit{Text: "another edit"})
	pumpUntil(t, queue, func() bool { return !tab.saving })
	if !tab.state.Buffer.Modified() || a.showBottom {
		t.Fatal("ran an outdated revision")
	}
}

// Run with VAEL_TERMINAL=1 to exercise the native Ghostty library and a real PTY.
func TestScriptAndTerminalSplitLive(t *testing.T) {
	if os.Getenv("VAEL_TERMINAL") != "1" || runtime.GOOS == "windows" {
		t.Skip("set VAEL_TERMINAL=1 on a POSIX host")
	}
	t.Setenv("SHELL", "/bin/sh")
	a, queue := testDispatchApp(t)
	a.root = t.TempDir()
	const file = "try ' $(echo wrong).sh"
	commitDiffWrite(t, a.root, file, "echo old\n")
	tab := scriptTestTab(filepath.Join(a.root, file), "echo old\n")
	a.tabs, a.selected = []*fileTab{tab}, 0
	tab.state.Buffer.Edit(editor.Edit{Start: 0, End: tab.state.Buffer.Len(), Text: "test -t 0 && test -t 1 || exit 7\nprintf 'SCRIPT_OK'\n"})
	tt := ui.NewTester(a.view, 1200, 860)
	tt.Frame()
	if err := tt.Click("在终端运行当前脚本"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("继续"); err != nil {
		t.Fatal(err)
	}
	waitForTabs := func(n int) {
		t.Helper()
		pumpUntil(t, queue, func() bool { return len(a.terms) == n || a.messageKind == "error" })
		if len(a.terms) != n {
			t.Fatalf("launch: %s", a.message)
		}
		tt.Frame()
		tt.Frame()
	}
	waitForTabs(1)
	left := a.currentTerminal()
	select {
	case <-left.term.Done():
	case <-time.After(6 * time.Second):
		t.Fatal("script timeout")
	}
	if left.term.ExitCode() != 0 || !strings.Contains(left.term.Text(), "SCRIPT_OK") || tab.state.Buffer.Modified() {
		t.Fatalf("PTY output: %s", left.term.Text())
	}
	if err := tt.Click("拆分终端"); err != nil {
		t.Fatal(err)
	}
	waitForTabs(2)
	right := a.currentTerminal()
	if left.split == nil || left.split != right.split || right == left {
		t.Fatal("expected two panes")
	}
	area, ok := tt.Find("终端分隔条")
	if !ok || area.W < 250 {
		t.Fatalf("split hidden: %+v", area)
	}
	x, y := area.X+(area.W-1)/2+0.5, area.Y+area.H/2
	tt.Press(x, y)
	tt.Move(x+50, y)
	tt.Release(x+50, y)
	if left.split.share <= 50 {
		t.Fatal("terminal divider did not move")
	}
	if err := tt.Click(left.name); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.currentTerminal() != left {
		t.Fatal("active tab did not move to the left pane")
	}
	if err := tt.Click("取消终端拆分"); err != nil {
		t.Fatal(err)
	}
	if left.split != nil || right.split != nil || len(a.terms) != 2 {
		t.Fatal("unsplitting should preserve both terminals")
	}
	if err := tt.Click("拆分终端"); err != nil {
		t.Fatal(err)
	}
	waitForTabs(3)
	a.closeTerminal(2)
	if a.currentTerminal() != left || left.split != nil {
		t.Fatal("close did not select surviving pane")
	}
}

func TestRunScriptChecksDiskBeforeLaunching(t *testing.T) {
	a, queue := testDispatchApp(t)
	a.root = t.TempDir()
	commitDiffWrite(t, a.root, "test.sh", "echo changed\n")
	tab := scriptTestTab(filepath.Join(a.root, "test.sh"), "echo old\n")
	a.tabs, a.selected = []*fileTab{tab}, 0
	a.runScript(tab)
	pumpUntil(t, queue, func() bool { return a.message != "" || a.showBottom })
	if a.stale[tab.path] == "" || a.showBottom {
		t.Fatal("disk change was not caught")
	}
}

func TestScriptPythonLive(t *testing.T) {
	if os.Getenv("VAEL_TERMINAL") != "1" || runtime.GOOS == "windows" {
		t.Skip("set VAEL_TERMINAL=1 on a POSIX host")
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 unavailable")
	}
	a, queue := testDispatchApp(t)
	a.root = t.TempDir()
	env := filepath.Join(a.root, ".venv")
	if out, err := exec.Command(python, "-m", "venv", "--without-pip", env).CombinedOutput(); err != nil {
		t.Skipf("python3 venv unavailable: %v %s", err, out)
	}
	const name = "try ' $(echo wrong).py"
	const code = `import os, sys
assert os.path.samefile(sys.prefix, ".venv")
assert os.path.samefile(os.environ["VIRTUAL_ENV"], sys.prefix)
assert os.isatty(0) and os.isatty(1)
print("VENV_OK")
`
	commitDiffWrite(t, a.root, name, code)
	tab := scriptTestTab(filepath.Join(a.root, name), code)
	a.tabs, a.selected = []*fileTab{tab}, 0
	a.runCurrentScript()
	pumpUntil(t, queue, func() bool { return a.currentTerminal() != nil || a.messageKind == "error" })
	session := a.currentTerminal()
	if session == nil || !session.script {
		t.Fatalf("script terminal did not open: %s", a.message)
	}
	select {
	case <-session.term.Done():
	case <-time.After(6 * time.Second):
		t.Fatal("Python timeout")
	}
	if session.term.ExitCode() != 0 || !strings.Contains(session.term.Text(), "VENV_OK") {
		t.Fatalf("Python output: %s", session.term.Text())
	}
}
