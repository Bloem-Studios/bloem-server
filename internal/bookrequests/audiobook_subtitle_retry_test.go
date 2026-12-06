package bookrequests

import (
	"context"
	"testing"
)

type fakeAudiobookSubtitleFulfiller struct {
	titles   []string
	outcomes []AudiobookOutcome
}

func (f *fakeAudiobookSubtitleFulfiller) Fulfill(_ context.Context, input AudiobookDispatchInput) (AudiobookOutcome, error) {
	f.titles = append(f.titles, input.Request.Title)
	idx := len(f.titles) - 1
	if idx < len(f.outcomes) {
		return f.outcomes[idx], nil
	}
	return AudiobookOutcome{Kind: AudiobookNoMatch}, nil
}

func (f *fakeAudiobookSubtitleFulfiller) CheckStatus(context.Context, AudiobookDispatchInput, Receipt) (AudiobookOutcome, error) {
	return AudiobookOutcome{}, nil
}

func (f *fakeAudiobookSubtitleFulfiller) Recover(context.Context, AudiobookDispatchInput) (Receipt, error) {
	return Receipt{}, nil
}

func TestStripAudiobookSubtitle(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"Atomic Habits: An Easy & Proven Way", "Atomic Habits", true},
		{"Dune - Book One", "Dune", true},
		{"Project Hail Mary — A Novel", "Project Hail Mary", true},
		{"Sapiens – A Brief History", "Sapiens", true},
		{"Dune", "", false},
		{"X: Too Short Prefix", "", false},
		{"  : Leading Colon", "", false},
		{"Title: Subtitle - More", "Title", true},
	}
	for _, tc := range cases {
		got, ok := stripAudiobookSubtitle(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("stripAudiobookSubtitle(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestCallAudiobookRetriesOnceWithSubtitleStrippedOnNoMatch(t *testing.T) {
	fulfiller := &fakeAudiobookSubtitleFulfiller{
		outcomes: []AudiobookOutcome{
			{Kind: AudiobookNoMatch},
			{Kind: AudiobookHandedOff, Receipt: Receipt{ExternalID: "bw-42"}},
		},
	}
	outcome, err := fulfillAudiobookWithSubtitleFallback(context.Background(), fulfiller, AudiobookDispatchInput{
		SearchPass: 0,
		Request:    Request{Title: "Atomic Habits: An Easy & Proven Way"},
	})
	if err != nil {
		t.Fatalf("callAudiobook error = %v", err)
	}
	if outcome.Kind != AudiobookHandedOff || outcome.Receipt.ExternalID != "bw-42" {
		t.Fatalf("outcome = %+v, want handed_off bw-42", outcome)
	}
	if len(fulfiller.titles) != 2 || fulfiller.titles[0] != "Atomic Habits: An Easy & Proven Way" || fulfiller.titles[1] != "Atomic Habits" {
		t.Fatalf("fulfill titles = %#v", fulfiller.titles)
	}
}

func TestCallAudiobookSkipsSubtitleRetryOnLaterSearchPassOrCleanTitle(t *testing.T) {
	for _, tc := range []struct {
		name       string
		title      string
		searchPass int
		candidate  string
	}{
		{"later pass", "Atomic Habits: Subtitle", 1, ""},
		{"approved candidate", "Atomic Habits: Subtitle", 0, "cand-1"},
		{"no subtitle", "Dune", 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fulfiller := &fakeAudiobookSubtitleFulfiller{
				outcomes: []AudiobookOutcome{{Kind: AudiobookNoMatch}},
			}
			outcome, err := fulfillAudiobookWithSubtitleFallback(context.Background(), fulfiller, AudiobookDispatchInput{
				SearchPass:        tc.searchPass,
				ApprovedCandidate: tc.candidate,
				Request:           Request{Title: tc.title},
			})
			if err != nil {
				t.Fatalf("callAudiobook error = %v", err)
			}
			if outcome.Kind != AudiobookNoMatch {
				t.Fatalf("outcome.Kind = %q, want no_match", outcome.Kind)
			}
			if len(fulfiller.titles) != 1 {
				t.Fatalf("expected 1 fulfill call, got %d (%#v)", len(fulfiller.titles), fulfiller.titles)
			}
		})
	}
}
