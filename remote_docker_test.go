package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"vael/internal/core"
)

// TestRemoteDevelopmentWithDocker runs the two environment kinds a project
// can open in besides a DevContainer against real Docker: a plain container,
// and a container reached over SSH with the editor's own SSH client, using
// ~/.ssh/config for the alias, user, port and key.
//
//	VAEL_DOCKER=1 VAEL_CORE_LOCAL=/tmp/vael-core-linux-arm64 \
//	  go test -run TestRemoteDevelopmentWithDocker .
func TestRemoteDevelopmentWithDocker(t *testing.T) {
	if os.Getenv("VAEL_DOCKER") == "" {
		t.Skip("VAEL_DOCKER is not set: remote development is verified against real containers")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is not available")
	}
	corePath := os.Getenv("VAEL_CORE_LOCAL")
	if corePath == "" {
		corePath = "dist/vael-core-linux-arm64"
	}
	if info, err := os.Stat(corePath); err != nil || info.IsDir() {
		t.Skipf("the core to install is not built: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	docker := func(args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
		return string(out), err
	}

	t.Run("Docker", func(t *testing.T) {
		name := "vael-e2e-docker"
		startKeepAliveContainer(t, ctx, docker, name)
		installCoreInContainer(t, docker, name, corePath)
		if out, err := docker("exec", name, "/bin/sh", "-c",
			`mkdir -p /workspaces/plain && printf 'hello from docker' > /workspaces/plain/README.md`); err != nil {
			t.Fatalf("preparing the project: %v: %s", err, strings.TrimSpace(out))
		}
		connection := core.Connection{Kind: core.KindDocker, Target: name, Root: "/workspaces/plain"}
		backend, err := core.Connect(ctx, connection)
		if err != nil {
			t.Fatalf("connecting to the container: %v", err)
		}
		defer backend.Close()
		checkRemoteProject(t, ctx, backend, "/workspaces/plain", "hello from docker")
		checkForwardedPort(t, ctx, docker, backend, name)
	})

	t.Run("SSH", func(t *testing.T) {
		name := "vael-e2e-ssh"
		startKeepAliveContainer(t, ctx, docker, name, "-p", "127.0.0.1::22")
		startSSHServer(t, ctx, docker, name)
		port := publishedPort(t, docker, name)
		home := configureSSHClient(t, ctx, docker, name, port)
		t.Setenv("HOME", home)
		installCoreInContainer(t, docker, name, corePath)
		if out, err := docker("exec", name, "/bin/sh", "-c",
			`mkdir -p /root/project && printf 'hello over ssh' > /root/project/README.md`); err != nil {
			t.Fatalf("preparing the project: %v: %s", err, strings.TrimSpace(out))
		}
		// No host, port or key: all of them come from ~/.ssh/config.
		connection := core.Connection{Kind: core.KindSSH, Target: "vael-e2e", Auth: "key", Root: "/root/project"}
		backend, err := connectWithRetry(ctx, connection, 15*time.Second)
		if err != nil {
			t.Fatalf("connecting over SSH: %v", err)
		}
		defer backend.Close()
		checkRemoteProject(t, ctx, backend, "/root/project", "hello over ssh")
		checkForwardedPort(t, ctx, docker, backend, name)
	})
}

// startKeepAliveContainer starts an Alpine container that stays up, with
// the ports asked of it.
func startKeepAliveContainer(t *testing.T, ctx context.Context, docker func(...string) (string, error), name string, ports ...string) {
	t.Helper()
	_, _ = docker("rm", "-f", name)
	args := []string{"run", "-d", "--name", name}
	args = append(args, ports...)
	args = append(args, "--entrypoint", "/bin/sh", "alpine:3.20", "-c", "while sleep 1000; do :; done")
	if out, err := docker(args...); err != nil {
		t.Skipf("starting a container: %v: %s", err, strings.TrimSpace(out))
	}
	t.Cleanup(func() { _, _ = docker("rm", "-f", name) })
}

// installCoreInContainer puts the core where the editor starts it, as the
// connection instructions do.
func installCoreInContainer(t *testing.T, docker func(...string) (string, error), name, corePath string) {
	t.Helper()
	if out, err := docker("cp", corePath, name+":/tmp/vael-core"); err != nil {
		t.Fatalf("copying the core: %v: %s", err, strings.TrimSpace(out))
	}
	install := `mkdir -p "$HOME/.local/share/vael/core" && mv /tmp/vael-core "$HOME/.local/share/vael/core/vael-core" && chmod +x "$HOME/.local/share/vael/core/vael-core"`
	if out, err := docker("exec", name, "/bin/sh", "-c", install); err != nil {
		t.Fatalf("installing the core: %v: %s", err, strings.TrimSpace(out))
	}
}

// startSSHServer makes the container an sshd, with root allowed by key.
func startSSHServer(t *testing.T, ctx context.Context, docker func(...string) (string, error), name string) {
	t.Helper()
	install := `apk add --no-cache openssh >/dev/null && ssh-keygen -A && mkdir -p /run/sshd /root/.ssh && echo "PermitRootLogin yes" >> /etc/ssh/sshd_config`
	if out, err := docker("exec", name, "/bin/sh", "-c", install); err != nil {
		t.Fatalf("installing sshd: %v: %s", err, strings.TrimSpace(out))
	}
}

// configureSSHClient makes a HOME whose config names the container as an
// alias with its key, and whose known_hosts trusts its host key.
func configureSSHClient(t *testing.T, ctx context.Context, docker func(...string) (string, error), name string, port int) string {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen is not available")
	}
	home := t.TempDir()
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0700); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(sshDir, "id_ed25519")
	if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("making a key: %v: %s", err, out)
	}
	if out, err := docker("cp", key+".pub", name+":/root/.ssh/authorized_keys"); err != nil {
		t.Fatalf("copying the key: %v: %s", err, strings.TrimSpace(out))
	}
	if out, err := docker("exec", name, "/bin/sh", "-c", `chown root:root /root/.ssh/authorized_keys && chmod 700 /root/.ssh && chmod 600 /root/.ssh/authorized_keys`); err != nil {
		t.Fatalf("setting the key's owner and mode: %v: %s", err, strings.TrimSpace(out))
	}
	config := fmt.Sprintf("Host vael-e2e\n  HostName 127.0.0.1\n  User root\n  Port %d\n  IdentityFile %s\n", port, key)
	if err := os.WriteFile(filepath.Join(sshDir, "config"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := docker("exec", "-d", name, "/usr/sbin/sshd", "-D", "-e"); err != nil {
		t.Fatalf("starting sshd: %v: %s", err, strings.TrimSpace(out))
	}
	waitForPort(t, ctx, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 15*time.Second)
	known := knownHostsForContainer(ctx, docker, name, port)
	if known == "" {
		t.Fatal("the container's host keys are not read")
	}
	if err := os.WriteFile(filepath.Join(sshDir, "known_hosts"), []byte(known), 0600); err != nil {
		t.Fatal(err)
	}
	return home
}

// knownHostsForContainer reads every host key the container's sshd offers,
// as known_hosts takes them for a port other than 22.
func knownHostsForContainer(ctx context.Context, docker func(...string) (string, error), name string, port int) string {
	if out, err := exec.CommandContext(ctx, "ssh-keyscan", "-p", strconv.Itoa(port), "127.0.0.1").Output(); err == nil && strings.TrimSpace(string(out)) != "" {
		return string(out)
	}
	out, _ := docker("exec", name, "/bin/sh", "-c", "cat /etc/ssh/ssh_host_*_key.pub")
	var known strings.Builder
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		fmt.Fprintf(&known, "[127.0.0.1]:%d %s %s\n", port, fields[0], fields[1])
	}
	return known.String()
}

// publishedPort is the host port docker gave the container's port 22.
func publishedPort(t *testing.T, docker func(...string) (string, error), name string) int {
	t.Helper()
	out, err := docker("port", name, "22/tcp")
	if err != nil {
		t.Fatalf("reading the published port: %v: %s", err, strings.TrimSpace(out))
	}
	address := strings.TrimSpace(strings.Split(out, "\n")[0])
	_, portText, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatalf("the published address is %q", address)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("the published port is %q", portText)
	}
	return port
}

func waitForPort(t *testing.T, ctx context.Context, address string, wait time.Duration) {
	t.Helper()
	deadline := time.Now().Add(wait)
	for {
		conn, err := net.DialTimeout("tcp", address, 500*time.Millisecond)
		if err == nil {
			conn.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s did not open: %v", address, err)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("%s did not open: %v", address, err)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// connectWithRetry tries a connection while a just-started server settles.
func connectWithRetry(ctx context.Context, connection core.Connection, wait time.Duration) (*core.Client, error) {
	deadline := time.Now().Add(wait)
	var lastErr error
	for {
		backend, err := core.Connect(ctx, connection)
		if err == nil {
			return backend, nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			return nil, lastErr
		}
		select {
		case <-ctx.Done():
			return nil, lastErr
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// checkRemoteProject proves the core runs where the project is: its files,
// a command, and the host it reports.
func checkRemoteProject(t *testing.T, ctx context.Context, backend *core.Client, root, content string) {
	t.Helper()
	info, err := backend.Info(ctx)
	if err != nil || info.OS != "linux" || info.Version == "" {
		t.Fatalf("the remote core: %+v %v", info, err)
	}
	read, err := backend.Read(ctx, root+"/README.md")
	if err != nil || read != content {
		t.Fatalf("the project file reads %q, %v", read, err)
	}
	run, err := backend.Run(ctx, root, `printf %s "$HOME"`, 30*time.Second)
	if err != nil || strings.TrimSpace(run.Output) == "" {
		t.Fatalf("running a command in the environment: %q %v", run.Output, err)
	}
}

// checkForwardedPort starts a small server in the container and reaches it
// from here through the core's port forward.
func checkForwardedPort(t *testing.T, ctx context.Context, docker func(...string) (string, error), backend *core.Client, name string) {
	t.Helper()
	serveHTTPInContainer(t, docker, name)
	forward := dialForward(t, ctx, backend, 8080, 10*time.Second)
	defer forward.Close()
	if _, err := forward.Write([]byte("GET / HTTP/1.0\r\nHost: vael\r\nConnection: close\r\n\r\n")); err != nil {
		t.Fatalf("requesting through the forward: %v", err)
	}
	done := make(chan struct {
		text string
		err  error
	}, 1)
	go func() {
		data, err := io.ReadAll(forward)
		done <- struct {
			text string
			err  error
		}{string(data), err}
	}()
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatalf("reading the answer: %v", got.err)
		}
		if !strings.Contains(got.text, "hello from vael") {
			t.Fatalf("the forwarded port answered %q", got.text)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the forwarded port did not answer")
	}
}

// serveHTTPInContainer runs a one-request HTTP answer in the container,
// using BusyBox's nc.
func serveHTTPInContainer(t *testing.T, docker func(...string) (string, error), name string) {
	t.Helper()
	serve := filepath.Join(t.TempDir(), "serve.sh")
	script := "#!/bin/sh\nread line\nprintf 'HTTP/1.0 200 OK\\r\\nContent-Length: 15\\r\\nConnection: close\\r\\n\\r\\nhello from vael'\n"
	if err := os.WriteFile(serve, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	if out, err := docker("cp", serve, name+":/tmp/vael-serve"); err != nil {
		t.Fatalf("copying the server: %v: %s", err, strings.TrimSpace(out))
	}
	if out, err := docker("exec", name, "chmod", "+x", "/tmp/vael-serve"); err != nil {
		t.Fatalf("marking the server executable: %v: %s", err, strings.TrimSpace(out))
	}
	command := `nohup sh -c 'while true; do nc -l -p 8080 -e /tmp/vael-serve; done' >/tmp/vael-http.log 2>&1 &`
	if out, err := docker("exec", name, "/bin/sh", "-c", command); err != nil {
		t.Fatalf("starting the server: %v: %s", err, strings.TrimSpace(out))
	}
}
