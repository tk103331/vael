package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDevcontainerIsReadAsTheFormatAllows covers the comments, the trailing
// commas, the ports and the workspace folder of a devcontainer.json.
func TestDevcontainerIsReadAsTheFormatAllows(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".devcontainer")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	text := `{
		// The name the editor shows.
		"name": "Demo",
		"image": "golang:1.24",
		"forwardPorts": [8080, "127.0.0.1:5432", 8080,],
		"containerEnv": {"APP_ENV": "dev"},
	}`
	if err := os.WriteFile(filepath.Join(dir, "devcontainer.json"), []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	config, err := FindDevcontainer(root)
	if err != nil {
		t.Fatal(err)
	}
	if config.Name != "Demo" || config.Image != "golang:1.24" {
		t.Fatalf("config: %+v", config)
	}
	if len(config.ForwardPorts) != 2 || config.ForwardPorts[0] != 8080 || config.ForwardPorts[1] != 5432 {
		t.Fatalf("ports: %+v", config.ForwardPorts)
	}
	if config.ContainerEnv["APP_ENV"] != "dev" {
		t.Fatalf("env: %+v", config.ContainerEnv)
	}
	if got := config.DefaultWorkspaceFolder(); got != "/workspaces/"+filepath.Base(root) {
		t.Fatalf("workspace folder %q", got)
	}
}

// TestDevcontainerReadsABuild covers a build of a Dockerfile, whose paths are
// relative to the context of the devcontainer.
func TestDevcontainerReadsABuild(t *testing.T) {
	config, err := ParseDevcontainer("/project/.devcontainer/devcontainer.json", []byte(`{
		"build": {"dockerfile": "Dockerfile", "context": ".."},
		"workspaceFolder": "/src",
		"appPort": 3000
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if config.Dockerfile != "Dockerfile" || config.Context != ".." {
		t.Fatalf("build: %+v", config)
	}
	if config.DefaultWorkspaceFolder() != "/src" {
		t.Fatalf("workspace folder %q", config.DefaultWorkspaceFolder())
	}
	if len(config.ForwardPorts) != 1 || config.ForwardPorts[0] != 3000 {
		t.Fatalf("ports: %+v", config.ForwardPorts)
	}
}

func TestDevcontainerNeedsASource(t *testing.T) {
	if _, err := ParseDevcontainer("/p/devcontainer.json", []byte(`{"name": "Nothing"}`)); err == nil {
		t.Fatal("a devcontainer without image, build or compose was accepted")
	}
}

// TestDevcontainerReadsCommandsMountsAndVariables covers what a container
// needs besides its image: the mounts, the commands that initialize it, and
// the variables those hold.
func TestDevcontainerReadsCommandsMountsAndVariables(t *testing.T) {
	text := `{
		"image": "alpine",
		"workspaceFolder": "/workspaces/${localWorkspaceFolderBasename}",
		"mounts": [
			{"type": "bind", "source": "${localWorkspaceFolder}/data", "target": "/data", "readOnly": true},
			"type=volume,source=cache,target=/cache"
		],
		"remoteEnv": {"REMOTE": "one"},
		"postCreateCommand": ["npm", "install"],
		"postStartCommand": {"a": "echo one", "b": ["sh", "-c", "echo two"]}
	}`
	config, err := ParseDevcontainer("/home/dev/vael/.devcontainer/devcontainer.json", []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	config.Root = "/home/dev/vael"
	if got := config.DefaultWorkspaceFolder(); got != "/workspaces/vael" {
		t.Fatalf("workspace folder %q", got)
	}
	if len(config.Mounts) != 2 {
		t.Fatalf("mounts: %+v", config.Mounts)
	}
	mount := config.Expand(config.Mounts[0], config.Root, "/workspaces/vael")
	if !strings.Contains(mount, "source=/home/dev/vael/data") || !strings.Contains(mount, "readonly") {
		t.Fatalf("the bind mount is %q", mount)
	}
	if len(config.PostCreate) != 1 || config.PostCreate[0] != "'npm' 'install'" {
		t.Fatalf("postCreate: %+v", config.PostCreate)
	}
	if len(config.PostStart) != 2 || config.PostStart[0] != "echo one" {
		t.Fatalf("postStart: %+v", config.PostStart)
	}
	if config.RemoteEnv["REMOTE"] != "one" {
		t.Fatalf("remoteEnv: %+v", config.RemoteEnv)
	}
	if got := config.Expand("${containerEnv:REMOTE}", config.Root, "/workspaces/vael"); got != "" {
		t.Fatalf("containerEnv lookup: %q", got)
	}
	if got := config.Expand("${localEnv:HOME}", config.Root, "/workspaces/vael"); got == "" {
		t.Fatal("the local environment was not read")
	}
}
