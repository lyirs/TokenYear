package local

import (
	"bytes"
	"encoding/json"
)

type session struct {
	usage    *totals
	current  string
	previous uint64
	modern   bool
}

type counters struct {
	Input     uint64 `json:"input_tokens"`
	Output    uint64 `json:"output_tokens"`
	Total     uint64 `json:"total_tokens"`
	Cached    uint64 `json:"cached_input_tokens"`
	Written   uint64 `json:"cache_write_input_tokens"`
	Reasoning uint64 `json:"reasoning_output_tokens"`
}

func (c counters) amount() (uint64, bool) {
	// Input already includes cached tokens, output includes reasoning.
	if c.Total != 0 {
		return c.Total, true
	}
	return sum(c.Input, c.Output)
}

type signature struct {
	totals, last counters
	fallback     string
}
type codexEntry struct {
	row           record
	modern, hasID bool
}

func codexCandidate(line []byte) bool {
	// A rollout typically starts with the timestamp and event type. Looking
	// only at the prefix avoids searching through binary attachments.
	head := line[:min(2048, len(line))]
	return bytes.Contains(head, []byte("\"token_count\"")) ||
		bytes.Contains(head, []byte("\"token_usage_record\"")) ||
		bytes.Contains(head, []byte("\"turn_context\"")) ||
		bytes.Contains(head, []byte("\"session_meta\""))
}

func (s *session) codex(line []byte) bool {
	var e struct {
		Timestamp timestamp
		Type      string
		Payload   struct {
			Type, Model string
			ResponseID  string `json:"response_id"`
			Usage       *counters
			Thread      *counters `json:"thread_token_usage"`
			Info        *struct {
				Model string
				Last  *counters `json:"last_token_usage"`
				Total *counters `json:"total_token_usage"`
			}
		}
	}
	if json.Unmarshal(line, &e) != nil {
		return false
	}
	p := e.Payload
	var last, total *counters
	var model, id string
	switch e.Type {
	case "turn_context", "session_meta":
		s.current = first(p.Model, s.current)
		return true
	case "token_usage_record":
		s.modern = true
		last, total = p.Usage, p.Thread
		id = p.ResponseID
		model = first(p.Model, s.current)
	case "event_msg":
		if s.modern || p.Type != "token_count" || p.Info == nil {
			return true
		}
		last, total = p.Info.Last, p.Info.Total
		model = first(p.Info.Model, s.current)
	default:
		return true
	}
	var key signature
	if total != nil {
		key.totals = *total
	}
	if last != nil {
		key.last = *last
	}
	cumulative, ok := key.totals.amount()
	if !ok {
		return false
	}
	if !s.modern && cumulative != 0 && cumulative == s.previous {
		return true
	}
	n, ok := key.last.amount()
	if !ok {
		return false
	}
	if !s.modern && last == nil && cumulative > s.previous {
		n = cumulative - s.previous
	}
	s.previous = cumulative
	if n == 0 {
		return true
	}
	r := record{e.Timestamp, model, n}
	if cumulative == 0 {
		key.fallback = r.key("")
	}

	// Modern records supersede UI counters with a matching usage signature.
	// A branch can copy the whole history, including earlier response IDs.
	t := s.usage
	t.mu.Lock()
	defer t.mu.Unlock()
	if id != "" {
		t.remember(id, r)
		t.codexCalls[key] = codexEntry{modern: true, hasID: true}
		return true
	}
	old, found := t.codexCalls[key]
	if old.hasID || old.modern && !s.modern {
		return true
	}
	if !found || !old.modern && s.modern || (model != "" && old.row.model == "") || model == old.row.model && r.at < old.row.at {
		t.codexCalls[key] = codexEntry{row: r, modern: s.modern}
	}
	return true
}
