package ai

import (
	"strings"
	"time"

	"golang.org/x/text/language"
)

const (
	// translateQuotaJobs caps the billable translation jobs each
	// non-exempt requester may start per translateQuotaPeriod. Reusing a
	// finished or in-flight translation is free and never counts.
	translateQuotaJobs   = 50
	translateQuotaPeriod = QuotaPeriodDay
)

// translateQuotaCountSQL counts a user's quota-consuming translation jobs,
// with the same exclusions as transcribeQuotaCountSQL. transcribe_translate
// jobs count against the transcription quota instead.
const translateQuotaCountSQL = `SELECT count(*) FROM subtitle_ai_jobs
	WHERE requested_by = $1 AND created_at >= $2
	AND kind = 'translate'
	AND NOT (status IN ('failed', 'cancelled') AND progress = 0)`

// quotaCountSQL is the count InsertJob checks a job's quota against.
func quotaCountSQL(kind JobKind) string {
	if kind == JobKindTranslate {
		return translateQuotaCountSQL
	}
	return transcribeQuotaCountSQL
}

// translateQuotaSpec returns the per-requester budget for a billable
// translation job, or nil for any other kind, exempt requesters and internal
// callers. InsertJob enforces it under the transcription quota's lock.
func translateQuotaSpec(req JobRequest) *JobQuota {
	if req.Kind != JobKindTranslate || req.QuotaExempt || req.RequestedBy == nil {
		return nil
	}
	return &JobQuota{
		UserID: *req.RequestedBy,
		Limit:  translateQuotaJobs,
		Since:  time.Now().Add(-QuotaPeriodWindow(translateQuotaPeriod)),
		Period: translateQuotaPeriod,
	}
}

// targetLanguageAllowed reports whether a canonical target tag names a
// registered language: no private-use or extension subtags, and no primary
// subtag from the private-use range qaa-qtz. Region and script subtags stay
// allowed.
func targetLanguageAllowed(tag string) bool {
	parts := strings.Split(strings.ToLower(tag), "-")
	primary := parts[0]
	if len(primary) < 2 || len(primary) > 3 {
		return false
	}
	if len(primary) == 3 && primary >= "qaa" && primary <= "qtz" {
		return false
	}
	if _, err := language.ParseBase(primary); err != nil {
		return false
	}
	for _, part := range parts[1:] {
		if len(part) == 1 { // an extension or private-use singleton
			return false
		}
	}
	return true
}
