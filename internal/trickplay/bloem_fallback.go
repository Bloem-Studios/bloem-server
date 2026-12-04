package trickplay

import (
	"errors"
	"strings"

	"github.com/Silo-Server/silo-server/internal/fallbackroots"
)

// addOrderClause is where bloemSkipFallbackAdd puts its condition: after the
// last condition of addSQL's WHERE, before its ORDER BY.
const addOrderClause = "\n\tORDER BY mf.id DESC"

// addShapeChanged fails the add step when the reconcile's second step is no
// longer addSQL, or addSQL no longer has the clause the condition goes
// before (an upstream merge changed them; the tests fail first). Failing
// closed queues nothing rather than every copy.
const addShapeChanged = `DO $$BEGIN RAISE EXCEPTION 'trickplay add step changed shape: fallback copies cannot be left out'; END$$`

// bloemSkipFallbackAdd returns the reconcile's add step (its second) with
// the files under a fallback root left out
// (fallbackroots.SkipsBackgroundReadsSQL), so no seek preview job is ever
// queued for one: making its sheets would read the whole file from storage
// where every read costs. With no fallback root it returns query and args
// unchanged.
func bloemSkipFallbackAdd(query string, args []any) (string, []any) {
	condition, values := fallbackroots.SkipsBackgroundReadsSQL("mf.file_path", len(args)+1)
	if condition == "" {
		return query, args
	}
	head, tail, found := strings.Cut(query, addOrderClause)
	if query != addSQL || !found {
		return addShapeChanged, nil
	}
	return head + "\n\t  AND NOT " + condition + addOrderClause + tail, append(append([]any(nil), args...), values...)
}

// bloemSkipFallbackFilter injects AND NOT SkipsBackgroundReadsSQL(col, ...)
// before anchor in query, returning query/args unchanged when no fallback root
// is registered. Used for claim, stale, and tone-map sweeps so pre-existing or
// regenerated fallback rows never loop hourly.
func bloemSkipFallbackFilter(query, col, anchor string, args []any) (string, []any) {
	condition, values := fallbackroots.SkipsBackgroundReadsSQL(col, len(args)+1)
	if condition == "" {
		return query, args
	}
	head, tail, found := strings.Cut(query, anchor)
	if !found {
		return query, args
	}
	return head + "\n\t  AND NOT " + condition + anchor + tail, append(append([]any(nil), args...), values...)
}

// errFallbackCopy is a claimed job whose file lies under a fallback root.
var errFallbackCopy = errors.New("file is a fallback copy; seek previews are not made from it")

// bloemSkipFallbackJob refuses a claimed job whose file lies under a
// fallback root before anything reads it. The add step queues none, but a
// row can predate the root or come from an administrator's regenerate. The
// refusal is an inputError, so the row is released without counting a
// failure and claimed again only after releaseDelay.
func bloemSkipFallbackJob(job *Job) error {
	if fallbackroots.SkipsBackgroundReads(job.FilePath) {
		return &inputError{err: errFallbackCopy}
	}
	return nil
}
