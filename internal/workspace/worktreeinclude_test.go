package workspace

import "testing"

// TestParseWorktreesReadsLocksAndStaleEntries covers the states Git reports
// for worktrees that are locked, or whose folder is gone.
func TestParseWorktreesReadsLocksAndStaleEntries(t *testing.T) {
	raw := `worktree /src/vael
HEAD 1111111111111111111111111111111111111111
branch refs/heads/main

worktree /src/vael-feature
HEAD 2222222222222222222222222222222222222222
branch refs/heads/feature/search
locked on a network share

worktree /src/vael-gone
HEAD 3333333333333333333333333333333333333333
detached
prunable gitdir file points to non-existent location
`
	worktrees := ParseWorktrees(raw)
	if len(worktrees) != 3 {
		t.Fatalf("worktrees: %+v", worktrees)
	}
	if !worktrees[1].Locked || worktrees[1].LockReason != "on a network share" {
		t.Fatalf("lock: %+v", worktrees[1])
	}
	if worktrees[2].Locked || !worktrees[2].Prunable || worktrees[2].PruneReason == "" {
		t.Fatalf("prune: %+v", worktrees[2])
	}
	if !worktrees[2].Detached {
		t.Fatalf("detached: %+v", worktrees[2])
	}
	if worktrees[0].Branch != "main" || worktrees[1].Branch != "feature/search" {
		t.Fatalf("branches: %+v", worktrees)
	}
}

func TestWorktreeIncludePatterns(t *testing.T) {
	patterns := WorktreeIncludes(`
# local configuration
.env
.env.local
config/secrets.json
vendor/
node_modules/**
*.local
!.env.example
`)
	cases := []struct {
		path string
		want bool
	}{
		{".env", true},
		{".env.local", true},
		{"config/secrets.json", true},
		{"vendor/package/file.go", true},
		{"node_modules/react/index.js", true},
		{"cmd/.env", true},
		{"notes.local", true},
		{".env.example", false},
		{"README.md", false},
		{"config/other.json", false},
		{"cmd/vendor.go", false},
	}
	for _, c := range cases {
		if got := MatchWorktreeInclude(patterns, c.path); got != c.want {
			t.Errorf("%q matched %v, want %v", c.path, got, c.want)
		}
	}
}
