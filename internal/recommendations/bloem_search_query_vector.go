package recommendations

import "context"

// embedSearchText embeds a search query in the query form when the client has
// one (embeddings.Client.EmbedQueries), so a model that takes task labels
// compares it with catalog text as a search.
func embedSearchText(ctx context.Context, client embedder, query string) ([][]float32, error) {
	if queries, ok := client.(interface {
		EmbedQueries(ctx context.Context, queries []string) ([][]float32, error)
	}); ok {
		return queries.EmbedQueries(ctx, []string{query})
	}
	return client.Embed(ctx, []string{query})
}
