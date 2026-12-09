package adminpeople

import (
	"testing"

	"github.com/Silo-Server/silo-server/internal/access"
	"github.com/Silo-Server/silo-server/internal/entitlements"
)

// promotePlatformAdmin makes the fixture's owner a platform administrator, so
// a job run with AuthorityPlatformAdmin passes the actor checks.
func (f *peopleFixture) promotePlatformAdmin(t *testing.T) {
	t.Helper()
	if _, err := f.pool.Exec(f.ctx, `UPDATE users SET role='admin' WHERE id=$1`, f.ownerID); err != nil {
		t.Fatal(err)
	}
}

// An organization administrator's cohort move must keep the account limits the
// platform or the storefront set (here a login held to one stream, one profile
// and no downloads). Only a platform job clears them.
func TestPolicyBulkJobByOrganizationAdminKeepsPlatformAccountLimits(t *testing.T) {
	fixture := newPeopleFixture(t)
	store := entitlements.NewTemplateStore(fixture.pool)
	standard := ensurePreviewCohort(t, fixture, store, "standard", 1)
	premium := ensurePreviewCohort(t, fixture, store, "premium", 1)
	assignAccountAndInheritedProfiles(t, fixture, fixture.sharedAccountID, int64(fixture.groupA), standard.AccessGroupID)
	if _, err := fixture.pool.Exec(fixture.ctx, `
		UPDATE users SET max_streams=1,download_allowed=false,max_profiles=1
		WHERE id=$1`, fixture.sharedAccountID); err != nil {
		t.Fatal(err)
	}
	var premiumMaxProfiles int
	if err := fixture.pool.QueryRow(fixture.ctx, `SELECT max_profiles FROM access_groups WHERE id=$1`, premium.AccessGroupID).Scan(&premiumMaxProfiles); err != nil {
		t.Fatal(err)
	}
	if premiumMaxProfiles == 1 {
		t.Fatal("test needs a premium cohort whose profile limit differs from the held one")
	}

	selection, err := fixture.service.CreateSelection(fixture.ctx, fixture.orgA, Filter{Query: "shared@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	command := PolicyCommand{Kind: PolicyAssignEntitlementCohort, CohortID: premium.ID}
	ctx := WithMutationActor(fixture.ctx, MutationActor{AccountID: fixture.ownerID, Authority: AuthorityOrganizationAdmin, MembershipID: fixture.ownerMembershipID, SecurityRevision: 1, PolicyRevision: 1, RequestID: "policy-keeps-limits"})
	preview, err := fixture.service.PreviewPolicy(ctx, fixture.orgA, fixture.ownerID, selection.Token, command)
	if err != nil {
		t.Fatal(err)
	}
	queued, err := fixture.service.EnqueuePolicyBulk(ctx, fixture.orgA, fixture.ownerID, PolicyBulkAction{
		SelectionToken: selection.Token, ConfirmationToken: preview.ConfirmationToken,
		IdempotencyKey: "policy-keeps-limits", Command: command,
	})
	if err != nil {
		t.Fatal(err)
	}
	completed, err := fixture.service.ProcessBulkJob(ctx, fixture.orgA, queued.JobID)
	if err != nil || completed.Succeeded != 1 {
		t.Fatalf("completed=%+v err=%v", completed, err)
	}

	var groupID int64
	var maxStreams, maxProfiles *int
	var downloadAllowed *bool
	if err := fixture.pool.QueryRow(fixture.ctx, `SELECT access_group_id,max_streams,max_profiles,download_allowed FROM users WHERE id=$1`, fixture.sharedAccountID).Scan(&groupID, &maxStreams, &maxProfiles, &downloadAllowed); err != nil {
		t.Fatal(err)
	}
	if groupID != premium.AccessGroupID {
		t.Fatalf("access group=%d, want the premium cohort's %d", groupID, premium.AccessGroupID)
	}
	if maxStreams == nil || *maxStreams != 1 || maxProfiles == nil || *maxProfiles != 1 || downloadAllowed == nil || *downloadAllowed {
		t.Fatalf("account limits max_streams=%v max_profiles=%v download_allowed=%v, want 1/1/false kept", maxStreams, maxProfiles, downloadAllowed)
	}
	actual, err := store.GetAccountPolicy(fixture.ctx, fixture.orgA, fixture.sharedAccountID)
	if err != nil {
		t.Fatal(err)
	}
	if actual.Policy.MaxStreams != 1 || actual.Policy.MaxProfiles != 1 || actual.Policy.DownloadAllowed {
		t.Fatalf("effective policy=%+v, want the held limits", actual.Policy)
	}
}

// After an organization administrator moves every profile of a member to a
// narrower group, the member's account group stays wide. The household must
// then name a profile: a request without one would resolve through the wide
// account group (access.HouseholdProfileGroupsDiffer feeds the v2 household
// gate).
func TestBulkAssignGroupLeavesHouseholdRequiringAProfile(t *testing.T) {
	fixture := newPeopleFixture(t)
	narrow := fixture.addGroup(t, fixture.orgA, "Narrow", false)
	if _, err := fixture.pool.Exec(fixture.ctx, `UPDATE users SET access_group_id=$2 WHERE id=$1`, fixture.sharedAccountID, fixture.groupA); err != nil {
		t.Fatal(err)
	}
	if differ, err := access.HouseholdProfileGroupsDiffer(fixture.ctx, fixture.pool, fixture.sharedAccountID); err != nil || differ {
		t.Fatalf("before the move differ=%v err=%v, want false", differ, err)
	}
	selection, err := fixture.service.CreateSelection(fixture.ctx, fixture.orgA, Filter{Query: "shared@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithMutationActor(fixture.ctx, MutationActor{AccountID: fixture.ownerID, Authority: AuthorityOrganizationAdmin, RequestID: "narrow-profiles"})
	queued, err := fixture.service.EnqueueBulk(ctx, fixture.orgA, fixture.ownerID, BulkAction{SelectionToken: selection.Token, Kind: BulkAssignGroup, GroupID: &narrow})
	if err != nil {
		t.Fatal(err)
	}
	completed, err := fixture.service.ProcessBulkJob(ctx, fixture.orgA, queued.JobID)
	if err != nil || completed.Succeeded != 1 {
		t.Fatalf("completed=%+v err=%v", completed, err)
	}
	fixture.assertProfileGroup(t, fixture.sharedAccountID, fixture.profileA, narrow)
	if differ, err := access.HouseholdProfileGroupsDiffer(fixture.ctx, fixture.pool, fixture.sharedAccountID); err != nil || !differ {
		t.Fatalf("after the move differ=%v err=%v, want true", differ, err)
	}
	// An admin account is never capped by a group, so its profiles widen nothing.
	if _, err := fixture.pool.Exec(fixture.ctx, `UPDATE users SET role='admin' WHERE id=$1`, fixture.sharedAccountID); err != nil {
		t.Fatal(err)
	}
	if differ, err := access.HouseholdProfileGroupsDiffer(fixture.ctx, fixture.pool, fixture.sharedAccountID); err != nil || differ {
		t.Fatalf("admin account differ=%v err=%v, want false", differ, err)
	}
}
