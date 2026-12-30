package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vael/internal/workspace"
)

func TestIssueWorktreeBranch(t *testing.T) {
	cases := []struct {
		num   int
		title string
		want  string
	}{
		{42, "Fix terminal search bar!", "42-fix-terminal-search-bar"},
		{101, "支持中文标题", "issue-101"},
		{7, "A very long issue title that should be truncated cleanly at slug limit", "7-a-very-long-issue-title-that-should"},
	}
	for _, tc := range cases {
		if got := issueWorktreeBranch(tc.num, tc.title); got != tc.want {
			t.Errorf("issueWorktreeBranch(%d, %q) = %q, want %q", tc.num, tc.title, got, tc.want)
		}
	}
}

func TestSummarizeGHChecks(t *testing.T) {
	checks := []ghCheck{
		{Name: "build", Conclusion: "SUCCESS"},
		{Name: "lint", Conclusion: "FAILURE"},
		{Name: "test", Status: "IN_PROGRESS"},
		{Context: "legacy", State: "SUCCESS"},
	}
	pass, fail, pending := summarizeGHChecks(checks)
	if pass != 2 || fail != 1 || pending != 1 {
		t.Fatalf("got (%d,%d,%d), want (2,1,1)", pass, fail, pending)
	}
}

func TestClassifyGHError(t *testing.T) {
	notInst, notLogin, _ := classifyGHError("sh: gh: command not found", errors.New("exit 127"))
	if !notInst || notLogin {
		t.Fatalf("expected notInstalled=true, got (%v, %v)", notInst, notLogin)
	}
	notInst, notLogin, _ = classifyGHError("To get started with GitHub CLI, please run: gh auth login", errors.New("exit 4"))
	if notInst || !notLogin {
		t.Fatalf("expected notLoggedIn=true, got (%v, %v)", notInst, notLogin)
	}
}

func TestFormatIssuePromptAndMatchesQuery(t *testing.T) {
	issue := ghIssue{
		Number: 12,
		Title:  "Support stash UI",
		URL:    "https://github.com/org/repo/issues/12",
		Body:   "Please add stash list and pop.",
		Author: ghUser{Login: "alice"},
		Labels: []ghLabel{{Name: "enhancement"}},
		Comments: []ghComment{
			{Author: ghUser{Login: "bob"}, Body: "Agreed!"},
		},
	}
	prompt := formatIssuePrompt(issue)
	for _, want := range []string{"#12", "Support stash UI", "https://github.com/org/repo/issues/12", "Please add stash list and pop.", "@bob: Agreed!"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
	if !matchesGHQuery("#12", issue.Number, issue.Title, issue.Author.Login, "", issue.Labels) {
		t.Fatalf("expected #12 match")
	}
	if !matchesGHQuery("enhancement", issue.Number, issue.Title, issue.Author.Login, "", issue.Labels) {
		t.Fatalf("expected label match")
	}
	if matchesGHQuery("unrelated", issue.Number, issue.Title, issue.Author.Login, "", issue.Labels) {
		t.Fatalf("expected no match for unrelated query")
	}
}

func TestNewMayoiFeaturesRenderWithoutPanic(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	dir := t.TempDir()
	a.root = dir
	a.repo = &workspace.Repository{Root: dir, Branch: "main"}
	a.gh.loaded = true
	a.gh.prs = []ghPR{{
		Number:      18,
		Title:       "Add terminal search",
		State:       "OPEN",
		Author:      ghUser{Login: "tk"},
		HeadRefName: "feat/term-search",
		BaseRefName: "main",
		Checks:      []ghCheck{{Name: "ci", Conclusion: "SUCCESS"}},
	}}
	a.gh.issues = []ghIssue{{
		Number: 25,
		Title:  "Improve diff review",
		State:  "OPEN",
		Author: ghUser{Login: "tk"},
	}}
	a.stashes = []stashEntry{{ref: "stash@{0}", message: "WIP on main", age: "2m ago"}}
	a.reviewComments = []reviewComment{{id: 1, file: "main.go", startLine: 0, endLine: 0, body: "check nil"}}

	b := editor.NewBuffer("package main\nfunc main() {}\n")
	b.SetLanguage(a.languageForFile("main.go"))
	a.tabs = []*fileTab{{path: filepath.Join(dir, "main.go"), state: &editor.State{Buffer: b}}}
	a.selected = 0

	tt := ui.NewTester(a.view, 1280, 840)
	// Switch to GitHub sidebar and render PR/Issue rows.
	a.section = "github"
	a.gh.section = "prs"
	tt.Frame()
	a.gh.section = "issues"
	tt.Frame()

	// Open a GitHub PR tab across conversation, changes, and checks pages.
	gt := &githubTab{
		kind:   "pr",
		number: 18,
		title:  "Add terminal search",
		page:   "conversation",
		pr:     &a.gh.prs[0],
	}
	a.tabs = append(a.tabs, &fileTab{path: "PR #18", ghItem: gt})
	a.selected = 1
	tt.Frame()
	gt.page = "checks"
	tt.Frame()
	gt.page = "changes"
	tt.Frame()

	// Render Language Picker and Stash modal.
	a.selected = 0
	a.languagePickerOpen = true
	tt.Frame()
	a.languagePickerOpen = false
	a.stashOpen = true
	tt.Frame()
	a.stashOpen = false
	a.gh.newIssueOpen = true
	tt.Frame()
}
