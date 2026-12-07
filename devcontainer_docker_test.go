package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vael/internal/core"
	"vael/internal/workspace"
)

// TestDevcontainerEndToEndWithDocker starts a real devcontainer with the
// local Docker daemon, installs the core in it, and proves the pieces a
// user touches: the mounted files, containerEnv, a command that runs in the
// container, and a port of the container reached from this machine.
//
//	VAEL_DOCKER=1 VAEL_CORE_LOCAL=/tmp/vael-core-linux-arm64 \
//	  go test -run TestDevcontainerEndToEndWithDocker .
func TestDevcontainerEndToEndWithDocker(t *testing.T) {
	if os.Getenv("VAEL_DOCKER") == "" {
		t.Skip("VAEL_DOCKER is not set: Docker is verified against a real container")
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

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("hello from vael"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "extra"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "extra", "proof.txt"), []byte("mount works"), 0644); err != nil {
		t.Fatal(err)
	}
	text := `{
		"name": "vael-e2e",
		"image": "alpine:3.20",
		"workspaceFolder": "/workspaces/${localWorkspaceFolderBasename}",
		"containerEnv": {"VAEL_E2E": "yes"},
		"forwardPorts": [8080],
		"mounts": [{"type": "bind", "source": "${localWorkspaceFolder}/extra", "target": "/mnt/extra", "readOnly": true}],
		"postCreateCommand": "printf %s \"$VAEL_E2E\" > .env-value && printf created > .created",
		"postStartCommand": "printf started > .started"
	}`
	config, err := workspace.ParseDevcontainer(filepath.Join(root, ".devcontainer", "devcontainer.json"), []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	config.Root = root

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	id, folder, err := startDevcontainer(ctx, "", *config)
	if err != nil {
		t.Fatalf("starting the devcontainer: %v", err)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", id).Run() })
	if want := "/workspaces/" + filepath.Base(root); folder != want {
		t.Fatalf("the workspace folder is %q, want %q", folder, want)
	}
	docker := func(args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
		return string(out), err
	}
	if out, err := docker("cp", corePath, id+":/tmp/vael-core"); err != nil {
		t.Fatalf("copying the core: %v: %s", err, strings.TrimSpace(out))
	}
	install := `mkdir -p "$HOME/.local/share/vael/core" && mv /tmp/vael-core "$HOME/.local/share/vael/core/vael-core" && chmod +x "$HOME/.local/share/vael/core/vael-core"`
	if out, err := docker("exec", "--", id, "/bin/sh", "-c", install); err != nil {
		t.Fatalf("installing the core: %v: %s", err, strings.TrimSpace(out))
	}

	connection := core.Connection{Kind: core.KindDocker, Target: id, Root: folder}
	backend, err := core.Connect(ctx, connection)
	if err != nil {
		t.Fatalf("connecting to the container's core: %v", err)
	}
	defer backend.Close()

	// The project is mounted where the devcontainer says, and reads through
	// the core running in the container.
	read, err := backend.Read(ctx, folder+"/README.md")
	if err != nil || read != "hello from vael" {
		t.Fatalf("the mounted file reads %q, %v", read, err)
	}
	// containerEnv reaches the commands of the container.
	run, err := backend.Run(ctx, folder, `printf %s "$VAEL_E2E"`, 30*time.Second)
	if err != nil {
		t.Fatalf("running a command: %v", err)
	}
	if strings.TrimSpace(run.Output) != "yes" {
		t.Fatalf("containerEnv: %q", run.Output)
	}
	// The extra mount, the postCreate and postStart commands ran.
	for name, want := range map[string]string{
		"extra/proof.txt": "mount works",
		".created":        "created",
		".started":        "started",
		".env-value":      "yes",
	} {
		path := folder + "/" + name
		if name == "extra/proof.txt" {
			path = "/mnt/extra/proof.txt"
		}
		got, err := backend.Read(ctx, path)
		if err != nil || got != want {
			t.Fatalf("%s reads %q, %v, want %q", path, got, err, want)
		}
	}

	// A server of the container, reached from this machine through the
	// core's port forward. BusyBox has nc but not httpd, so a small script
	// answers each connection.
	serve := filepath.Join(root, ".vael-e2e-serve")
	script := "#!/bin/sh\nread line\nprintf 'HTTP/1.0 200 OK\\r\\nContent-Length: 15\\r\\nConnection: close\\r\\n\\r\\nhello from vael'\n"
	if err := os.WriteFile(serve, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	if out, err := docker("cp", serve, id+":/tmp/vael-serve"); err != nil {
		t.Fatalf("copying the server: %v: %s", err, strings.TrimSpace(out))
	}
	if out, err := docker("exec", id, "chmod", "+x", "/tmp/vael-serve"); err != nil {
		t.Fatalf("marking the server executable: %v: %s", err, strings.TrimSpace(out))
	}
	server := `nohup sh -c 'while true; do nc -l -p 8080 -e /tmp/vael-serve; done' >/tmp/vael-http.log 2>&1 &`
	if _, err := backend.Run(ctx, folder, server, 30*time.Second); err != nil {
		t.Fatalf("starting the container's server: %v", err)
	}
	forward := dialForward(t, ctx, backend, 8080, 10*time.Second)
	defer forward.Close()
	if _, err := forward.Write([]byte("GET /README.md HTTP/1.0\r\nHost: vael\r\nConnection: close\r\n\r\n")); err != nil {
		t.Fatalf("requesting through the forward: %v", err)
	}
	type answer struct {
		text string
		err  error
	}
	done := make(chan answer, 1)
	go func() {
		data, err := io.ReadAll(forward)
		done <- answer{string(data), err}
	}()
	select {
	case got := <-done:
		if got.err != nil && !errors.Is(got.err, io.EOF) {
			t.Fatalf("reading the answer: %v", got.err)
		}
		if !strings.Contains(got.text, "HTTP/1.") || !strings.Contains(got.text, "hello from vael") {
			t.Fatalf("the forwarded port answered %q", got.text)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the forwarded port did not answer")
	}
}

func dialForward(t *testing.T, ctx context.Context, backend *core.Client, port int, wait time.Duration) *core.Forward {
	t.Helper()
	deadline := time.Now().Add(wait)
	var lastErr error
	for {
		forward, err := backend.Forward(ctx, "127.0.0.1", port)
		if err == nil {
			return forward
		}
		lastErr = err
		if time.Now().After(deadline) {
			t.Fatalf("the container's port did not open: %v", lastErr)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("the container's port did not open: %v", lastErr)
		case <-time.After(200 * time.Millisecond):
		}
	}
}
