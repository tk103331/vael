package main

import (
	"testing"

	"vael/internal/core"
	"vael/internal/workspace"
)

// TestForwardsAreSavedAndRestored covers the ports a session carried to
// this machine: they come back when the same project opens in the same
// environment.
func TestForwardsAreSavedAndRestored(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	defer a.closeAllForwards()
	a.root = "/home/dev/vael"
	a.connection = &core.Connection{Kind: core.KindSSH, Target: "box", Root: a.root}
	if err := a.addPortForward(0, "127.0.0.1", 5432); err != nil {
		t.Fatal(err)
	}
	saved := a.snapshot()
	if len(saved.Forwards) != 1 {
		t.Fatalf("forwards: %+v", saved.Forwards)
	}
	local := saved.Forwards[0].LocalPort
	if local <= 0 || saved.Forwards[0].RemotePort != 5432 || saved.Forwards[0].Target != "box" {
		t.Fatalf("forward: %+v", saved.Forwards[0])
	}
	// The old window is gone before the new one opens.
	a.closeAllForwards()

	b := newApp()
	defer b.shutdown()
	defer b.closeAllForwards()
	b.applyLayout(saved)
	b.root = a.root
	b.connection = &core.Connection{Kind: core.KindSSH, Target: "box", Root: a.root}
	b.restoreForwards()
	if len(b.forwards) != 1 {
		t.Fatalf("restored forwards: %+v", b.forwards)
	}
	if b.forwards[0].LocalPort != local || b.forwards[0].RemotePort != 5432 {
		t.Fatalf("restored forward: %+v", b.forwards[0])
	}
}

// TestForwardsOfAnotherProjectStayOut covers the filter: a forward saved
// for another folder or environment is not restored into this one.
func TestForwardsOfAnotherProjectStayOut(t *testing.T) {
	a := newApp()
	defer a.shutdown()
	defer a.closeAllForwards()
	a.root = "/home/dev/other"
	a.connection = &core.Connection{Kind: core.KindSSH, Target: "box", Root: a.root}
	a.pendingForwards = []workspace.PortForward{
		{Root: "/home/dev/vael", Kind: core.KindSSH, Target: "box", RemotePort: 5432},
		{Root: a.root, Kind: core.KindSSH, Target: "another-box", RemotePort: 5432},
	}
	a.restoreForwards()
	if len(a.forwards) != 0 {
		t.Fatalf("forwards of another project were restored: %+v", a.forwards)
	}
}
