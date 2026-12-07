package core

import (
	"context"
	"testing"
)

// TestInfoReportsTheCore covers the handshake information the editor shows
// of a remote environment: the protocol, the core's version and the host.
func TestInfoReportsTheCore(t *testing.T) {
	value, err := Service{}.Handle(context.Background(), "info", nil)
	if err != nil {
		t.Fatal(err)
	}
	info, ok := value.(Info)
	if !ok {
		t.Fatalf("info is %T", value)
	}
	if info.Protocol != ProtocolVersion || info.Version != Version {
		t.Fatalf("info: %+v", info)
	}
	if info.OS == "" || info.Arch == "" || info.Home == "" {
		t.Fatalf("the host is not described: %+v", info)
	}
}
