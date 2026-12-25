package dsh

import "context"

// PocketMixTrack is the complete model-facing metadata for one candidate.
// File locations, platform identifiers, credentials and playback URLs stay local.
type PocketMixTrack struct {
	Title  string `json:"title"`
	Artist string `json:"artist"`
}

// PocketMix asks the connected Host for an ordered subset of the candidates.
// Both lists use one-based positions in the same frozen catalog.
func (c *Client) PocketMix(ctx context.Context, provider, model, prompt string, tracks []PocketMixTrack, current []int) ([]int, error) {
	var order []int
	err := c.call(ctx, command{
		Op: "pocket-mix", Prompt: prompt,
		Args: []any{provider, model, tracks, current},
	}, &order)
	return order, err
}
