package nativestorage

import (
	"context"
	"errors"
	"time"

	publicv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/Silo-Server/silo-server/internal/storageplugin"
)

const (
	// Bookwarehouse request_router.v1 Fulfill calls may wait up to 30s (ebooks)
	// or 70s (audiobooks). Override storageplugin's 10s default unary RPC limit
	// while still honoring caller deadlines and session revocation.
	requestRouterFulfillTimeout = 75 * time.Second
	requestRouterControlTimeout = 40 * time.Second
)

// NativeRequestRouterClient invokes request_router.v1 RPCs on a resident native
// storage plugin process managed by Host. Each RPC acquires Host admission so
// Shutdown drains in-flight request router calls cleanly, re-verifies the
// authorized snapshot, and passes an explicit RPCLimit.
type NativeRequestRouterClient struct {
	host           *Host
	sourceKey      uuid.UUID
	ownerID        uuid.UUID
	installationID int
	capabilityID   string
}

// RequestRouterClient resolves an authorized native storage installation that
// declares request_router.v1 for capabilityID and returns a client implementing
// requests.RouterClient.
func (h *Host) RequestRouterClient(ctx context.Context, installationID int, capabilityID string) (*NativeRequestRouterClient, error) {
	if h == nil || h.Registry == nil || h.Manager == nil || installationID <= 0 || capabilityID == "" {
		return nil, storageplugin.ErrUnavailable
	}
	release, err := h.AcquireOpen()
	if err != nil {
		return nil, err
	}
	defer release()
	sourceKey, ownerID, err := h.Registry.RequestRouterSourceByInstallation(ctx, installationID)
	if err != nil {
		return nil, err
	}
	snap, err := h.Registry.Snapshot(ctx, sourceKey, ownerID)
	if err != nil {
		return nil, err
	}
	if snap.Installation == nil || snap.Installation.ID != installationID {
		return nil, storageplugin.ErrUnavailable
	}
	if !storageplugin.ManifestHasRequestRouter(snap.Manifest, capabilityID) {
		return nil, status.Error(codes.Unimplemented, "native storage provider does not declare requested request_router.v1 capability")
	}
	return &NativeRequestRouterClient{
		host:           h,
		sourceKey:      sourceKey,
		ownerID:        ownerID,
		installationID: installationID,
		capabilityID:   capabilityID,
	}, nil
}

func (c *NativeRequestRouterClient) borrow(ctx context.Context) (publicv1.RequestRouterClient, func(), error) {
	if c == nil || c.host == nil || c.host.Registry == nil || c.host.Manager == nil {
		return nil, nil, storageplugin.ErrUnavailable
	}
	release, err := c.host.AcquireOpen()
	if err != nil {
		return nil, nil, err
	}
	snap, err := c.host.Registry.Snapshot(ctx, c.sourceKey, c.ownerID)
	if err != nil {
		release()
		return nil, nil, err
	}
	if snap.Installation == nil || snap.Installation.ID != c.installationID {
		release()
		return nil, nil, storageplugin.ErrUnavailable
	}
	if !storageplugin.ManifestHasRequestRouter(snap.Manifest, c.capabilityID) {
		release()
		return nil, nil, status.Error(codes.Unimplemented, "native storage provider does not declare requested request_router.v1 capability")
	}
	session, err := c.host.Manager.Ensure(ctx, storageplugin.Snapshot{
		InstallationID:   snap.Installation.ID,
		Generation:       snap.Generation,
		BinaryPath:       snap.Installation.InstallPath,
		ExpectedChecksum: snap.ArtifactChecksum,
		Manifest:         snap.Manifest,
		Config:           snap.Config,
		Enabled:          true,
		NativeOnly:       true,
	})
	if err != nil {
		release()
		return nil, nil, err
	}
	router := session.RequestRouter()
	if router == nil {
		release()
		return nil, nil, errors.New("native storage session has no request router client")
	}
	return router, release, nil
}

func (c *NativeRequestRouterClient) Fulfill(ctx context.Context, req *publicv1.FulfillRequest) (*publicv1.FulfillResponse, error) {
	router, release, err := c.borrow(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	return router.Fulfill(ctx, req, storageplugin.RPCLimit(requestRouterFulfillTimeout))
}

func (c *NativeRequestRouterClient) CheckStatus(ctx context.Context, req *publicv1.CheckStatusRequest) (*publicv1.CheckStatusResponse, error) {
	router, release, err := c.borrow(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	return router.CheckStatus(ctx, req, storageplugin.RPCLimit(requestRouterControlTimeout))
}

func (c *NativeRequestRouterClient) ListConfigOptions(ctx context.Context, req *publicv1.ListConfigOptionsRequest) (*publicv1.ListConfigOptionsResponse, error) {
	router, release, err := c.borrow(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	return router.ListConfigOptions(ctx, req, storageplugin.RPCLimit(requestRouterControlTimeout))
}

func (c *NativeRequestRouterClient) TestConnection(ctx context.Context, req *publicv1.TestConnectionRequest) (*publicv1.TestConnectionResponse, error) {
	router, release, err := c.borrow(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	return router.TestConnection(ctx, req, storageplugin.RPCLimit(requestRouterControlTimeout))
}

func (c *NativeRequestRouterClient) Validate(ctx context.Context, req *publicv1.ValidateRequest) (*publicv1.ValidateResponse, error) {
	router, release, err := c.borrow(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	return router.Validate(ctx, req, storageplugin.RPCLimit(requestRouterControlTimeout))
}

var _ grpc.CallOption = storageplugin.RPCLimit(0)
