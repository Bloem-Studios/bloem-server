package livetv

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
)

// tunerStreamOpener opens a tuner's MPEG-TS stream with the guarded Go client,
// so FFmpeg reads only pipe:0 and never resolves, redirects to or follows a
// playlist into an address the Live TV dial check refuses.
//
// The tuner's answer is read here rather than after FFmpeg fails, so a refusal
// carries the tuner's own reason (X-HDHomeRun-Error) without a second request.
func tunerStreamOpener(sourceURL string) func(context.Context) (io.ReadCloser, error) {
	return func(ctx context.Context) (io.ReadCloser, error) {
		if err := ValidateMediaFetchURL(sourceURL); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL, nil)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid stream URL", ErrInvalidArgument)
		}
		client := NewStreamHTTPClient()
		resp, err := client.Do(req)
		if err != nil {
			client.CloseIdleConnections()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			slog.WarnContext(ctx, "livetv tuner stream open failed", "error", err)
			return nil, fmt.Errorf("%w: tuner is not reachable", ErrNotFound)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			_ = resp.Body.Close()
			client.CloseIdleConnections()
			return nil, tunerRefusalError(resp.StatusCode, resp.Header.Get(hdhomerunErrorHeader))
		}
		return &tunerStreamBody{ReadCloser: resp.Body, client: client}, nil
	}
}

// tunerStreamBody drops the per-stream client's pool when the stream ends.
type tunerStreamBody struct {
	io.ReadCloser
	client *http.Client
}

func (b *tunerStreamBody) Close() error {
	err := b.ReadCloser.Close()
	b.client.CloseIdleConnections()
	return err
}
