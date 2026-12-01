# How the Direct test app signs in and gets push

Bloem tests a build of Silo's Android app, labelled "Silo (Direct test)", that installs
beside the store app on the same phone or TV. This page walks through the two things
the server does differently for it: where a sign-in returns to, and which push relay
wakes it. Every other app, the store Silo app included, is handled exactly as before.

## Two apps, one phone

1. The **store app** is Silo's Android app from the store. Its application id is
   `org.siloserver.silo`.
2. The **Direct test app** is a build of the same app with the application id
   `org.siloserver.silo.direct`. The phone and TV builds share that id.
3. Both apps can be installed together. Anything one app claims by name, the other
   claims too, unless the test build changes it. Two things matter to the server:
   the address a sign-in returns to, and the push service that wakes the phone.

## Signing in returns to the right app

A sign-in through the browser ends by sending the browser to an app address that
only the app should open. Silo's server always sends it to the store app's address.
With both apps installed, the phone may open the store app, which does not know about
the sign-in, so the test app's sign-in never finishes.

1. When the test app starts a sign-in, it begins its **app state** (a random value
   the app checks when the sign-in comes back) with a fixed **mark**:
   `org.siloserver.silo.direct.`.
2. The server stores the app state with the sign-in, beside the code challenge that
   ties the sign-in to the app that started it.
3. When the sign-in ends, successfully or not, the server picks the return address
   from a list of two:

   | App state | Return address |
   | --- | --- |
   | the mark followed by at least one more character | `org.siloserver.silo.direct:/auth/callback` |
   | anything else | `org.siloserver.silo:/auth/callback` (Silo's) |

4. The app never sends an address. It can only choose between the two fixed ones.
   The store app's app state never contains a dot, so it never carries the mark, and
   its sign-ins return exactly as on a Silo server.

## Push goes through Bloem's relay

A push relay can only wake the apps it holds credentials for (see
[how push notifications reach each app](bloem-push-relays.md)). The test app takes its
push tokens from Bloem's Firebase project, so only **Bloem's relay** can wake it. Silo's
relay would refuse its tokens, and the server would then switch the phone's push off.

1. The test app registers for push through Silo's own push route, as the store app
   does. It begins the **device id** it registers with the same mark:
   `org.siloserver.silo.direct.` followed by the phone's own id.
2. When the server sends a push to an **Android** device whose device id carries the
   mark, it sends it through Bloem's relay, with Bloem's relay credential.
3. Every other device, every Apple device included, goes to Silo's relay as before.
4. Bloem's relay sends the test app the same data keys Silo's relay sends the store
   app, so the app reads them unchanged.

Marking someone else's phone is not possible: a device id belongs to the account and
installation that registered it. A person who marked their own store app would only
send their own store app's token to Bloem's relay, which cannot deliver it.

## Example: one person, both apps

This example is made up. Ana has the store app and the Direct test app on one phone,
both signed in to the same server.

1. She signs in to the test app. Its app state is the mark plus a random value, so the
   browser returns to `org.siloserver.silo.direct:/auth/callback` and the test app
   finishes the sign-in. The store app is not offered the address.
2. Someone shares a movie with her. The server queues one push for each app's
   device. The store app's device id has no mark and goes through Silo's relay. The
   test app's device id carries the mark and goes through Bloem's relay. Both phones
   show the notification with its real text.

## Who can change what

| Who | What they decide |
| --- | --- |
| Bloem's maintainers | The mark, the two return addresses, and when the exception is removed. |
| A platform administrator | Whether Android push is delivered at all, and Bloem's relay credential (shared with the admin app's push). |
| A person with the test app | Whether it registers for push. |

## Words used in the code

| Plain words | In the code |
| --- | --- |
| The mark (sign-in) | `auth.BloemDirectTestAppStatePrefix`, `internal/auth/bloem_native_app_redirect.go` |
| The mark (push) | `bloemDirectTestDevicePrefix`, `internal/notifications/bloem_direct_test_push.go` |
| The two return addresses | `bloemDirectTestRedirectURI` and Silo's `NativeAppRedirectURI` |
| Picking the return address | `bloemNativeAppRedirectURI`, called from `OAuthHandler.appRedirect` |
| App state | `app_state` on the native start; `OAuthSession.AppState`, `OAuthNativeStart.AppState` |
| A marked device | `isBloemDirectTestDevice` (`PushDevice.Platform`, `PushDevice.DeviceID`) |
| The test app's push sender | `pushSender.bloemDirectTestRelay`, cached in `bloemDirectTestSenders` |

## For developers

Related pages: [how push notifications reach each app](bloem-push-relays.md), Silo's
[external sign-in](external-sign-in.md) and [push API](../notifications-push-api.md).
The Silo sign-in contract is unchanged for every Silo client, so external sign-in has
no overlay.

### Sign-in

- `appRedirect` (`internal/auth/oauth_handler.go`) is the single exit of every native
  and native-link app redirect: an unknown or expired link ticket
  (`error=session_expired`), `writeStartFailure` (`provider_unavailable`,
  `login_failed`), `failureLocation`, native success (`code`) and native linking
  (`code`, `link=1`). Every caller sets `state` first. Its one overridden Silo line
  returns `bloemNativeAppRedirectURI(q.Get("state")) + "?" + q.Encode()`; the query,
  its encoding and the order of its keys are Silo's.
- `bloemNativeAppRedirectURI` is a compile-time allowlist of two constants. The
  comparison is exact and case-sensitive, and the mark alone (nothing after it) is
  not marked.
- The redirect is chosen from the stored `app_state`, never from a request
  parameter at the callback. A parked start (a native start on a non-public
  origin, resumed with `flow=`) keeps its `app_state`, so the mark survives the move.
  The code is still bound to the stored S256 `code_challenge`
  (`checkCompletionVerifier`), and the `iss` check is Silo's.
- An app that registers `org.siloserver.silo.direct` to intercept a redirect gets
  what an app that registers `org.siloserver.silo` gets today: a code it cannot
  redeem without the verifier.
- `ValidAppState` allows 1 to 512 unreserved characters. The test build sends the
  mark plus 43 base64url characters (70 in all).
- During a blue/green overlap the older build answers some starts; a test-app
  sign-in it handles returns to the store scheme, and the user retries.

### Push

- The hook is the first statement of `pushSender.send`
  (`internal/notifications/push_sender.go`), before the telemetry dependency starts,
  so a routed send is observed once, by the Bloem sender's own `send`.
  `processAttempt` still does the rest on Silo's sender: the enabled and
  delivery-switch checks, login liveness, reassignment, token decryption, the lease,
  finalisation and disabling a terminal device.
- `isBloemDirectTestDevice` requires `PushPlatformAndroid` and a `DeviceID` that is
  the mark plus at least one character. Apple devices never route.
- `bloemDirectTestRelay` returns nil for an unmarked device and for a Bloem relay
  sender (`isBloemRelaySender`: its settings reader is a `bloemRelayStore`), so Bloem's
  senders never route again. Otherwise it builds, once per Silo sender,
  `newBloemRelaySenderFor(cipher, settings reader, BLOEM_PUSH_RELAY_DEVELOPMENT_URL,
  Silo sender's transport)` and sets its `serverID` to the Silo sender's, so a push
  carries `server_id` and `profile_id`. The admin push sender has no `serverID`, which
  is why this sender is separate.
- The sender uses Bloem's relay credential (`bloem.notifications.push_relay_*`), the
  one the admin push sender uses. The two senders keep separate setting caches and
  share the stored credential the way two replicas do: registration and renewal go
  through `UpdateAtomic`.
- With Bloem's credential parked, a marked device's push fails
  `relay_credential_unavailable` and is retried on Silo's schedule; nothing goes to
  Silo's relay. With no credential, the sender registers with Bloem's relay on first
  use, as the admin sender does.
- The relay side: `bloem-push-relay` adds `silo_delivery_id`, `silo_mode`,
  `silo_server_id` and `silo_profile_id` next to its `bloem_*` FCM data keys.

### The test app's side

The fork's direct build sets, in `androidApp/build.gradle.kts`, the callback scheme
`org.siloserver.silo.direct` (manifest placeholder and `BuildConfig`), the
`app_state` prefix `org.siloserver.silo.direct.`, and the push `device_id` prefix
`org.siloserver.silo.direct.`. A store-identity build sets empty prefixes and Silo's
scheme. The direct build takes its `google-services.json` from Bloem's Firebase
project.

### Ledgers

- `contracts/seams.txt`: the reason text of `internal/auth/oauth_handler.go` names the
  one line; `internal/notifications/push_sender.go` is a seam for the hook. Both were
  approved by the owner on 2026-12-01.
- `contracts/silo-line-changes.json`: Silo's `return NativeAppRedirectURI + "?" +
  q.Encode()` is recorded as overridden, and `appRedirect` and `pushSender.send` as
  hooked functions.

### Removal

Once Silo's own apps carry Direct connections (Silo-Server/silo-android#1028) and the
test app is retired:

1. Delete `internal/auth/bloem_native_app_redirect.go` and its tests, restore Silo's
   line in `appRedirect`, and revert the `oauth_handler.go` reason text in
   `contracts/seams.txt`.
2. Delete `internal/notifications/bloem_direct_test_push.go` and its tests, remove the
   three hook lines from `pushSender.send`, and remove the `push_sender.go` seam.
3. Run `make silo-lines-ledger`; the record shrinks.
4. Delete this page, its index entry, and the Direct test app paragraph in
   [how push notifications reach each app](bloem-push-relays.md).
5. In `bloem-push-relay`, drop the `silo_*` FCM keys unless another Silo-app build
   uses Bloem's Firebase project.

### Tests

- `internal/auth/bloem_native_app_redirect_test.go`: the allowlist
  (`TestBloemNativeAppRedirectURI`) and its constants.
- `internal/auth/bloem_native_app_redirect_handler_test.go`: success, provider error,
  expired flow, start failure, a parked start resumed with `flow=`, linking and an
  unknown link ticket, each with and without the mark. Without the mark, the
  `Location` must equal Silo's constant plus Silo's encoded query, byte for byte.
- `internal/notifications/bloem_direct_test_push_test.go`: a marked Android device
  goes to Bloem's relay with Bloem's capability and names `server_id` and
  `profile_id`; unmarked Android and marked Apple devices go to Silo's relay; Bloem's
  senders do not route again; a parked Bloem credential fails closed; the push and
  sign-in marks are equal.
- `internal/notifications/bloem_direct_test_push_db_test.go` (needs
  `SILO_TEST_DATABASE_URL`): an administrator test push (`SendAndroidPushTest`) to a
  marked device registered through Silo's route reaches Bloem's relay with Bloem's
  credential, while the same account's store-app device keeps Silo's relay.
