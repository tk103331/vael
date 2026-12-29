package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"vael/internal/core"
)

// TestLaunchArgsReadsAnotherWindow covers the arguments of a second window:
// the flag that keeps its session apart, and the project after it.
func TestLaunchArgsReadsAnotherWindow(t *testing.T) {
	root, another := launchArgs([]string{newWindowFlag, "/tmp/project"})
	if !another || root != "/tmp/project" {
		t.Fatalf("the arguments: %q %v", root, another)
	}
	root, another = launchArgs([]string{"/tmp/project", newWindowFlag})
	if !another || root != "/tmp/project" {
		t.Fatalf("the flag after the project: %q %v", root, another)
	}
	root, another = launchArgs(nil)
	if another || root != "" {
		t.Fatalf("no arguments: %q %v", root, another)
	}
	args := newWindowArgs("/tmp/project")
	if len(args) != 2 || args[0] != newWindowFlag || args[1] != "/tmp/project" {
		t.Fatalf("the new window's arguments: %v", args)
	}
	if args := newWindowArgs(""); len(args) != 1 || args[0] != newWindowFlag {
		t.Fatalf("a new window without a project: %v", args)
	}
}

func TestLaunchLocationsAndLiteralPaths(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "project")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"main.go", "space file.go", "5"} {
		commitDiffWrite(t, dir, name, "one\ntwo\n")
	}
	for _, tc := range []struct {
		args []string
		want []launchFile
	}{
		{[]string{"main.go:12:5"}, []launchFile{{"main.go", 12, 5}}},
		{[]string{"main.go:12", "space file.go", "2", "3"}, []launchFile{{"main.go", 12, 1}, {"space file.go", 2, 3}}},
		{[]string{"main.go", "5"}, []launchFile{{"main.go", -1, -1}, {"5", -1, -1}}},
		{[]string{"main.go", "2", "5"}, []launchFile{{"main.go", 2, 1}, {"5", -1, -1}}},
		{[]string{"--goto", "main.go:2:4"}, []launchFile{{"main.go", 2, 4}}},
		{[]string{"--", "main.go:1", "-flag"}, []launchFile{{"main.go:1", -1, -1}, {"-flag", -1, -1}}},
	} {
		opts, err := parseLaunchOptions(append([]string{"--cwd", "project"}, tc.args...), root)
		if err != nil || !opts.explicit || len(opts.files) != len(tc.want) {
			t.Fatalf("%v: %+v %v", tc.args, opts, err)
		}
		for i, want := range tc.want {
			want.path = filepath.Join(dir, want.path)
			if got := opts.files[i]; got != want {
				t.Errorf("%v: got %+v want %+v", tc.args, got, want)
			}
		}
	}
	if runtime.GOOS != "windows" {
		commitDiffWrite(t, dir, "main.go:12:5", "literal")
		opts, err := parseLaunchOptions([]string{"main.go:12:5"}, dir)
		if err != nil || len(opts.files) != 1 || opts.files[0].line != -1 || opts.files[0].path != filepath.Join(dir, "main.go:12:5") {
			t.Fatalf("literal: %+v %v", opts, err)
		}
	}
}

func TestLaunchLocationMovesEditorCaret(t *testing.T) {
	a, queue := testDispatchApp(t)
	root := t.TempDir()
	commitDiffWrite(t, root, "main.go", "one\ntwo\n")
	options, err := parseLaunchOptions([]string{"main.go", "2", "3"}, root)
	if err != nil {
		t.Fatal(err)
	}
	a.pendingLaunchFiles = options.files
	a.useProject(core.NewLocal(), nil, root)
	pumpUntil(t, queue, func() bool { return a.active() != nil })
	if pos := a.active().state.CursorPos(); pos.Line != 1 || pos.Col != 2 {
		t.Fatalf("position: %+v", pos)
	}
}
