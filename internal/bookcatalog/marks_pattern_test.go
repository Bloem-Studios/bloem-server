package bookcatalog

import "testing"

func TestTitlePatternSkipsWordsTitleNormalizedRewrites(t *testing.T) {
	for title, want := range map[string]string{
		"The Eleventh Hour":      "%hour%",
		"21st Century Boys":      "%century%",
		"Zeroth Law":             "%law%",
		"The Twentieth Year":     "%year%",
		"It":                     "",
		"Fourteenth":             "",
		"Dune: Messiah":          "%dune%",
		"The Lord of the Rings":  "%rings%",
		"Don't Look Back Anger.": "%anger%",
	} {
		got := titlePattern(title)
		if got != want {
			t.Errorf("titlePattern(%q) = %q, want %q", title, got, want)
		}
	}
}
