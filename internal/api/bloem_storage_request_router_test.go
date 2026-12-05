package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"github.com/Silo-Server/silo-server/internal/bookrequests"
	"github.com/Silo-Server/silo-server/internal/requests"
	"github.com/google/uuid"
)

type storageRequestReaderFixture struct {
	integration *bookrequests.StorageRequestIntegration
	err         error
}

func (f storageRequestReaderFixture) GetStorageRequestIntegration(context.Context, string) (*bookrequests.StorageRequestIntegration, error) {
	return f.integration, f.err
}

type audiobookStorageRouterClientFixture struct {
	requests.RouterClient
	fulfillIn    *pluginv1.FulfillRequest
	fulfillOut   *pluginv1.FulfillResponse
	checkIn      *pluginv1.CheckStatusRequest
	checkOut     *pluginv1.CheckStatusResponse
	fulfillError error
	checkError   error
}

func (f *audiobookStorageRouterClientFixture) Fulfill(_ context.Context, in *pluginv1.FulfillRequest) (*pluginv1.FulfillResponse, error) {
	f.fulfillIn = in
	return f.fulfillOut, f.fulfillError
}

func (f *audiobookStorageRouterClientFixture) CheckStatus(_ context.Context, in *pluginv1.CheckStatusRequest) (*pluginv1.CheckStatusResponse, error) {
	f.checkIn = in
	return f.checkOut, f.checkError
}

func TestEbookRouterStorageBackedOmitsHostCredentialsAndChecksReceipt(t *testing.T) {
	const connID = "bsr_storage-ebook-1"
	input := bookrequests.DispatchInput{
		Request: bookrequests.Request{ID: "host-request", ISBN: "9780306406157", MediaType: "book", Title: "Book"},
		Integration: bookrequests.EbookIntegration{
			ID:             connID,
			InstallationID: 1000000042,
			CapabilityID:   bookrequests.EbookStorageCapabilityID,
			StorageBacked:  true,
		},
		IdempotencyKey: "host-request",
	}
	raw, err := json.Marshal(map[string]string{
		"kind":       "monitoring",
		"id":         "42",
		"isbn":       input.Request.ISBN,
		"format":     "epub",
		"request_id": input.Request.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	receipt := "bwh1." + base64.RawURLEncoding.EncodeToString(raw)
	client := &ebookRouterFixture{
		target: &pluginv1.FulfillmentTarget{
			ConnectionId: connID,
			Quality:      "epub",
			ExternalId:   receipt,
			Status:       "queued",
		},
	}
	adapter := bloemEbookRouter{
		storage: storageRequestReaderFixture{
			integration: &bookrequests.StorageRequestIntegration{
				ID:             connID,
				InstallationID: 1000000042,
				CapabilityID:   bookrequests.EbookStorageCapabilityID,
				Enabled:        true,
				PluginConfig:   map[string]any{},
			},
		},
		resolver:  ebookResolverFixture{client},
		validator: ebookValidatorFixture{},
	}
	out, err := adapter.Fulfill(t.Context(), input)
	if err != nil || out.ExternalID != receipt || out.Status != "queued" {
		t.Fatalf("storage-backed ebook fulfill: %+v %v", out, err)
	}
	if len(client.input.GetConnections()) != 1 {
		t.Fatalf("expected 1 connection, got %d", len(client.input.GetConnections()))
	}
	conn := client.input.GetConnections()[0]
	if conn.GetId() != connID || conn.GetBaseUrl() != "" || conn.GetApiKey() != "" {
		t.Fatalf("storage-backed connection must omit host URL/API key: id=%q url=%q key=%q", conn.GetId(), conn.GetBaseUrl(), conn.GetApiKey())
	}

	// Explicit PDF format requires allow_pdf: true in plugin_config.
	adapter.storage = storageRequestReaderFixture{
		integration: &bookrequests.StorageRequestIntegration{
			ID:             connID,
			InstallationID: 1000000042,
			CapabilityID:   bookrequests.EbookStorageCapabilityID,
			Enabled:        true,
			PluginConfig:   map[string]any{"preferred_format": "pdf"},
		},
	}
	if _, err = adapter.Fulfill(t.Context(), input); !errors.Is(err, bookrequests.ErrInvalid) {
		t.Fatalf("expected ErrInvalid for pdf without allow_pdf, got %v", err)
	}
}

func TestAudiobookRouterStorageBackedOmitsHostCredentialsAndParsesBookwarehouseEnvelopes(t *testing.T) {
	const connID = "bsr_storage-audio-1"
	submissionID := uuid.NewString()
	input := bookrequests.AudiobookDispatchInput{
		Request: bookrequests.Request{ID: submissionID, MediaType: "audiobook", Title: "Synthetic Saga", Author: "J. Doe"},
		Integration: bookrequests.AudiobookIntegration{
			ID:             connID,
			InstallationID: 1000000099,
			CapabilityID:   bookrequests.AudiobookBookwarehouseCapabilityID,
			Bookwarehouse:  true,
			StorageBacked:  true,
		},
		SubmissionID: submissionID,
		Attempt:      1,
	}
	receiptRaw, err := json.Marshal(bookrequests.AudiobookReceipt{
		Kind:       "qbittorrent",
		ID:         "cccccccccccccccccccccccccccccccccccccccc",
		RequestID:  submissionID,
		Attempt:    1,
		Client:     "0123456789abcdef",
		Confirmed:  true,
		Sel:        "Synthetic Saga by J. Doe",
		TorrentID:  "4711",
		NormTitle:  "synthetic saga",
		NormAuthor: "j doe",
	})
	if err != nil {
		t.Fatal(err)
	}
	receipt := "abr1." + base64.RawURLEncoding.EncodeToString(receiptRaw)
	selectMsgRaw, err := json.Marshal(map[string]any{"v": 1, "phase": "select", "outcome": "handed_off"})
	if err != nil {
		t.Fatal(err)
	}
	verifyMsgRaw, err := json.Marshal(map[string]any{"v": 1, "phase": "verify", "outcome": "verified", "audiobook_id": "bw-audio-77"})
	if err != nil {
		t.Fatal(err)
	}

	client := &audiobookStorageRouterClientFixture{
		fulfillOut: &pluginv1.FulfillResponse{
			Message: "abd1." + base64.RawURLEncoding.EncodeToString(selectMsgRaw),
			Targets: []*pluginv1.FulfillmentTarget{{
				ConnectionId:   connID,
				Quality:        "audiobook",
				ExternalId:     receipt,
				Status:         "queued",
				ExternalStatus: "queued",
			}},
		},
		checkOut: &pluginv1.CheckStatusResponse{
			Statuses: []*pluginv1.TargetStatus{{
				ConnectionId:   connID,
				Quality:        "audiobook",
				Status:         "completed",
				ExternalStatus: "verified",
				Message:        "abd1." + base64.RawURLEncoding.EncodeToString(verifyMsgRaw),
			}},
		},
	}
	adapter := bloemAudiobookRouter{
		storage: storageRequestReaderFixture{
			integration: &bookrequests.StorageRequestIntegration{
				ID:             connID,
				InstallationID: 1000000099,
				CapabilityID:   bookrequests.AudiobookBookwarehouseCapabilityID,
				Enabled:        true,
				PluginConfig:   map[string]any{},
			},
		},
		resolver:  ebookResolverFixture{client},
		validator: audiobookValidatorFixture{},
	}

	out, err := adapter.Fulfill(t.Context(), input)
	if err != nil || out.Kind != bookrequests.AudiobookHandedOff || out.Receipt.ExternalID != receipt {
		t.Fatalf("storage-backed audiobook fulfill: %+v %v", out, err)
	}
	if len(client.fulfillIn.GetConnections()) != 1 {
		t.Fatalf("expected 1 connection, got %d", len(client.fulfillIn.GetConnections()))
	}
	conn := client.fulfillIn.GetConnections()[0]
	if conn.GetId() != connID || conn.GetBaseUrl() != "" || conn.GetApiKey() != "" {
		t.Fatalf("storage-backed audiobook connection must omit host URL/API key: id=%q url=%q key=%q", conn.GetId(), conn.GetBaseUrl(), conn.GetApiKey())
	}

	statusOut, err := adapter.CheckStatus(t.Context(), input, out.Receipt)
	if err != nil || statusOut.ProviderStatus != "completed" || statusOut.Decision == nil || statusOut.Decision.AudiobookID != "bw-audio-77" {
		t.Fatalf("storage-backed audiobook check status: %+v %v", statusOut, err)
	}

	// service_kind in plugin_config stays rejected.
	adapter.storage = storageRequestReaderFixture{
		integration: &bookrequests.StorageRequestIntegration{
			ID:             connID,
			InstallationID: 1000000099,
			CapabilityID:   bookrequests.AudiobookBookwarehouseCapabilityID,
			Enabled:        true,
			PluginConfig:   map[string]any{"service_kind": "sonarr"},
		},
	}
	if _, err = adapter.Fulfill(t.Context(), input); !errors.Is(err, bookrequests.ErrInvalid) {
		t.Fatalf("expected ErrInvalid for service_kind, got %v", err)
	}
}
