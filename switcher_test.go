package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"vael/internal/core"
	"vael/internal/workspace"
)

func TestTitleMenusScrollWithinWindow(t *testing.T) {
	for _, tc := range []struct {
		menu, first, last, fixed string
	}{
		{"environment", "Server 0", "Server 25", "管理工作环境…"},
		{"worktree", "Worktree 主工作区 · main", "Worktree topic-25", "管理 Worktree…"},
		{"project", "切换项目：/projects/app-0", "切换项目：/projects/app-5", "新建项目…"},
		{"branch", "本地分支", "origin/topic-25", "搜索分支"},
	} {
		t.Run(tc.menu, func(t *testing.T) {
			a, _ := testDispatchApp(t)
			a.root = "/projects/main"
			a.repo = &workspace.Repository{Root: a.root, Branch: "main"}
			a.worktrees = []workspace.Worktree{{Path: a.root, Branch: "main"}}
			for i := range 26 {
				name := "topic-" + itoa(i)
				a.worktrees = append(a.worktrees, workspace.Worktree{Path: "/trees/" + name, Branch: name})
				a.remoteBranches = append(a.remoteBranches, "origin/"+name)
				a.environments.Profiles = append(a.environments.Profiles, workspace.Environment{Name: "Server " + itoa(i), Kind: "ssh", Target: name})
				a.environments.Recent = append(a.environments.Recent, workspace.Environment{Root: "/projects/app-" + itoa(i)})
			}
			a.envMenuOpen, a.worktreeMenuOpen = tc.menu == "environment", tc.menu == "worktree"
			a.projectMenuOpen, a.branchMenuOpen = tc.menu == "project", tc.menu == "branch"
			a.branchRemoteOpen = true
			tt := ui.NewTester(a.view, 640, 380)
			tt.Frame()
			tt.Frame()
			first, ok := tt.Find(tc.first)
			fixed, visible := tt.Find(tc.fixed)
			if !ok || !visible || first.H < 20 || fixed.H < 24 || fixed.Y+fixed.H > 380 {
				t.Fatalf("menu clipped: first=%+v fixed=%+v", first, fixed)
			}
			tt.Scroll(first.X+10, first.Y+10, 0, 4000)
			tt.Frame()
			if after, ok := tt.Find(tc.fixed); !ok || after != fixed {
				t.Errorf("%s moved with the list: %+v -> %+v", tc.fixed, fixed, after)
			}
			if last, ok := tt.Find(tc.last); !ok || last.H < 24 || last.Y+last.H > 380 || last.Y < fixed.Y+fixed.H && last.Y+last.H > fixed.Y {
				t.Errorf("last item clipped or overlapping actions: %+v", last)
			}
			switch tc.menu {
			case "branch":
				a.branchQuery = "topic-0"
				tt.Frame()
				if hit, ok := tt.Find("origin/topic-0"); !ok || hit.H < 24 {
					t.Errorf("search kept stale scroll offset: %+v", hit)
				}
			case "environment":
				if err := tt.Click(tc.fixed); err != nil || !a.settingsOpen || a.settingsSection != settingsEnv {
					t.Fatalf("environment settings not reachable: %v", err)
				}
			case "worktree":
				if err := tt.Click(tc.fixed); err != nil || !a.showBottom || a.gitTab != "worktrees" {
					t.Fatalf("worktree management not reachable: %v", err)
				}
			case "project":
				if err := tt.Click(tc.fixed); err != nil || a.projectPrompt == nil {
					t.Fatalf("new project not reachable: %v", err)
				}
			}

		})
	}
}

func TestProjectSwitcherOpensARecentProject(t *testing.T) {
	a, queue := testDispatchApp(t)
	first := t.TempDir()
	second := t.TempDir()
	a.useProject(core.NewLocal(), nil, first)
	pumpUntil(t, queue, func() bool { return a.root == first })
	a.environments.Recent = []workspace.Environment{{Root: second}}

	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if err := tt.Click("项目：" + filepath.Base(first)); err != nil {
		t.Fatal(err)
	}
	if !a.projectMenuOpen {
		t.Fatal("the switcher did not open")
	}
	tt.Frame()
	// The welcome page behind the menu can show the same project name.
	if err := tt.Click("切换项目：" + second); err != nil {
		t.Fatal(err)
	}
	pumpUntil(t, queue, func() bool { return a.root == second })
	if a.projectMenuOpen {
		t.Fatal("the switcher did not close")
	}
}

func TestProjectSwitcherShowsTheCurrentProject(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.projectMenuOpen = true
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if err := tt.Click("打开的项目"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(a.root); err != nil {
		t.Fatal(err)
	}
	// Choosing the project that is open changes nothing.
	if !a.projectMenuOpen {
		t.Fatal("the switcher closed on the current project")
	}
}

func TestCreateProjectMakesTheFolder(t *testing.T) {
	a, queue := testDispatchApp(t)
	parent := t.TempDir()
	a.createProject(&projectPrompt{name: "demo", parent: parent})
	path := filepath.Join(parent, "demo")
	pumpUntil(t, queue, func() bool { return a.root == path })
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		t.Fatalf("the folder was not made: %v", err)
	}
	// A name with a separator is refused.
	invalid := &projectPrompt{name: "a/b", parent: parent}
	a.createProject(invalid)
	if invalid.err == "" {
		t.Fatal("a name with a separator was accepted")
	}
}

func TestProjectFormsKeepInvalidInput(t *testing.T) {
	a, queue := testDispatchApp(t)
	parent := t.TempDir()
	project := &projectPrompt{name: "bad/name", parent: parent}
	a.projectPrompt = project
	tt := ui.NewTester(a.view, 460, 380)
	tt.Frame()
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.projectPrompt != project || project.name != "bad/name" || !tt.HasText("项目名称不能包含路径分隔符。") {
		t.Fatal("invalid project should stay editable with an inline error")
	}
	project.name = "fixed"
	if err := tt.Click("创建"); err != nil || a.projectPrompt != nil {
		t.Fatalf("cannot submit corrected name: %v", err)
	}
	pumpUntil(t, queue, func() bool { return a.root == filepath.Join(parent, "fixed") })

	clone := &clonePrompt{url: "https://example.invalid/demo.git", name: "..", parent: parent}
	a.clonePrompt = clone
	tt.Frame()
	tt.Frame()
	if err := tt.Click("克隆"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.clonePrompt != clone || clone.name != ".." || clone.url != "https://example.invalid/demo.git" || !tt.HasText("目标文件夹名称不能包含路径分隔符。") {
		t.Fatal("invalid clone should keep the URL and target for correction")
	}
	tt.Key(0, ui.KeyEscape)
	if a.clonePrompt != nil {
		t.Fatal("Escape did not close the form")
	}
}

func TestParentFolderFollowsTheEnvironment(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = "/tmp/local/project"
	if got := a.parentFolder(); got != "/tmp/local" {
		t.Fatalf("local: %q", got)
	}
	// A remote project is made next to the project that is open there, not
	// on this machine.
	a.connection = &core.Connection{Root: "/home/user/project"}
	if got := a.parentFolder(); got != "/home/user" {
		t.Fatalf("remote: %q", got)
	}
}

func TestCloneName(t *testing.T) {
	cases := map[string]string{
		"https://github.com/user/repo.git": "repo",
		"git@github.com:user/repo.git":     "repo",
		"https://example.com/repo/":        "repo",
		"":                                 "repository",
	}
	for url, want := range cases {
		if got := cloneName(url); got != want {
			t.Fatalf("%q: %q", url, got)
		}
	}
}

func TestProjectBadgeNamesTheProject(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	root := filepath.Join(t.TempDir(), "demo-project")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	before, _, ok := a.projectBadge(root)
	if !ok || before != "DP" {
		t.Fatalf("initial badge %q %v", before, ok)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module demo\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if text, _, ok := a.projectBadge(root); !ok || text != before {
		t.Fatalf("badge %q %v", text, ok)
	}
}

func TestBranchSwitcherChecksOutABranch(t *testing.T) {
	a, queue := testDispatchApp(t)
	root := gitRepository(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("one"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", root, "add", "a.txt").Run(); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", root, "commit", "-m", "first").Run(); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", root, "branch", "feature").CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
	a.useProject(core.NewLocal(), nil, root)
	pumpUntil(t, queue, func() bool { return a.repo != nil })
	a.loadBranches()
	pumpUntil(t, queue, func() bool { return !a.branchesLoading })
	if len(a.branches) < 2 {
		t.Fatalf("branches: %v", a.branches)
	}

	a.branchMenuOpen = true
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if err := tt.Click("本地分支"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("feature"); err != nil {
		t.Fatal(err)
	}
	pumpUntil(t, queue, func() bool { return a.repo != nil && a.repo.Branch == "feature" })
	if len(a.recentBranches) == 0 || a.recentBranches[0] != "feature" {
		t.Fatalf("recent branches: %v", a.recentBranches)
	}
}

func TestCreateBranchChecksItOut(t *testing.T) {
	a, queue := testDispatchApp(t)
	root := gitRepository(t)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("one"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", root, "add", "a.txt").Run(); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", root, "commit", "-m", "first").Run(); err != nil {
		t.Fatal(err)
	}
	a.useProject(core.NewLocal(), nil, root)
	pumpUntil(t, queue, func() bool { return a.repo != nil })
	a.createBranch("feature/new")
	pumpUntil(t, queue, func() bool { return a.repo != nil && a.repo.Branch == "feature/new" })
	// An invalid name is refused before Git runs.
	a.message = ""
	a.createBranch("bad name")
	if a.message == "" {
		t.Fatal("an invalid branch name was accepted")
	}
}

func TestBranchMenuFiltersByQuery(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = t.TempDir()
	a.repo = &workspace.Repository{Root: a.root, Branch: "main"}
	a.branches = []string{"main", "feature/login", "fix/typo"}
	a.remoteBranches = []string{"origin/main", "origin/feature/login"}
	a.branchQuery = "login"
	tt := ui.NewTester(a.view, 1280, 840)
	open := func() {
		a.branchMenuOpen = true
		tt.Frame()
	}
	open()
	if err := tt.Click("feature/login"); err != nil {
		t.Fatal(err)
	}
	open()
	if err := tt.Click("origin/feature/login"); err != nil {
		t.Fatal(err)
	}
	open()
	if err := tt.Click("fix/typo"); err == nil {
		t.Fatal("a branch that does not match the query is shown")
	}
}
