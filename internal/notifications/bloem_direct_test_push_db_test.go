package notifications

// Bloem-owned database test for the Direct test app's push route
// (bloem_direct_test_push.go): an administrator test push to a device the
// test app registered through Silo's route, with its marked device_id, goes
// to Bloem's relay with Bloem's credential, while the same account's store-app
// device keeps Silo's relay and Silo's credential.

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestBloemDirectTestAndroidPushTestReachesBloemRelay(t *testing.T) {
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	t.Setenv(bloemPushRelayDevelopmentEnv, "")
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(pool.Close)

	prefix := fmt.Sprintf("testpush-direct-%d", time.Now().UnixNano())
	account, _ := seedPushScopeAccounts(t, pool, prefix)
	profile := prefix + "-default"

	cipher := testPushCipher(t)
	repo := NewPushDeviceRepository(pool)
	register := func(deviceID, token string) *PushDevice {
		t.Helper()
		registered, err := repo.UpsertFCM(ctx, FCMPushDeviceRegistration{
			UserID: account, ProfileID: profile, DeviceID: deviceID, FCMToken: token, PushMode: PushModePrivatePush,
		}, cipher)
		if err != nil {
			t.Fatalf("register %s: %v", deviceID, err)
		}
		return registered
	}
	storeToken, directToken := strings.Repeat("s", 64), strings.Repeat("d", 64)
	// The store app's device_id is ANDROID_ID (16 hex characters); the test
	// app puts the mark in front of its own.
	storePhone := register("0123456789abcdef", storeToken)
	directPhone := register(bloemDirectTestDevicePrefix+"fedcba9876543210", directToken)

	type relayCall struct{ origin, path, authorization string }
	var calls []relayCall
	settings := NewSettings(mapSettingReader{
		SettingPushRelayURL: DefaultPushRelayURL, SettingPushRelayAPIKey: "relay-key",
		BloemSettingPushRelayAPIKey: "bloem-relay-key",
	})
	sender := newPushSender(repo, NewDeliveryRepository(pool), cipher, settings)
	sender.client = &http.Client{Transport: relayRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls = append(calls, relayCall{req.URL.Scheme + "://" + req.URL.Host, req.URL.Path, req.Header.Get("Authorization")})
		return relayResponse(http.StatusOK, `{"request_id":"relay-request","status":"accepted"}`), nil
	})}
	system := &System{Settings: settings, pushDeviceRepo: repo, pushSender: sender}

	for _, tc := range []struct {
		name        string
		device      *PushDevice
		origin, key string
	}{
		{"direct test app", directPhone, BloemPushRelayURL, "bloem-relay-key"},
		{"store app", storePhone, DefaultPushRelayURL, "relay-key"},
	} {
		calls = nil
		result, err := system.SendAndroidPushTest(ctx, account, profile, tc.device.ServerDeviceID)
		if err != nil {
			t.Fatalf("%s: send test: %v", tc.name, err)
		}
		if result.Outcome != PushOutcomeDelivered {
			t.Fatalf("%s: result = %+v, want delivered", tc.name, result)
		}
		if len(calls) != 1 || calls[0].origin != tc.origin || calls[0].path != relayFcmSendPath || !strings.Contains(calls[0].authorization, tc.key) {
			t.Fatalf("%s: relay calls = %+v, want one FCM send to %s with its own credential", tc.name, calls, tc.origin)
		}
	}
}
