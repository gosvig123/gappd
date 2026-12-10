package ai

import (
	"context"
	"fmt"
)

func (p *Pipeline) refineExtraction(ctx context.Context, extraction *Extraction, relevance, language string) (*Extraction, error) {
	data, err := EncodeExtraction(extraction)
	if err != nil {
		return nil, err
	}
	system, user := Stage1RefinePrompt(data, relevance, language)
	req := CompletionRequest{System: system, User: user, Temperature: structuredTemperature, JSONSchema: ExtractionJSONSchema(), MaxTokens: maxRefineExtractionTokens}
	raw, err := p.provider.CompleteJSON(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("refine extraction failed: %w", err)
	}
	refined, err := parseExtraction(raw)
	if err != nil {
		return nil, err
	}
	return boundExtraction(requireEvidence(refined)), nil
}
