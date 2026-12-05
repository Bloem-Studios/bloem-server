package storageplugin

import (
	"testing"
	"time"

	publicv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
)

func TestSessionDispensesRequestRouterOverNativeRuntime(t *testing.T) {
	m := manager(t)
	s, err := m.Ensure(t.Context(), snapshot(t))
	if err != nil {
		t.Fatal(err)
	}
	router := s.RequestRouter()
	if router == nil {
		t.Fatal("expected Session.RequestRouter() to be non-nil when manifest declares request_router.v1")
	}
	resp, err := router.TestConnection(t.Context(), &publicv1.TestConnectionRequest{
		CapabilityId: "ebooks",
		Connection:   &publicv1.RouterConnection{Id: "bsr_fixture"},
	}, RPCLimit(5*time.Second))
	if err != nil {
		t.Fatalf("TestConnection over native runtime: %v", err)
	}
	if !resp.GetOk() || resp.GetMessage() != "fixture router bsr_fixture" {
		t.Fatalf("unexpected TestConnection response: ok=%v msg=%q", resp.GetOk(), resp.GetMessage())
	}
}
