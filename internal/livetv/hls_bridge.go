package livetv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Silo-Server/silo-server/internal/idgen"
	"github.com/Silo-Server/silo-server/internal/playback"
)

// liveHLSPathPrefix is the route the live HLS bridge is served from. Shared by
// the URL builder and the delivery-ID parser so the two cannot drift.
const liveHLSPathPrefix = "/api/bloem/v2/livetv/live-hls/"

// PublicLiveHLSPath is the authenticated relative URL for a live HLS remux.
func PublicLiveHLSPath(playbackSessionID string) string {
	return liveHLSPathPrefix + playbackSessionID + "/index.m3u8"
}

// LiveHLSDeliveryID reports the playback session ID a live HLS URL delivers, and
// whether the URL is a live HLS path at all.
//
// Callers use it to decide whether a URL can carry a stream token and what that
// token must be bound to. The other client-safe play URL -- the MPEG-TS session
// proxy -- is keyed on a different ID, so returning false here keeps a token from
// being minted against the wrong one.
func LiveHLSDeliveryID(rawURL string) (string, bool) {
	u, err := url.Parse(rawURL)
	if err != nil || !strings.HasPrefix(u.Path, liveHLSPathPrefix) {
		return "", false
	}
	rest := strings.TrimPrefix(u.Path, liveHLSPathPrefix)
	id, name, found := strings.Cut(rest, "/")
	if !found || id == "" || id == "." || id == ".." || name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
		return "", false
	}
	return id, true
}

// DefaultMaxLiveTranscodes bounds concurrent re-encoding live sessions when the
// server does not configure a limit. Copy sessions are nearly free and stay
// ungated; an encode costs a CPU core (or an NVENC session) apiece.
const DefaultMaxLiveTranscodes = 3

// HLSBridge packages a tuner's MPEG-TS into sliding-window HLS for Bloem
// clients, copying the broadcast streams when the client can decode them and
// re-encoding the ones it cannot.
type HLSBridge struct {
	root       string
	ffmpegPath string
	// settings is read per tune so admin changes apply to the next channel
	// start rather than waiting for a restart.
	settings SettingsProvider
	// httpClient asks the tuner why it refused a channel. It must be a
	// guarded Live TV client (NewMediaHTTPClient).
	httpClient *http.Client
	// openTuner overrides tunerStreamOpener when set (HLSBridgeOptions.OpenTuner).
	openTuner func(ctx context.Context, sourceURL string) (io.ReadCloser, error)

	// cleanupDelay and leaseCheckInterval are fixed at construction; tests
	// shorten them on their own bridge.
	cleanupDelay       time.Duration
	leaseCheckInterval time.Duration

	mu sync.Mutex
	// ledger reconciles remuxes with their session rows; set by the service.
	ledger bridgeLedger
	// activeTranscodes counts encoding sessions against the configured cap.
	activeTranscodes int
	sessions         map[string]*bridgeSession
}

type bridgeSession struct {
	live      liveProcess
	dir       string
	userID    int
	profileID string
	// holdsTranscodeSlot marks sessions that must return a slot when they stop.
	holdsTranscodeSlot bool
}

// HLSBridgeOptions configures a live HLS bridge.
type HLSBridgeOptions struct {
	// Root is the transcode working directory; sessions live under root/livetv-hls.
	Root string
	// FFmpegPath optionally overrides the ffmpeg binary.
	FFmpegPath string
	// HWAccel mirrors playback.hw_accel so live encodes use the same GPU path
	// as movie transcodes ("auto" probes the host). Ignored when Settings is
	// set, which carries the Live TV specific policy.
	HWAccel string
	// MaxTranscodes bounds concurrent encoding sessions; 0 uses
	// DefaultMaxLiveTranscodes and a negative value disables the limit.
	// Ignored when Settings is set.
	MaxTranscodes int
	// Settings supplies operator policy per tune. Optional.
	Settings SettingsProvider
	// OpenTuner replaces the guarded tuner fetch (tunerStreamOpener). Tests
	// that mount the bridge outside this package set it to feed a fixture
	// stream; production leaves it nil.
	OpenTuner func(ctx context.Context, sourceURL string) (io.ReadCloser, error)
}

// NewHLSBridge creates a live HLS playback bridge under Root/livetv-hls.
func NewHLSBridge(opts HLSBridgeOptions) *HLSBridge {
	root := opts.Root
	if root == "" {
		root = filepath.Join(os.TempDir(), "bloem-transcode")
	}
	settings := opts.Settings
	if settings == nil {
		static := TranscodeSettings{
			HWAccel:       opts.HWAccel,
			MaxTranscodes: opts.MaxTranscodes,
		}
		settings = func(context.Context) TranscodeSettings { return static }
	}
	return &HLSBridge{
		root:       filepath.Join(root, "livetv-hls"),
		ffmpegPath: opts.FFmpegPath,
		settings:   settings,
		httpClient: NewMediaHTTPClient(),
		openTuner:  opts.OpenTuner,
		sessions:   map[string]*bridgeSession{},

		cleanupDelay:       defaultBridgeCleanupDelay,
		leaseCheckInterval: SessionLeaseInterval,
	}
}

func (b *HLSBridge) currentSettings(ctx context.Context) TranscodeSettings {
	if b == nil || b.settings == nil {
		return TranscodeSettings{}
	}
	return b.settings(ctx)
}

// LiveStreamRequest describes one client's tune.
type LiveStreamRequest struct {
	ChannelID string
	SourceURL string
	// OpenMPEGTS is set only by the protected server-side source adapter.
	OpenMPEGTS func(context.Context) (io.ReadCloser, error) `json:"-"`
	UserID     int
	ProfileID  string
	// Plan is the per-stream copy-or-encode decision for this client.
	Plan StreamPlan
}

func (b *HLSBridge) StartLiveStream(
	ctx context.Context,
	req LiveStreamRequest,
) (playbackSessionID, playbackURL string, err error) {
	if b == nil {
		return "", "", fmt.Errorf("hls bridge not configured")
	}
	tuner := req.OpenMPEGTS == nil
	open := req.OpenMPEGTS
	if tuner {
		if err := ValidateMediaFetchURL(req.SourceURL); err != nil {
			return "", "", err
		}
		// FFmpeg never gets a tuner URL: it would resolve the name, follow
		// redirects and open playlist entries outside the dial check.
		open = tunerStreamOpener(req.SourceURL)
		if b.openTuner != nil {
			sourceURL := req.SourceURL
			open = func(ctx context.Context) (io.ReadCloser, error) { return b.openTuner(ctx, sourceURL) }
		}
	}
	settings := b.currentSettings(ctx)
	codecs := BroadcastSourceCodecs
	hwDecode := settings.HWDecode
	if !tuner {
		// An IPTV provider is not an ATSC tuner. Do not force an MPEG-2
		// hardware decoder onto its unknown source codec.
		codecs = SourceCodecs{}
		hwDecode = "off"
	}
	plan := settings.applyTo(req.Plan)
	if plan.VideoCodec == "" {
		plan.VideoCodec = "copy"
	}
	if plan.AudioCodec == "" {
		plan.AudioCodec = "copy"
	}
	transcoding := plan.Transcodes()
	if transcoding && !b.acquireTranscodeSlot(settings.MaxTranscodes) {
		return "", "", fmt.Errorf("%w: live transcode capacity reached", ErrLimitExceeded)
	}
	id, err := idgen.NextID()
	if err != nil {
		b.releaseTranscodeSlot(transcoding)
		return "", "", err
	}
	// Both routes build a lead the player can spend before it needs the next
	// segment. A copy is realtime with respect to the source, which says nothing
	// about what the client has buffered, so it gets a lead too.
	lead := DefaultLiveCopyLeadSegments
	if transcoding {
		lead = DefaultLiveTranscodeLeadSegments
	}
	dir := filepath.Join(b.root, id)
	live, err := playback.StartLiveHLS(ctx, playback.LiveHLSOpts{
		ID:               id,
		OpenMPEGTS:       open,
		OutputDir:        dir,
		FFmpegPath:       b.ffmpegPath,
		VideoCodec:       plan.VideoCodec,
		AudioCodec:       plan.AudioCodec,
		AudioChannels:    plan.AudioChannels,
		TargetResolution: plan.MaxResolution,
		SourceVideoCodec: codecs.Video,
		SourceAudioCodec: codecs.Audio,
		HWAccel:          settings.HWAccel,
		HWDecode:         hwDecode,
		EncoderPreset:    settings.EncoderPreset,
		FrameRateCap:     settings.frameRateCap(),
		LeadSegments:     lead,
	})
	if err != nil {
		b.releaseTranscodeSlot(transcoding)
		_ = os.RemoveAll(dir)
		// A refusal at open already carries the tuner's reason. When FFmpeg
		// failed after the tuner accepted, ask the tuner whether it refuses now,
		// so the viewer gets an actionable reason instead of an exit status.
		if tuner && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrNoTuner) && ctx.Err() == nil {
			if refusal := DescribeTunerRefusal(ctx, b.httpClient, req.SourceURL); refusal != nil {
				slog.WarnContext(ctx, "livetv tuner refused the channel",
					"playback_session_id", id, "error", refusal, "ffmpeg_error", err)
				return "", "", refusal
			}
		}
		return "", "", err
	}

	b.trackSession(id, &bridgeSession{
		live:               live,
		dir:                dir,
		userID:             req.UserID,
		profileID:          req.ProfileID,
		holdsTranscodeSlot: transcoding,
	})

	slog.InfoContext(ctx, "livetv hls bridge started",
		"playback_session_id", id,
		"channel_id", req.ChannelID,
		"video", plan.VideoCodec,
		"audio", plan.AudioCodec)
	return id, PublicLiveHLSPath(id), nil
}

// acquireTranscodeSlot takes an encode slot without blocking; being at capacity
// is reported to the caller rather than queued behind someone else's channel.
// The limit is read per tune so an admin can change it without a restart.
func (b *HLSBridge) acquireTranscodeSlot(maxTranscodes int) bool {
	limit := maxTranscodes
	if limit == 0 {
		limit = DefaultMaxLiveTranscodes
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	// Unlimited encodes still occupy slots: a later finite limit must count
	// them, and their release must not steal a different encoder's slot.
	if limit >= 0 && b.activeTranscodes >= limit {
		return false
	}
	b.activeTranscodes++
	return true
}

func (b *HLSBridge) releaseTranscodeSlot(held bool) {
	if !held {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.activeTranscodes > 0 {
		b.activeTranscodes--
	}
}

func (b *HLSBridge) StopLiveStream(_ context.Context, playbackSessionID string) error {
	if b == nil || playbackSessionID == "" {
		return nil
	}
	b.mu.Lock()
	sess := b.sessions[playbackSessionID]
	b.mu.Unlock()
	if sess == nil || !b.forgetSession(playbackSessionID, sess) {
		return nil
	}
	b.releaseSession(sess)
	return nil
}

// Authorize reports whether the caller may read a live-hls session.
func (b *HLSBridge) Authorize(playbackSessionID string, userID int, profileID string, enforceOwner bool) error {
	if b == nil || playbackSessionID == "" {
		return ErrNotFound
	}
	sess := b.lookupLiveSession(playbackSessionID)
	if sess == nil {
		return ErrNotFound
	}
	if enforceOwner && !ownerMatches(sess.userID, sess.profileID, userID, profileID) {
		return ErrNotFound
	}
	return nil
}

// ResolvePlaylistFile returns the absolute path for a live-hls asset under a
// playback session directory. name must be a base filename (index.m3u8 or seg_*.ts).
func (b *HLSBridge) ResolvePlaylistFile(playbackSessionID, name string) (string, error) {
	if b == nil || playbackSessionID == "" || name == "" {
		return "", ErrNotFound
	}
	if filepath.Base(name) != name || name == "." || name == ".." {
		return "", ErrInvalidArgument
	}
	sess := b.lookupLiveSession(playbackSessionID)
	if sess == nil {
		return "", ErrNotFound
	}
	full := filepath.Join(sess.dir, name)
	if _, err := os.Stat(full); err != nil {
		return "", ErrNotFound
	}
	return full, nil
}
