package ai

import (
	"context"
	"encoding/json"
)

type Provider interface {
	Complete(ctx context.Context, req CompletionRequest) (string, error)
	CompleteJSON(ctx context.Context, req CompletionRequest) (json.RawMessage, error)
	Available(ctx context.Context) error
}

// chunkSizer is a Provider that reads longer transcript chunks than the local model.
type chunkSizer interface {
	transcriptChunkChars() int
}

type CompletionRequest struct {
	System      string          `json:"system"`
	User        string          `json:"user"`
	Temperature float64         `json:"temperature"`
	JSONSchema  json.RawMessage `json:"jsonSchema,omitempty"`
	MaxTokens   int             `json:"maxTokens"`
}
