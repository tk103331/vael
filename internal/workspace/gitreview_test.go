package workspace

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestGitHunkPreservesBytesAndOffsets(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	repeated := strings.Repeat("same\n", 20)
	for _, tc := range []struct {
		name, before, after, partial string
	}{
		{"empty", "", "added\n", "added\n"},
		{"truncate", "removed\n", "", ""},
		{"CRLF", "a\r\nb\r\n", "a\r\nB\r\n", "a\r\nB\r\n"},
		{"EOF", "a\nb\n", "a\nb", "a\nb"},
		{"repeated context", "a\n" + repeated + "x\n" + repeated + "x\n" + repeated,
			"a\n" + strings.Repeat("insert\n", 21) + repeated + "y\n" + repeated + "x\n" + repeated,
			"a\n" + repeated + "y\n" + repeated + "x\n" + repeated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			git := func(args ...string) string {
				t.Helper()
				out, err := Git(root, args...)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
			git("init")
			git("config", "core.autocrlf", "false")
			git("config", "user.name", "Vael")
			git("config", "user.email", "test@example.invalid")
			path := filepath.Join(root, "test.txt")
			if err := os.WriteFile(path, []byte(tc.before), 0644); err != nil {
				t.Fatal(err)
			}
			git("add", ".")
			git("commit", "-m", "base")
			if err := os.WriteFile(path, []byte(tc.after), 0644); err != nil {
				t.Fatal(err)
			}
			for _, staged := range []bool{false, true} {
				repo, err := Status(root)
				if err != nil || len(repo.Changes) != 1 {
					t.Fatalf("status: %+v %v", repo, err)
				}
				change := repo.Changes[0]
				patch, err := ReadGitPatch(t.Context(), root, change, staged)
				if err != nil || patch.Token == "" {
					t.Fatalf("patch: %s %v", patch.Data, err)
				}
				headers := regexp.MustCompile(`(?m)^@@ -([0-9]+)`).FindAllSubmatch(patch.Data, -1)
				line, _ := strconv.Atoi(string(headers[len(headers)-1][1]))
				if err := ApplyGitHunk(t.Context(), root, change, staged, patch.Token, line); err != nil {
					t.Fatalf("staged=%v: %v\n%s", staged, err, patch.Data)
				}
				want := tc.partial
				if staged {
					want = tc.before
				}
				if got := git("show", ":test.txt"); got != want {
					t.Fatalf("staged=%v, index %q, want %q", staged, got, want)
				}
				if got, err := os.ReadFile(path); err != nil || string(got) != tc.after {
					t.Fatalf("disk: %q %v", got, err)
				}
			}
		})
	}
}
