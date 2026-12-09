package ai

import (
	"context"
	"errors"
	"testing"
)

func newTranslateTestService(t *testing.T, used int) (*Service, *recordingRepo) {
	t.Helper()
	repo := &recordingRepo{quotaUsed: used}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	cfg := Config{Configured: true, TranslateEnabled: true, ChatModel: "chat"}
	return NewService(ctx, cfg, repo, nil, nil, nil, nil, nilFileResolver{}, nil, "", nil, nil), repo
}

func translateRequest(userID int, target string, exempt bool) JobRequest {
	return JobRequest{MediaFileID: 1, Kind: JobKindTranslate, TargetLanguage: target, RequestedBy: &userID, QuotaExempt: exempt}
}

// A requester at the translation budget is refused a new billable job; an
// exempt requester is not.
func TestEnqueueRejectsTranslateOverBudget(t *testing.T) {
	svc, repo := newTranslateTestService(t, translateQuotaJobs)
	_, err := svc.Enqueue(context.Background(), translateRequest(7, "de", false))
	if !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("Enqueue error = %v, want ErrQuotaExceeded", err)
	}
	if repo.inserts != 0 {
		t.Fatalf("inserts = %d, want none over the budget", repo.inserts)
	}
	if _, err := svc.Enqueue(context.Background(), translateRequest(7, "de", true)); err != nil {
		t.Fatalf("exempt Enqueue error = %v", err)
	}
}

// Targets outside the registered languages would each make a new billable
// job key; they are refused before any job is made.
func TestEnqueueRejectsUnregisteredTargetLanguages(t *testing.T) {
	svc, repo := newTranslateTestService(t, 0)
	for _, target := range []string{"en-x-a1", "de-x-zz", "qaa", "qtz", "zz", "en-u-co-phonebk"} {
		if _, err := svc.Enqueue(context.Background(), translateRequest(7, target, false)); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("target %q: err = %v, want ErrInvalidRequest", target, err)
		}
	}
	if repo.inserts != 0 {
		t.Fatalf("inserts = %d, want none", repo.inserts)
	}
	for _, target := range []string{"en", "en-US", "pt-BR", "zh-Hant", "fil"} {
		if _, err := svc.Enqueue(context.Background(), translateRequest(7, target, false)); err != nil {
			t.Errorf("target %q: err = %v, want accepted", target, err)
		}
	}
}

func TestQuotaCountSQLSeparatesTranslation(t *testing.T) {
	if quotaCountSQL(JobKindTranslate) != translateQuotaCountSQL {
		t.Fatal("translate jobs must count translation jobs")
	}
	for _, kind := range []JobKind{JobKindTranscribe, JobKindTranscribeTranslate} {
		if quotaCountSQL(kind) != transcribeQuotaCountSQL {
			t.Fatalf("%s jobs must count transcription jobs", kind)
		}
	}
}
