package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"vael/internal/core"
	"vael/internal/workspace"
)

// TestTheTitleBarSwitchesWorktrees covers the worktree menu of the title
// bar: the worktrees of the repository, and the way to manage them at its
// bottom.
func TestTheTitleBarSwitchesWorktrees(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	root := t.TempDir()
	other := filepath.Join(t.TempDir(), "feature-worktree")
	a.root = root
	a.repo = &workspace.Repository{Root: root, Branch: "main"}
	a.worktrees = []workspace.Worktree{
		{Path: root, Branch: "main", Head: "0123456789abcdef"},
		{Path: other, Branch: "feature/search", Head: "fedcba9876543210"},
	}
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if err := tt.Click("Worktree：主工作区"); err != nil {
		t.Fatal(err)
	}
	if !a.worktreeMenuOpen {
		t.Fatal("the worktree menu did not open")
	}
	tt.Frame()
	if !tt.HasText("feature/search") {
		t.Fatalf("the worktree is not in the menu: %v", tt.Texts())
	}
	if err := tt.Click("管理 Worktree…"); err != nil {
		t.Fatal(err)
	}
	if a.worktreeMenuOpen {
		t.Fatal("the worktree menu did not close")
	}
	if !a.showBottom || a.bottomTab != "git" || a.gitTab != "worktrees" {
		t.Fatalf("the worktree tab did not open: %v %q %q", a.showBottom, a.bottomTab, a.gitTab)
	}
}

// TestTheWorktreeNameFollowsTheProject covers the name the title bar shows
// for a project that is a worktree of the repository.
func TestTheWorktreeNameFollowsTheProject(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	main := t.TempDir()
	other := filepath.Join(t.TempDir(), "search")
	a.repo = &workspace.Repository{Root: main, Branch: "main"}
	a.worktrees = []workspace.Worktree{
		{Path: main, Branch: "main"},
		{Path: other, Branch: "feature/search"},
	}
	a.root = main
	if got := a.worktreeName(); got != "主工作区" {
		t.Fatalf("the main worktree is named %q", got)
	}
	a.root = other
	if got := a.worktreeName(); got != "feature/search" {
		t.Fatalf("the linked worktree is named %q", got)
	}
	a.root = t.TempDir()
	if got := a.worktreeName(); got != "main" {
		t.Fatalf("a path outside the list falls back to the branch, not %q", got)
	}
}

// TestABranchCheckedOutInAWorktreeOpensIt covers the branch menu: Git
// refuses to check out a branch that another worktree has, so choosing it
// opens that worktree, without reconnecting the core.
func TestABranchCheckedOutInAWorktreeOpensIt(t *testing.T) {
	a, queue := testDispatchApp(t)
	mainDir := t.TempDir()
	worktreeDir := t.TempDir()
	a.useProject(a.backend, nil, mainDir)
	pumpUntil(t, queue, func() bool { return a.root == mainDir })
	backend := a.backend
	a.repo = &workspace.Repository{Root: mainDir, Branch: "main"}
	a.worktrees = []workspace.Worktree{
		{Path: mainDir, Branch: "main"},
		{Path: worktreeDir, Branch: "feature/search"},
	}
	a.switchBranch("feature/search")
	pumpUntil(t, queue, func() bool { return a.root == worktreeDir })
	if a.backend != backend {
		t.Fatal("the core was replaced for a worktree of the same environment")
	}
}

// TestProjectSwitcherHidesTheWorktreesOfTheRepository covers the recent
// projects: a worktree of the open repository belongs to the worktree
// switcher, not to the list of recent projects.
func TestProjectSwitcherHidesTheWorktreesOfTheRepository(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	mainDir := t.TempDir()
	worktreeDir := filepath.Join(t.TempDir(), "feature-worktree")
	otherDir := t.TempDir()
	a.root = mainDir
	a.repo = &workspace.Repository{Root: mainDir, Branch: "main"}
	a.worktrees = []workspace.Worktree{
		{Path: mainDir, Branch: "main"},
		{Path: worktreeDir, Branch: "feature/search"},
	}
	a.environments.Recent = []workspace.Environment{{Root: worktreeDir}, {Root: otherDir}}
	a.projectMenuOpen = true
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if tt.HasText(filepath.Base(worktreeDir)) {
		t.Fatalf("the worktree of the project is among the recent projects: %v", tt.Texts())
	}
	if !tt.HasText(filepath.Base(otherDir)) {
		t.Fatalf("another project is missing from the recent projects: %v", tt.Texts())
	}
}

// TestAWorktreeFolderNamesItsProject covers the name of a worktree folder,
// which is the project it belongs to rather than the folder Vael made.
func TestAWorktreeFolderNamesItsProject(t *testing.T) {
	root := filepath.Join("/home/dev/.vael-worktrees", "vael-1a2b3c4d", "chat-1-20261205-093000")
	if name, ok := worktreeProjectName(root); !ok || name != "vael" {
		t.Fatalf("the worktree is named %q, %v", name, ok)
	}
	if _, ok := worktreeProjectName("/home/dev/vael"); ok {
		t.Fatal("an ordinary folder was taken for a worktree")
	}
}

// TestTheGitPanelHasAWorktreeTab covers the panel inside the Git log: the
// Worktree view is a tab of it rather than a panel of its own.
func TestTheGitPanelHasAWorktreeTab(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	a.repo = &workspace.Repository{Root: a.root, Branch: "main"}
	a.showBottom, a.bottomTab, a.gitTab = true, "git", "log"
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if err := tt.Click("Worktree"); err != nil {
		t.Fatal(err)
	}
	if a.gitTab != "worktrees" || a.bottomTab != "git" {
		t.Fatalf("the tab: %q %q", a.gitTab, a.bottomTab)
	}
	if err := tt.Click("日志"); err != nil {
		t.Fatal(err)
	}
	if a.gitTab != "log" {
		t.Fatalf("back to the log: %q", a.gitTab)
	}
}

// TestTheWorktreePanelShowsLocksAndMissingFolders covers the states a
// worktree can be in besides its branch: locked, or gone from the disk.
func TestTheWorktreePanelShowsLocksAndMissingFolders(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	a.repo = &workspace.Repository{Root: a.root, Branch: "main"}
	a.worktrees = []workspace.Worktree{
		{Path: a.root, Branch: "main"},
		{Path: filepath.Join(t.TempDir(), "locked"), Branch: "feature", Locked: true, LockReason: "网络盘"},
		{Path: filepath.Join(t.TempDir(), "gone"), Branch: "old", Prunable: true, PruneReason: "目录不存在"},
	}
	a.showBottom, a.bottomTab, a.gitTab = true, "git", "worktrees"
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	for _, text := range []string{"新建…", "已锁定 · 网络盘", "目录已丢失", "清理记录"} {
		if !tt.HasText(text) {
			t.Fatalf("%q is not shown: %v", text, tt.Texts())
		}
	}
	if got := a.prunableWorktrees(); got != 1 {
		t.Fatalf("prunable worktrees: %d", got)
	}
}

func TestWorktreeSetupPrefillRespectsEdits(t *testing.T) {
	a, queue := testDispatchApp(t)
	a.root = t.TempDir()
	a.repo = &workspace.Repository{Root: a.root, Branch: "main"}
	dir := filepath.Join(a.root, ".vael")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "worktree-setup"), []byte("go mod download\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"go test", ""} {
		a.openWorktreePrompt()
		tt := ui.NewTester(a.view, 640, 480)
		tt.Frame()
		tt.Frame()
		if err := tt.Click("创建后运行（可选）"); err != nil {
			t.Fatal(err)
		}
		tt.Type("go test")
		if a.worktreePrompt.Setup != "go test" {
			t.Fatal("setup field did not accept input")
		}
		if want == "" {
			for range "go test" {
				tt.Key(0, ui.KeyBackspace)
			}
		}
		// Hold the prefill callback until the user has edited or cleared the command.
		select {
		case apply := <-queue:
			apply()
		case <-time.After(5 * time.Second):
			t.Fatal("no setup prefill")
		}
		if got := a.worktreePrompt.Setup; got != want {
			t.Fatalf("late prefill changed %q to %q", want, got)
		}
	}
	a.openWorktreePrompt()
	pumpUntil(t, queue, func() bool { return a.worktreePrompt.Setup == "go mod download" })
}

func TestWorktreePromptInShortWindow(t *testing.T) {
	a, _ := testDispatchApp(t)
	a.root = t.TempDir()
	a.repo = &workspace.Repository{Root: a.root, Branch: "main"}
	prompt := &worktreePrompt{Location: a.root, OpenAfter: true, CopyIncludes: true}
	a.worktreePrompt = prompt
	tt := ui.NewTester(a.view, 640, 380)
	tt.Frame()
	tt.Frame()
	create, ok := tt.Find("创建")
	if !ok || create.W < 20 || create.H < 14 || create.Y+create.H > 360 {
		t.Fatalf("create clipped: %+v", create)
	}
	if err := tt.Click("PR/MR"); err != nil || !prompt.Pull {
		t.Fatalf("cannot select PR/MR: %v", err)
	}
	tt.Frame()
	if err := tt.Click("创建"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if r, ok := tt.Find("请输入 PR/MR 编号或链接"); !ok || r.H < 12 || r.Y+r.H > create.Y {
		t.Fatalf("validation message clipped: %+v", r)
	}
	prompt.Error = strings.Repeat("cannot create directory: "+a.root+"\n", 30)
	tt.Frame()
	tt.Frame()
	field, ok := tt.Find("PR/MR 编号或链接")
	if !ok || field.H < 26 {
		t.Fatalf("first input clipped: %+v", field)
	}
	create, ok = tt.Find("创建")
	if !ok || create.H < 14 || create.Y+create.H > 360 {
		t.Fatalf("long error clipped the footer: %+v", create)
	}
	tt.Scroll(field.X+8, field.Y+8, 0, 2000)
	tt.Frame()
	if after, ok := tt.Find("创建"); !ok || after != create {
		t.Errorf("footer moved: %+v -> %+v", create, after)
	}
	if err := tt.Click("创建后打开"); err != nil || prompt.OpenAfter || !prompt.CopyIncludes {
		t.Fatalf("options after scrolling: %+v, %v", prompt, err)
	}
	if err := tt.Click("取消"); err != nil || a.worktreePrompt != nil {
		t.Fatalf("cannot cancel: %v", err)
	}
}

// TestTheWorktreePromptStartsBesideTheProject covers the defaults of the
// creation dialog: a hidden folder next to the project, and the ignored
// files copied.
func TestTheWorktreePromptStartsBesideTheProject(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = filepath.Join(t.TempDir(), "vael")
	a.repo = &workspace.Repository{Root: a.root, Branch: "main"}
	a.openWorktreePrompt()
	prompt := a.worktreePrompt
	if prompt == nil {
		t.Fatal("the prompt did not open")
	}
	want := filepath.Join(filepath.Dir(a.root), ".vael-worktrees", worktreeProjectDir(a.root))
	if prompt.Location != want {
		t.Fatalf("location %q, want %q", prompt.Location, want)
	}
	if !prompt.CopyIncludes || !prompt.OpenAfter {
		t.Fatalf("defaults: %+v", prompt)
	}
	if got := worktreeDirName("feature/search"); got != "feature-search" {
		t.Fatalf("folder name %q", got)
	}
}

// TestClosingAChatCleansAnEmptyWorktree covers the end of an isolated agent
// session: a worktree with no changes and no commits goes away with the
// branch the session made for it.
func TestClosingAChatCleansAnEmptyWorktree(t *testing.T) {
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
	path, branch, base, err := createAgentWorktree(context.Background(), a.backend, root, "chat-1")
	if err != nil {
		t.Fatal(err)
	}
	a.chatTabs = []*chatTab{{id: "chat-1", agent: "Helper", isolated: true,
		worktreePath: path, worktreeBranch: branch, worktreeRoot: root, worktreeBase: base,
		state: blankChatState()}}
	a.chatSelect(0)
	a.chatClose(0)
	// The branch is deleted after the folder, and the message comes last.
	pumpUntil(t, queue, func() bool { return strings.Contains(a.message, "已清理") })
	out, _ := exec.Command("git", "-C", root, "branch", "--list", branch).Output()
	if strings.TrimSpace(string(out)) != "" {
		t.Fatalf("the session branch is still there: %s", out)
	}
}

// TestClosingAChatKeepsAWorktreeWithWork covers the other end: a worktree
// that holds changes stays, with its branch, when the session closes.
func TestClosingAChatKeepsAWorktreeWithWork(t *testing.T) {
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
	path, branch, base, err := createAgentWorktree(context.Background(), a.backend, root, "chat-2")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "work.txt"), []byte("unsaved"), 0644); err != nil {
		t.Fatal(err)
	}
	a.chatTabs = []*chatTab{{id: "chat-2", agent: "Helper", isolated: true,
		worktreePath: path, worktreeBranch: branch, worktreeRoot: root, worktreeBase: base,
		state: blankChatState()}}
	a.chatSelect(0)
	a.chatClose(0)
	pumpUntil(t, queue, func() bool { return strings.Contains(a.message, "保留") })
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the worktree with work was removed: %v", err)
	}
	work, err := os.ReadFile(filepath.Join(path, "work.txt"))
	if err != nil || string(work) != "unsaved" {
		t.Fatalf("the work is gone: %q %v", work, err)
	}
	out, _ := exec.Command("git", "-C", root, "branch", "--list", branch).Output()
	if strings.TrimSpace(string(out)) == "" {
		t.Fatal("the branch of a kept worktree was removed")
	}
}

// TestANewWorktreeCopiesTheIgnoredFiles covers the .worktreeinclude files a
// worktree copies into its fresh checkout.
func TestANewWorktreeCopiesTheIgnoredFiles(t *testing.T) {
	a, queue := testDispatchApp(t)
	root := gitRepository(t)
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "one")
	write(".gitignore", ".env\n")
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-m", "first"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", args, out)
		}
	}
	write(".env", "SECRET=1")
	write(".worktreeinclude", ".env\n")
	a.useProject(core.NewLocal(), nil, root)
	pumpUntil(t, queue, func() bool { return a.root == root })
	a.repo = &workspace.Repository{Root: root, Branch: "main"}
	location := filepath.Join(t.TempDir(), "worktrees")
	a.worktreeLocation = location
	a.worktreePrompt = &worktreePrompt{
		Name: "feature/env", Location: location, CopyIncludes: true, OpenAfter: false,
	}
	a.createWorktreeFromPrompt()
	pumpUntil(t, queue, func() bool {
		return a.worktreePrompt == nil || a.worktreePrompt.Error != ""
	})
	if a.worktreePrompt != nil {
		t.Fatalf("creating the worktree failed: %s", a.worktreePrompt.Error)
	}
	entries, err := os.ReadDir(location)
	if err != nil || len(entries) != 1 {
		t.Fatalf("worktrees: %v %v", entries, err)
	}
	target := filepath.Join(location, entries[0].Name())
	data, err := os.ReadFile(filepath.Join(target, ".env"))
	if err != nil || string(data) != "SECRET=1" {
		t.Fatalf("the ignored file was not copied: %q %v", data, err)
	}
	if out, err := exec.Command("git", "-C", root, "branch", "--list", "feature/env").Output(); err != nil || len(out) == 0 {
		t.Fatalf("the branch was not made: %s %v", out, err)
	}
}

// Hold the first UI callback until a Git action has started a fresh query.
func TestGitActionSupersedesOneWorktreeRefresh(t *testing.T) {
	a, q := testDispatchApp(t)
	a.root = gitRepository(t)
	a.bottomTab, a.gitTab = "git", "worktrees"
	a.loadWorktrees()
	a.loadWorktrees()
	if a.worktreeRequest != 1 {
		t.Fatal("menu refresh was not coalesced")
	}
	var old func()
	select {
	case old = <-q:
	case <-time.After(5 * time.Second):
		t.Fatal("no worktree response")
	}
	a.gitAction(func() error { return nil })
	pumpUntil(t, q, func() bool { return !a.gitBusy })
	if a.worktreeRequest != 2 {
		t.Fatalf("expected one new query, got %d", a.worktreeRequest-1)
	}
	old()
	if !a.worktreesLoading || len(a.worktrees) != 0 {
		t.Fatal("stale result replaced pending refresh")
	}
	pumpUntil(t, q, func() bool { return !a.worktreesLoading })
	if len(a.worktrees) != 1 || a.worktreesError != "" {
		t.Fatalf("worktrees: %+v %s", a.worktrees, a.worktreesError)
	}
}
