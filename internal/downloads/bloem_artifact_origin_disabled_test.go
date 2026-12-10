package downloads

// Bloem's copy of the tests for the upstream candidate fix that keeps a
// disabled node's prepared files (temporary seam; see contracts/seams.txt).
// Delete this file when Silo merges its version.

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/nodepool"
)

func TestNodeAwarePreparerReportsDisabledOrigin(t *testing.T) {
	p := newPoolPreparer(nil)
	p.remote = &recordingRemotePreparer{}
	p.SetOriginLookup(staticArtifactOriginLookup{node: &nodepool.Node{
		ID: 17, Type: nodepool.NodeTypeTranscode, URL: "http://node", Enabled: false,
	}})
	err := p.ResolveArtifact(context.Background(), &Artifact{OriginNodeID: 17, OriginNodeURL: "http://node", OriginArtifactID: "artifact-1"})
	if !errors.Is(err, ErrArtifactOriginDisabled) || !errors.Is(err, ErrArtifactOriginRemoved) {
		t.Fatalf("ResolveArtifact error = %v, want both ErrArtifactOriginDisabled and ErrArtifactOriginRemoved", err)
	}
}

func TestArtifactRecoveryKeepsFilesOnDisabledNode(t *testing.T) {
	repo, pool, fileID := newArtifactTestRepo(t)
	ctx := context.Background()
	var ids []string
	for i := range 2 {
		row, _, err := repo.EnsureQueued(ctx, newArtifact(t, fileID, fmt.Sprintf("hash-disabled-origin-%d", i)))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.ClaimNext(ctx, "worker", time.Minute, nil); err != nil {
			t.Fatal(err)
		}
		if applied, err := repo.MarkReady(ctx, row.ID, "worker", row.OutputPath, 17, "http://transcode", "", fmt.Sprintf("artifact-disabled-%d", i), 4242, nil); err != nil || !applied {
			t.Fatalf("MarkReady = (%v, %v)", applied, err)
		}
		ids = append(ids, row.ID)
	}

	preparer := &lifecycleTestPreparer{resolveErr: fmt.Errorf("%w: %w", ErrArtifactOriginDisabled, ErrArtifactOriginRemoved)}
	manager := &ArtifactManager{repo: repo, downloads: NewRepository(pool), preparer: preparer}
	manager.recoverReadyArtifacts(ctx)

	for i, id := range ids {
		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if !artifactReady(got) || got.OriginNodeID != 17 || got.OriginArtifactID != fmt.Sprintf("artifact-disabled-%d", i) {
			t.Fatalf("artifact %d after recovery = status %q node %d locator %q, want it ready on node 17", i, got.Status, got.OriginNodeID, got.OriginArtifactID)
		}
	}
	if len(preparer.statIDs) != 0 {
		t.Fatalf("stat calls = %v, want none for a disabled node", preparer.statIDs)
	}
	var events int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM download_storage_events WHERE artifact_id = ANY($1)`, ids).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 0 {
		t.Fatalf("storage events = %d, want none: the files were not missing", events)
	}
}
