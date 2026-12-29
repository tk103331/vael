package core

import (
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestTerminalProgramKeepsProjectAndLiteralArguments(t *testing.T) {
	argv := []string{"printf", "%s", "a'b $(echo bad); & #.py"}
	for _, kind := range []string{KindSSH, KindWSL, KindDocker} {
		c := Connection{Kind: kind, Target: "test", Root: "/work/my repo"}
		cmd, err := c.TerminalCommand(argv...)
		if err != nil {
			t.Fatal(err)
		}
		if kind == KindSSH {
			script := cmd.Args[len(cmd.Args)-1]
			if !strings.HasPrefix(script, "cd '/work/my repo' && exec ") || !slices.Contains(cmd.Args, "-tt") {
				t.Fatal(cmd)
			}
			if runtime.GOOS != "windows" {
				c.Root = t.TempDir()
				out, err := exec.Command("/bin/sh", "-c", c.sshTerminalCommand(argv)).CombinedOutput()
				if err != nil || string(out) != argv[2] {
					t.Fatalf("SSH: %q %v", out, err)
				}
			}
		} else if !slices.Contains(cmd.Args, c.Root) || !slices.Equal(cmd.Args[len(cmd.Args)-len(argv):], argv) {
			t.Fatalf("%s: %+v", kind, cmd)
		}
	}
}
