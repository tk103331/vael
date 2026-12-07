package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"vael/internal/core"
	"vael/internal/workspace"
)

func TestParsePullRequest(t *testing.T) {
	cases := []struct {
		input, origin string
		number        int
		firstRef      string
		wantErr       bool
	}{
		{"123", "git@github.com:owner/repo.git", 123, "pull/123/head", false},
		{"#9", "https://gitlab.com/group/project.git", 9, "merge-requests/9/head", false},
		{"https://github.com/owner/repo/pull/42", "", 42, "pull/42/head", false},
		{"https://gitlab.com/group/project/-/merge_requests/7", "", 7, "merge-requests/7/head", false},
		{"", "git@github.com:owner/repo.git", 0, "", true},
		{"not a number", "git@github.com:owner/repo.git", 0, "", true},
	}
	for _, c := range cases {
		request, err := parsePullRequest(c.input, c.origin)
		if c.wantErr {
			if err == nil {
				t.Errorf("%q: expected an error", c.input)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", c.input, err)
			continue
		}
		if request.Number != c.number || len(request.Refs) == 0 || request.Refs[0] != c.firstRef {
			t.Errorf("%q: %+v", c.input, request)
		}
	}
}

// pullRequestFixture makes a repository that has an origin with a pull
// request 7 whose head changes a.txt, and opens it in a local core.
func pullRequestFixture(t *testing.T) (*app, chan func(), string) {
	t.Helper()
	a, queue := testDispatchApp(t)
	root := gitRepository(t)
	remote := filepath.Join(t.TempDir(), "origin.git")
	if out, err := exec.Command("git", "init", "--bare", remote).CombinedOutput(); err != nil {
		t.Fatalf("init bare: %s", out)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("main"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"add", "-A"}, {"commit", "-m", "main"},
		{"remote", "add", "origin", remote},
		{"push", "origin", "HEAD:refs/heads/main"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", args, out)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("pull request"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"add", "-A"}, {"commit", "-m", "pr"},
		{"push", "origin", "HEAD:refs/pull/7/head"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", args, out)
		}
	}
	a.useProject(core.NewLocal(), nil, root)
	pumpUntil(t, queue, func() bool { return a.root == root })
	a.repo = &workspace.Repository{Root: root, Branch: "main"}
	return a, queue, root
}

// TestFetchingAPullRequest covers the ref a PR worktree checks out: the PR
// head is fetched from origin into FETCH_HEAD, detached from the branch.
func TestFetchingAPullRequest(t *testing.T) {
	a, _, root := pullRequestFixture(t)
	request, err := fetchPullRequest(context.Background(), a.backend, root, "7")
	if err != nil {
		t.Fatal(err)
	}
	if request.Number != 7 {
		t.Fatalf("request: %+v", request)
	}
	path := filepath.Join(t.TempDir(), "pr-7")
	if err := addWorktree(context.Background(), a.backend, root, worktreeAdd{
		Path: path, Detached: true, From: "FETCH_HEAD",
	}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(path, "a.txt"))
	if err != nil || string(data) != "pull request" {
		t.Fatalf("the PR head was not checked out: %q %v", data, err)
	}
}

// TestCreatingAWorktreeFromAPullRequest covers the dialog's PR mode end to
// end: fetch, detached checkout, and the pr-7 folder name.
func TestCreatingAWorktreeFromAPullRequest(t *testing.T) {
	a, queue, _ := pullRequestFixture(t)
	location := filepath.Join(t.TempDir(), "worktrees")
	a.worktreePrompt = &worktreePrompt{
		Pull: true, PullRequest: "7", Location: location, OpenAfter: false,
	}
	a.createWorktreeFromPrompt()
	pumpUntil(t, queue, func() bool {
		data, err := os.ReadFile(filepath.Join(location, "pr-7", "a.txt"))
		return err == nil && string(data) == "pull request"
	})
	if a.worktreePrompt != nil {
		t.Fatalf("the prompt stayed open: %+v", a.worktreePrompt)
	}
}

// TestANewWorktreeRunsItsSetupCommand covers the command a project keeps in
// .vael/worktree-setup, or the one typed in the dialog.
func TestANewWorktreeRunsItsSetupCommand(t *testing.T) {
	a, queue := testDispatchApp(t)
	root := gitRepository(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("one"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-m", "first"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", args, out)
		}
	}
	a.useProject(core.NewLocal(), nil, root)
	pumpUntil(t, queue, func() bool { return a.root == root })
	a.repo = &workspace.Repository{Root: root, Branch: "main"}
	location := filepath.Join(t.TempDir(), "worktrees")
	a.worktreePrompt = &worktreePrompt{
		Name: "feature/setup", Location: location, OpenAfter: false,
		Setup: "printf ready > setup.txt",
	}
	a.createWorktreeFromPrompt()
	pumpUntil(t, queue, func() bool {
		entries, err := os.ReadDir(location)
		if err != nil || len(entries) != 1 {
			return false
		}
		_, err = os.Stat(filepath.Join(location, entries[0].Name(), "setup.txt"))
		return err == nil
	})
	entries, err := os.ReadDir(location)
	if err != nil || len(entries) != 1 {
		t.Fatalf("worktrees: %v %v", entries, err)
	}
	data, err := os.ReadFile(filepath.Join(location, entries[0].Name(), "setup.txt"))
	if err != nil || string(data) != "ready" {
		t.Fatalf("the setup command did not run: %q %v", data, err)
	}
}
