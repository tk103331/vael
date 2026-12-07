package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSSHCommandsCarryTheJumpHostAndKeepalive covers the options every SSH
// command of a connection gets: the jump host, the port, and the keepalive
// that stops an idle router from dropping it.
func TestSSHCommandsCarryTheJumpHostAndKeepalive(t *testing.T) {
	c := Connection{
		Kind: KindSSH, Target: "dev@target", Root: "/srv", Port: 2200,
		ProxyJump: "ops@bastion:2222",
	}
	command, err := c.hostCommand("echo hi")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(command.Args, " "); !strings.Contains(got, "-J ops@bastion:2222") {
		t.Fatalf("the jump host is lost: %s", got)
	}
	if !strings.Contains(strings.Join(command.Args, " "), "ServerAliveInterval=30") {
		t.Fatalf("the keepalive is lost: %v", command.Args)
	}
	terminal, err := c.TerminalCommand()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(terminal.Args, " "), "-tt") {
		t.Fatalf("the terminal is not a tty: %v", terminal.Args)
	}
	agent, err := c.AgentCommand("agent --acp", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(agent.Args, " "), "-J ops@bastion:2222") {
		t.Fatalf("the agent loses the jump host: %v", agent.Args)
	}
}

func TestAJumpHostIsReadTheWaySSHTakesIt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0700); err != nil {
		t.Fatal(err)
	}
	config := `Host bastion
  HostName bastion.example.com
  User ops
  Port 2200
`
	if err := os.WriteFile(filepath.Join(home, ".ssh", "config"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	username, address, _ := proxyJumpEndpoint("ops@bastion:2222")
	if username != "ops" || address != "bastion.example.com:2222" {
		t.Fatalf("jump: %q %q", username, address)
	}
	username, address, _ = proxyJumpEndpoint("bastion")
	if username != "ops" || address != "bastion.example.com:2200" {
		t.Fatalf("jump from the config: %q %q", username, address)
	}
	if got := firstProxyJump("a, b"); got != "a" {
		t.Fatalf("the first hop is %q", got)
	}
}

func TestABadJumpHostIsRefused(t *testing.T) {
	c := Connection{Kind: KindSSH, Target: "box", Root: "/srv", ProxyJump: "-oProxyCommand=bad"}
	if err := c.Validate(); err == nil {
		t.Fatal("a jump host that starts with a dash was accepted")
	}
	c.ProxyJump = "bastion with a space"
	if err := c.Validate(); err == nil {
		t.Fatal("a jump host with a space was accepted")
	}
}
