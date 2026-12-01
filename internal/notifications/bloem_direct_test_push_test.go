package notifications

// Bloem-owned tests for the Direct test app's push route
// (bloem_direct_test_push.go). The two fake relays of bloem_push_relay_test.go
// stand in for Silo's and Bloem's; the client trusts both, so only the
// server's routing keeps each push on its own relay.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Silo-Server/silo-server/internal/auth"
)

const directTestFCMToken = "direct-app-fcm:token-0123456789-0123456789-0123456789-0123456789-01"

func directTestAndroidDevice() *PushDevice {
	d := siloAndroidDevice()
	d.ID = "android-direct-1"
	d.DeviceID = bloemDirectTestDevicePrefix + "0123456789abcdef"
	return d
}

func newDirectTestServer(t *testing.T, store *atomicRelaySettings) (*twoRelayServer, *fakePushRelay, *fakePushRelay) {
	t.Helper()
	t.Setenv(bloemPushRelayDevelopmentEnv, "")
	siloRelay := newFakePushRelay(t, DefaultPushRelayURL, "silo-deployment")
	bloemRelay := newFakePushRelay(t, BloemPushRelayURL, "bloem-deployment")
	server := newTwoRelayServer(t, store, siloRelay, bloemRelay)
	server.silo.serverID = func(context.Context) (string, error) { return "server-1", nil }
	return server, siloRelay, bloemRelay
}

// The auth package marks the test app's app_state with the same value the
// test app puts on its push device_id.
func TestBloemDirectTestPrefixMatchesTheSignInMark(t *testing.T) {
	if bloemDirectTestDevicePrefix != auth.BloemDirectTestAppStatePrefix {
		t.Fatalf("push prefix %q differs from the sign-in mark %q", bloemDirectTestDevicePrefix, auth.BloemDirectTestAppStatePrefix)
	}
}

func TestIsBloemDirectTestDevice(t *testing.T) {
	for _, tc := range []struct {
		name     string
		platform string
		deviceID string
		want     bool
	}{
		{"android marked", PushPlatformAndroid, bloemDirectTestDevicePrefix + "0123456789abcdef", true},
		{"android mark and one character", PushPlatformAndroid, bloemDirectTestDevicePrefix + "a", true},
		{"android mark alone", PushPlatformAndroid, bloemDirectTestDevicePrefix, false},
		{"android unmarked", PushPlatformAndroid, "0123456789abcdef", false},
		{"android mark in the middle", PushPlatformAndroid, "x" + bloemDirectTestDevicePrefix + "a", false},
		{"android uppercase mark", PushPlatformAndroid, strings.ToUpper(bloemDirectTestDevicePrefix) + "a", false},
		{"apple marked", PushPlatformApple, bloemDirectTestDevicePrefix + "a", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := isBloemDirectTestDevice(&PushDevice{Platform: tc.platform, DeviceID: tc.deviceID}); got != tc.want {
				t.Fatalf("isBloemDirectTestDevice = %v, want %v", got, tc.want)
			}
		})
	}
	if isBloemDirectTestDevice(nil) {
		t.Fatal("a nil device is marked")
	}
}

// A marked Android device goes to Bloem's relay with Bloem's capability, and
// the push names this server and the device's profile.
func TestBloemDirectTestDeviceUsesBloemRelay(t *testing.T) {
	server, siloRelay, bloemRelay := newDirectTestServer(t, newRelayStore(nil))

	if result := server.sendSiloAppPush(t, directTestAndroidDevice(), directTestFCMToken); !result.OK {
		t.Fatalf("direct test app push: %+v", result)
	}
	if calls := siloRelay.seen(); len(calls) != 0 {
		t.Fatalf("Silo's relay was contacted: %v", paths(calls))
	}
	calls := bloemRelay.seen()
	if got := paths(calls); strings.Join(got, ",") != relayRegisterPath+","+relayFcmSendPath {
		t.Fatalf("Bloem relay saw %v, want register then the FCM send", got)
	}
	var body struct {
		Token          string `json:"token"`
		ServerDeviceID string `json:"server_device_id"`
		ServerID       string `json:"server_id"`
		ProfileID      string `json:"profile_id"`
	}
	if err := json.Unmarshal([]byte(calls[1].Body), &body); err != nil {
		t.Fatal(err)
	}
	if body.Token != directTestFCMToken || body.ServerID != "server-1" || body.ProfileID != "profile-1" || body.ServerDeviceID != "silo-android" {
		t.Fatalf("FCM send body = %s", calls[1].Body)
	}
	bloemCapability := server.store.values[BloemSettingPushRelayAPIKey]
	if capabilityIssuer(bloemCapability) != BloemPushRelayURL || !strings.Contains(calls[1].Authorization, bloemCapability) {
		t.Fatalf("send used %q, want Bloem's capability", calls[1].Authorization)
	}
	if server.store.values[SettingPushRelayAPIKey] != "" {
		t.Fatal("a Silo relay credential was stored for the direct test app")
	}

	// The sender is built once per Silo sender.
	if first, second := server.silo.bloemDirectTestRelay(directTestAndroidDevice()), server.silo.bloemDirectTestRelay(directTestAndroidDevice()); first == nil || first != second {
		t.Fatalf("direct test senders = %p, %p", first, second)
	}
}

// Unmarked Android devices and every Apple device take Silo's path.
func TestBloemDirectTestRouteLeavesOtherDevicesOnSiloRelay(t *testing.T) {
	server, siloRelay, bloemRelay := newDirectTestServer(t, newRelayStore(nil))

	markedApple := siloAppleDevice()
	markedApple.DeviceID = bloemDirectTestDevicePrefix + "0123456789abcdef"
	unmarkedAndroid := siloAndroidDevice()
	unmarkedAndroid.DeviceID = "0123456789abcdef"
	if result := server.sendSiloAppPush(t, unmarkedAndroid, siloAppFCMToken); !result.OK {
		t.Fatalf("Silo app Android push: %+v", result)
	}
	if result := server.sendSiloAppPush(t, markedApple, siloAppAPNsToken); !result.OK {
		t.Fatalf("marked Apple push: %+v", result)
	}
	if got := paths(siloRelay.seen()); strings.Join(got, ",") != relayRegisterPath+","+relayFcmSendPath+","+relayAppleSendPath {
		t.Fatalf("Silo relay saw %v", got)
	}
	if calls := bloemRelay.seen(); len(calls) != 0 {
		t.Fatalf("Bloem's relay was contacted: %v", paths(calls))
	}
	siloCapability := server.store.values[SettingPushRelayAPIKey]
	for _, call := range siloRelay.seen()[1:] {
		if !strings.Contains(call.Authorization, siloCapability) {
			t.Fatalf("%s used %q, want Silo's capability", call.Path, call.Authorization)
		}
	}
	if server.silo.bloemDirectTestRelay(markedApple) != nil || server.silo.bloemDirectTestRelay(unmarkedAndroid) != nil {
		t.Fatal("an unmarked or Apple device has a direct test sender")
	}
}

// Bloem's own senders never route again: the direct test sender's send of a
// marked device posts straight to Bloem's relay.
func TestBloemDirectTestSenderDoesNotRecurse(t *testing.T) {
	server, siloRelay, bloemRelay := newDirectTestServer(t, newRelayStore(nil))

	direct := server.silo.bloemDirectTestRelay(directTestAndroidDevice())
	if direct == nil || !isBloemRelaySender(direct) || direct.bloemDirectTestRelay(directTestAndroidDevice()) != nil {
		t.Fatalf("direct test sender = %+v", direct)
	}
	if isBloemRelaySender(server.silo) {
		t.Fatal("Silo's sender counts as a Bloem relay sender")
	}
	if server.admin.sender.bloemDirectTestRelay(directTestAndroidDevice()) != nil {
		t.Fatal("the admin sender routes a marked device again")
	}
	if result := direct.send(context.Background(), PushDeliveryAttempt{ID: "attempt-direct"}, directTestAndroidDevice(), directTestFCMToken); !result.OK {
		t.Fatalf("direct send: %+v", result)
	}
	if len(siloRelay.seen()) != 0 || len(bloemRelay.seen()) != 2 {
		t.Fatalf("Silo relay %v, Bloem relay %v", paths(siloRelay.seen()), paths(bloemRelay.seen()))
	}
}

// When an administrator parked Bloem's relay credential, a marked device's
// push fails as relay_credential_unavailable and never falls back to Silo's
// relay.
func TestBloemDirectTestParkedCredentialFailsClosed(t *testing.T) {
	store := newRelayStore(map[string]string{BloemSettingPushRelayReregister: "true"})
	server, siloRelay, bloemRelay := newDirectTestServer(t, store)

	result := server.sendSiloAppPush(t, directTestAndroidDevice(), directTestFCMToken)
	if result.OK || result.HTTPStatus != http.StatusServiceUnavailable || result.UpstreamReason != "relay_credential_unavailable" {
		t.Fatalf("parked credential: %+v", result)
	}
	if len(siloRelay.seen()) != 0 || len(bloemRelay.seen()) != 0 {
		t.Fatalf("Silo relay %v, Bloem relay %v", paths(siloRelay.seen()), paths(bloemRelay.seen()))
	}
	noCall(t, "Silo", siloRelay, directTestFCMToken)
}
