package livetv

import "time"

// ChannelsResponse is the existing Live TV JSON response envelope.
type ChannelsResponse struct {
	Channels []ChannelResponse `json:"channels"`
}

// GuideResponse is the existing Live TV JSON response envelope.
type GuideResponse struct {
	Programs []Program `json:"programs"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
}

// GuideSearchResponse is the JSON envelope for EPG full-text search results.
type GuideSearchResponse struct {
	Programs []Program `json:"programs"`
	Query    string    `json:"query"`
}

// ChannelHealthListResponse is the JSON envelope for channel health snapshots.
type ChannelHealthListResponse struct {
	Channels map[string]ChannelHealth `json:"channels"`
}

// RecordingConflictWarning describes tuner/provider slot contention for a recording window.
type RecordingConflictWarning struct {
	SlotLimit        int      `json:"slot_limit"`
	OverlappingCount int      `json:"overlapping_count"`
	OverlappingIDs   []string `json:"overlapping_ids"`
	Message          string   `json:"message"`
}

// RecordingConflictCheckResponse is the JSON response for pre-schedule DVR conflict checks.
type RecordingConflictCheckResponse struct {
	ChannelID        string                    `json:"channel_id"`
	TunerID          string                    `json:"tuner_id"`
	HasConflict      bool                      `json:"has_conflict"`
	SlotLimit        int                       `json:"slot_limit"`
	OverlappingCount int                       `json:"overlapping_count"`
	OverlappingIDs   []string                  `json:"overlapping_ids"`
	Message          string                    `json:"message,omitempty"`
	ConflictWarning  *RecordingConflictWarning `json:"conflict_warning,omitempty"`
}

// ScheduleRecordingResponse preserves all Recording JSON fields while adding an
// optional conflict_warning when overlapping schedules reach tuner slot capacity.
type ScheduleRecordingResponse struct {
	Recording
	ConflictWarning *RecordingConflictWarning `json:"conflict_warning,omitempty"`
}

// SessionStartResponse is the existing Live TV JSON response envelope.
type SessionStartResponse struct {
	SessionID      string `json:"session_id"`
	PlaybackTicket string `json:"playback_ticket"`
	HLSURL         string `json:"hls_url"`
	StreamURL      string `json:"stream_url"`
	Transport      string `json:"transport,omitempty"`
	Note           string `json:"note,omitempty"`
}

// RecordingsResponse is the existing Live TV JSON response envelope.
type RecordingsResponse struct {
	Recordings []Recording `json:"recordings"`
}

// SeriesRulesResponse is the existing Live TV JSON response envelope.
type SeriesRulesResponse struct {
	SeriesRules []SeriesRule `json:"series_rules"`
}

// ScheduleRecordingRequest preserves the existing scheduling request contract.
type ScheduleRecordingRequest struct {
	ProgramID string    `json:"program_id"`
	ChannelID string    `json:"channel_id"`
	Start     time.Time `json:"start"`
	Stop      time.Time `json:"stop"`
	Title     string    `json:"title"`
}

// CreateSeriesRuleRequest preserves the existing scheduling request contract.
type CreateSeriesRuleRequest struct {
	SeriesID   string  `json:"series_id"`
	ChannelID  *string `json:"channel_id"`
	TitleMatch string  `json:"title_match"`
	NewOnly    bool    `json:"new_only"`
	KeepLast   int     `json:"keep_last"`
	Enabled    *bool   `json:"enabled"`
}
