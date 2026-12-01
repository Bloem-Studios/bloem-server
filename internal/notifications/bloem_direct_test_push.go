package notifications

import (
	"os"
	"strings"
	"sync"
)

// Bloem-owned. The side-by-side "Silo (Direct test)" Android app
// (org.siloserver.silo.direct) is a Silo app that takes its FCM tokens from
// Bloem's Firebase project (bloem-push), so only Bloem's relay can deliver to
// it; Silo's relay would answer SENDER_ID_MISMATCH and the device row would be
// disabled. The test app registers through Silo's own route, like the store
// app, and marks its push device_id with bloemDirectTestDevicePrefix. A marked
// Android device is the one exception to "push_devices go only to Silo's
// relay" (bloem_push_relay.go): its sends go through a Bloem relay sender.
// Unmarked devices and every Apple device take Silo's path unchanged, and the
// store app's device_id (ANDROID_ID, hex) never carries the mark.
//
// The one call site is the hook at the top of pushSender.send
// (push_sender.go). Remove both once Silo ships Direct connections in its own
// apps (Silo-Server/silo-android#1028) and the test app is retired.
// docs/architecture/bloem-direct-test-app.md describes the whole design.

// bloemDirectTestDevicePrefix marks the Direct test app's push device_id. It
// is the auth package's BloemDirectTestAppStatePrefix, the same mark the test
// app puts on its sign-in app_state (a test keeps the two equal).
const bloemDirectTestDevicePrefix = "org.siloserver.silo.direct."

// isBloemDirectTestDevice reports whether d is the Direct test app's Android
// device: its device_id is the mark followed by at least one character.
func isBloemDirectTestDevice(d *PushDevice) bool {
	return d != nil && d.Platform == PushPlatformAndroid &&
		len(d.DeviceID) > len(bloemDirectTestDevicePrefix) && strings.HasPrefix(d.DeviceID, bloemDirectTestDevicePrefix)
}

// isBloemRelaySender reports whether s is one of Bloem's relay senders (its
// settings show Bloem's credential). It keeps those senders from routing a
// marked device again.
func isBloemRelaySender(s *pushSender) bool {
	if s == nil || s.settings == nil {
		return false
	}
	_, ok := s.settings.reader.(bloemRelayStore)
	return ok
}

// bloemDirectTestSenders holds one Bloem relay sender per Silo sender, built
// on first use.
var bloemDirectTestSenders sync.Map // *pushSender (Silo's) -> *pushSender (Bloem's)

// bloemDirectTestRelay returns the Bloem relay sender that delivers to device,
// or nil when device takes s's own path: device is not the Direct test app's,
// s is itself a Bloem relay sender, or s has no settings to build one over.
//
// The sender is Silo's relay client code over Bloem's relay credential
// (bloem.notifications.push_relay_*, shared with the admin push sender as two
// replicas share one), behind the origin guard that refuses every relay but
// Bloem's. Unlike the admin sender it names this server, so a push carries
// server_id and profile_id as a push from Silo's relay does. Its transport
// under the guard is s's own, the notification transport in production.
func (s *pushSender) bloemDirectTestRelay(device *PushDevice) *pushSender {
	if !isBloemDirectTestDevice(device) || isBloemRelaySender(s) {
		return nil
	}
	if cached, ok := bloemDirectTestSenders.Load(s); ok {
		if b, ok := cached.(*pushSender); ok {
			return b
		}
	}
	if s.settings == nil || s.settings.reader == nil || s.client == nil {
		return nil
	}
	b := newBloemRelaySenderFor(s.cipher, s.settings.reader, os.Getenv(bloemPushRelayDevelopmentEnv), s.client.Transport)
	b.serverID = s.serverID
	if actual, loaded := bloemDirectTestSenders.LoadOrStore(s, b); loaded {
		if stored, ok := actual.(*pushSender); ok {
			return stored
		}
	}
	return b
}
