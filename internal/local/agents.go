package local

import (
	"context"
	"encoding/json"
	"io"
)

func (s *session) claude(line []byte) bool {
	var e struct {
		Type, UUID string
		Timestamp  timestamp
		Message    struct {
			ID, Model string
			Usage     *struct {
				Input  uint64 `json:"input_tokens"`
				Output uint64 `json:"output_tokens"`
				Read   uint64 `json:"cache_read_input_tokens"`
				Write  uint64 `json:"cache_creation_input_tokens"`
			}
		}
	}
	if json.Unmarshal(line, &e) != nil {
		return false
	}
	u := e.Message.Usage
	if e.Type != "assistant" || u == nil || e.Message.Model == "<synthetic>" {
		return true
	}
	total, ok := sum(u.Input, u.Output, u.Read, u.Write)
	if !ok {
		return false
	}
	s.usage.remember(first(e.Message.ID, e.UUID), record{e.Timestamp, e.Message.Model, total})
	return true
}

func (s *session) antigravity(line []byte) bool {
	var e struct {
		CreatedAt timestamp `json:"created_at"`
		Model     string
		Input     *uint64 `json:"input_tokens"`
		Read      uint64  `json:"cache_read_tokens"`
		Output    uint64  `json:"output_tokens"`
	}
	if json.Unmarshal(line, &e) != nil {
		return false
	}
	if e.Input == nil {
		return true
	}
	total, ok := sum(*e.Input, e.Read, e.Output)
	if !ok {
		return false
	}
	s.usage.remember("", record{e.CreatedAt, e.Model, total})
	return true
}

type harnessUsage struct {
	TotalTokens, InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens uint64
}

func (s *session) harness(line []byte) bool {
	var e struct {
		Type string
		Time timestamp
		Data struct {
			Model  string
			Usage  *harnessUsage
			Stream []struct {
				Chunk struct {
					Usage       *harnessUsage
					ReplayState struct {
						Response *struct{ Model, ResponseID string }
					}
				}
			}
		}
	}
	if json.Unmarshal(line, &e) != nil {
		return false
	}
	switch e.Type {
	case "request/context", "model/selection":
		s.current = first(e.Data.Model, s.current)
		return true
	case "assistant/message", "assistant/attempt":
	default:
		return true
	}
	usage := e.Data.Usage
	model, id := first(e.Data.Model, s.current), ""
	for _, part := range e.Data.Stream {
		if u := part.Chunk.Usage; u != nil {
			usage = u
		}
		if resp := part.Chunk.ReplayState.Response; resp != nil {
			model = first(resp.Model, model)
			id = first(resp.ResponseID, id)
		}
	}
	if usage == nil {
		return true
	}
	n := usage.TotalTokens
	if n == 0 {
		var ok bool
		n, ok = sum(usage.InputTokens, usage.OutputTokens, usage.CacheReadTokens, usage.CacheWriteTokens)
		if !ok {
			return false
		}
	}
	s.usage.remember(id, record{e.Time, model, n})
	return true
}

// Gemini CLI stores a document per session. Decode only the needed fields.
func (t *totals) gemini(ctx context.Context, input io.Reader) (skipped int, err error) {
	var doc struct {
		Messages []struct {
			Type, Model, ID string
			Timestamp       timestamp
			Tokens          *struct{ Total, Input, Output, Thoughts, Tool uint64 }
		}
	}
	if err := json.NewDecoder(cancelReader{ctx, input}).Decode(&doc); err != nil {
		return 0, err
	}
	for _, msg := range doc.Messages {
		if err := ctx.Err(); err != nil {
			return skipped, err
		}
		u := msg.Tokens
		if msg.Type != "gemini" || u == nil {
			continue
		}
		n := u.Total
		if n == 0 {
			var ok bool
			n, ok = sum(u.Input, u.Output, u.Thoughts, u.Tool)
			if !ok {
				skipped++
				continue
			}
		}
		t.remember(msg.ID, record{msg.Timestamp, msg.Model, n})
	}
	return skipped, nil
}
