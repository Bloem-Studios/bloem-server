package embeddings

import (
	"context"
	"strings"
)

type queryLabelAppliedKey struct{}

// EmbedQueries embeds search queries, which a model that takes task labels
// compares with catalog text as a search. Otherwise it is Embed.
func (c *Client) EmbedQueries(ctx context.Context, queries []string) ([][]float32, error) {
	labeled := c.withTaskLabel("task: search result | query: ", queries)
	return c.Embed(context.WithValue(ctx, queryLabelAppliedKey{}, true), labeled)
}

func (c *Client) bloemLabelCatalogTexts(ctx context.Context, texts []string) []string {
	if applied, _ := ctx.Value(queryLabelAppliedKey{}).(bool); applied {
		return texts
	}
	return c.withTaskLabel("title: none | text: ", texts)
}

// withTaskLabel prefixes each text with label for gemini-embedding-2, which takes
// the task as text in its input instead of a task_type field. The stored
// canonical text stays unlabeled. Other models get the texts unchanged.
func (c *Client) withTaskLabel(label string, texts []string) []string {
	model := c.cfg.Model
	if model != "gemini-embedding-2" && !strings.HasPrefix(model, "gemini-embedding-2-") {
		return texts
	}
	labeled := make([]string, len(texts))
	for i, text := range texts {
		labeled[i] = label + text
	}
	return labeled
}
