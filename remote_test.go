package main

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"vael/internal/core"
	"vael/internal/workspace"
)

// TestRemoteConnectionsKeepTheirJumpHost covers what a remote connection
// saves: the jump host rides with the profile and the session, so that a
// project behind a bastion opens the same way again.
func TestRemoteConnectionsKeepTheirJumpHost(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.root = "/srv/vael"
	a.connection = &core.Connection{
		Kind: core.KindSSH, Target: "box", Root: a.root, ProxyJump: "ops@bastion:2222",
	}
	a.environmentsPath = filepath.Join(t.TempDir(), "environments.json")
	a.profileName = "behind-a-bastion"
	a.saveConnectionProfile(*a.connection)
	if len(a.environments.Profiles) != 1 {
		t.Fatalf("profiles: %+v", a.environments.Profiles)
	}
	if got := a.environments.Profiles[0].ProxyJump; got != "ops@bastion:2222" {
		t.Fatalf("the profile's jump host is %q", got)
	}
	if got := a.currentEnvironment().ProxyJump; got != "ops@bastion:2222" {
		t.Fatalf("the environment's jump host is %q", got)
	}
	if got := a.snapshot().ConnectionProxyJump; got != "ops@bastion:2222" {
		t.Fatalf("the session's jump host is %q", got)
	}
}

// TestConnectionProblem covers what the connection dialog says before it
// lets a connection start.
func TestConnectionProblem(t *testing.T) {
	cases := []struct {
		connection core.Connection
		port       string
		want       string
	}{
		{core.Connection{Kind: core.KindSSH, Root: "/srv"}, "", "请输入 SSH 用户名@主机"},
		{core.Connection{Kind: core.KindDocker, Root: "/srv"}, "", "请选择运行中的容器"},
		{core.Connection{Kind: core.KindSSH, Target: "box"}, "", "请输入目标环境中的项目路径"},
		{core.Connection{Kind: core.KindSSH, Target: "box", Root: "srv"}, "", "项目路径需要是以 / 开头的绝对路径"},
		{core.Connection{Kind: core.KindSSH, Target: "box", Root: "/srv"}, "abc", "SSH 端口需要是 1 到 65535 之间的数字"},
		{core.Connection{Kind: core.KindSSH, Target: "-bad", Root: "/srv"}, "", "请输入有效的目标名称"},
		{core.Connection{Kind: core.KindSSH, Target: "box", Root: "/srv", ProxyJump: "-bad"}, "", "跳板机地址无效"},
		{core.Connection{Kind: core.KindSSH, Target: "box", Root: "/srv"}, "2222", ""},
		{core.Connection{Kind: core.KindDocker, Target: "container", Root: "/workspace"}, "", ""},
	}
	for _, c := range cases {
		if got := connectionProblem(c.connection, c.port); got != c.want {
			t.Errorf("%+v: %q, want %q", c.connection, got, c.want)
		}
	}
}

// TestConnectionChoicesFillTheDialog covers the saved environments and
// recent projects the dialog offers, without repeating one, and what
// choosing one fills.
func TestConnectionChoicesFillTheDialog(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.environments.Profiles = []workspace.Environment{
		{Name: "prod", Kind: core.KindSSH, Target: "box", Root: "/srv", ProxyJump: "bastion"},
		{Name: "local", Root: "/home/dev/project"},
	}
	a.environments.Recent = []workspace.Environment{
		{Kind: core.KindSSH, Target: "box", Root: "/srv", ProxyJump: "bastion"},
		{Kind: core.KindDocker, Target: "abc", Root: "/workspace"},
	}
	choices := a.connectionChoices()
	if len(choices) != 2 {
		t.Fatalf("choices: %+v", choices)
	}
	if !choices[0].profile || choices[0].env.Name != "prod" {
		t.Fatalf("the saved environment is not first: %+v", choices[0])
	}
	if choices[1].env.Kind != core.KindDocker {
		t.Fatalf("the recent project: %+v", choices[1])
	}
	a.connectionPrompt = &core.Connection{}
	a.applyConnectionChoice(choices[0].label)
	if a.connectionPrompt.Target != "box" || a.connectionPrompt.ProxyJump != "bastion" || a.profileName != "prod" {
		t.Fatalf("filled: %+v %q", a.connectionPrompt, a.profileName)
	}
	a.connectionPrompt = &core.Connection{}
	a.applyConnectionChoice(choices[1].label)
	if a.connectionPrompt.Kind != core.KindDocker || a.connectionPrompt.Target != "abc" || a.profileName != "" {
		t.Fatalf("filled recent: %+v %q", a.connectionPrompt, a.profileName)
	}
}

// TestDuplicatingAnEnvironment covers the copy action of the settings: a
// profile gets a name of its own.
func TestDuplicatingAnEnvironment(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.environmentsPath = filepath.Join(t.TempDir(), "environments.json")
	profile := workspace.Environment{
		Name: "prod", Kind: core.KindSSH, Target: "box", Root: "/srv", ProxyJump: "bastion",
	}
	a.environments.Profiles = []workspace.Environment{profile}
	a.duplicateEnvironment(profile)
	if len(a.environments.Profiles) != 2 {
		t.Fatalf("profiles: %+v", a.environments.Profiles)
	}
	copied := a.environments.Profiles[1]
	if copied.Name != "prod 副本" || copied.Target != "box" || copied.ProxyJump != "bastion" {
		t.Fatalf("copied: %+v", copied)
	}
	a.duplicateEnvironment(profile)
	if a.environments.Profiles[2].Name != "prod 副本 2" {
		t.Fatalf("the second copy is %q", a.environments.Profiles[2].Name)
	}
}
func TestTheStatusBarNamesTheRemoteHost(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	a.connection = &core.Connection{Kind: core.KindSSH, Target: "box", Root: "/srv"}
	a.environmentInfo = core.Info{OS: "linux", Arch: "arm64", Version: core.Version}
	tt := ui.NewTester(a.view, 1280, 840)
	tt.Frame()
	if !tt.HasText("已连接 · SSH · linux/arm64") {
		t.Fatalf("the status bar: %v", tt.Texts())
	}
}
