package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh/agent"
)

// TestSSHConfigNamesItsHost covers ~/.ssh/config: the alias stands for the
// host name, user, port, key and jump host the file names, and what the
// connection sets wins over the file.
func TestSSHConfigNamesItsHost(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0700); err != nil {
		t.Fatal(err)
	}
	config := `Host prod
  HostName 10.0.0.5
  User deploy
  Port 2222
  IdentityFile ~/.ssh/prod_key
  ProxyJump bastion

Host bastion
  HostName bastion.example.com
  User ops
  Port 2200

Host *
  User fallback
  ServerAliveInterval 15
`
	if err := os.WriteFile(filepath.Join(sshDir, "config"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "prod_key"), []byte("key"), 0600); err != nil {
		t.Fatal(err)
	}

	c := Connection{Kind: KindSSH, Target: "prod", Root: "/srv"}
	user, host, port, keyPath, jump := c.sshEndpoint()
	if user != "deploy" || host != "10.0.0.5" || port != 2222 {
		t.Fatalf("target: %q %q %d", user, host, port)
	}
	if keyPath != filepath.Join(sshDir, "prod_key") {
		t.Fatalf("key: %q", keyPath)
	}
	if jump != "bastion" {
		t.Fatalf("jump: %q", jump)
	}
	// What the connection sets wins over the file.
	c = Connection{Kind: KindSSH, Target: "prod", Root: "/srv", Port: 2200, KeyPath: "/tmp/other", ProxyJump: "other"}
	user, host, port, keyPath, jump = c.sshEndpoint()
	if host != "10.0.0.5" || user != "deploy" || port != 2200 || keyPath != "/tmp/other" || jump != "other" {
		t.Fatalf("explicit settings: %q %q %d %q %q", user, host, port, keyPath, jump)
	}
}

// TestSSHConfigWildcardAppliesToOthers covers a Host * block: it fills the
// options a more specific block leaves out.
func TestSSHConfigWildcardAppliesToOthers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0700); err != nil {
		t.Fatal(err)
	}
	config := "Host box\n  HostName box.example.com\n\nHost *\n  User shared\n  Port 2022\n"
	if err := os.WriteFile(filepath.Join(sshDir, "config"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	resolved := resolveSSHConfig("box")
	if resolved.HostName != "box.example.com" || resolved.User != "shared" || resolved.Port != 2022 {
		t.Fatalf("resolved: %+v", resolved)
	}
	if resolved.ProxyJump != "" {
		t.Fatalf("jump: %q", resolved.ProxyJump)
	}
}

// TestSSHConfigIncludesFiles covers an Include: the files it names are read
// where the Include is, as ssh does.
func TestSSHConfigIncludesFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(filepath.Join(sshDir, "config.d"), 0700); err != nil {
		t.Fatal(err)
	}
	main := "Include config.d/*.conf\n\nHost main\n  HostName main.example.com\n"
	if err := os.WriteFile(filepath.Join(sshDir, "config"), []byte(main), 0600); err != nil {
		t.Fatal(err)
	}
	included := "Host inc\n  HostName inc.example.com\n  User incuser\n  Port 2020\n"
	if err := os.WriteFile(filepath.Join(sshDir, "config.d", "extra.conf"), []byte(included), 0600); err != nil {
		t.Fatal(err)
	}
	resolved := resolveSSHConfig("inc")
	if resolved.HostName != "inc.example.com" || resolved.User != "incuser" || resolved.Port != 2020 {
		t.Fatalf("included host: %+v", resolved)
	}
}

// TestSSHConfigMatch covers Match blocks: all, host patterns, and blocks
// whose conditions are not read are left out.
func TestSSHConfigMatch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0700); err != nil {
		t.Fatal(err)
	}
	config := `Match all
  User common

Match host box
  Port 2022

Match host other
  HostName wrong.example.com

Match exec "true"
  User ignored

Host box
  HostName box.example.com
`
	if err := os.WriteFile(filepath.Join(sshDir, "config"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	resolved := resolveSSHConfig("box")
	if resolved.HostName != "box.example.com" || resolved.User != "common" || resolved.Port != 2022 {
		t.Fatalf("resolved: %+v", resolved)
	}
}

// TestSSHAgentKeys covers a connection that names no key file: the keys
// ssh-agent holds are enough.
func TestSSHAgentKeys(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	socket := filepath.Join(t.TempDir(), "agent.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Skipf("a unix socket is not available: %v", err)
	}
	defer listener.Close()
	keyring := agent.NewKeyring()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := keyring.Add(agent.AddedKey{PrivateKey: private}); err != nil {
		t.Fatal(err)
	}
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		_ = agent.ServeAgent(keyring, conn)
		conn.Close()
	}()
	t.Setenv("SSH_AUTH_SOCK", socket)
	c := Connection{Kind: KindSSH, Target: "box", Root: "/srv"}
	auth, err := c.sshAuthFor("")
	if err != nil {
		t.Fatal(err)
	}
	if len(auth) == 0 {
		t.Fatal("the agent's key was not taken")
	}
}
