package local

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"tokenyear/internal/report"
)

type timestamp string

func (t *timestamp) UnmarshalJSON(raw []byte) error {
	if len(raw) > 0 && raw[0] == '"' {
		return json.Unmarshal(raw, (*string)(t))
	}
	*t = timestamp(raw)
	return nil
}

func (t timestamp) date() (time.Time, bool) {
	s := string(t)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05", time.DateOnly} {
		if dt, err := time.Parse(layout, s); err == nil {
			return dt.UTC(), true
		}
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
		return time.Time{}, false
	}
	if n > 1e11 {
		n /= 1000
	}
	return time.Unix(int64(n), 0).UTC(), true
}

type record struct {
	at     timestamp
	model  string
	tokens uint64
}

func (r record) key(id string) string {
	if id != "" {
		return id
	}
	return "\x00" + string(r.at) + "\x00" + r.model + "\x00" + strconv.FormatUint(r.tokens, 10)
}

// Reject invalid model labels before building a report. A single unusable
// label must not make all other models fail to import in the editor.
func validModel(model string) bool {
	leading, _ := utf8.DecodeRuneInString(model)
	if model == "" || utf8.RuneCountInString(model) > 200 || strings.ContainsRune("=+@-＝＋＠－", leading) ||
		strings.ContainsAny(model, "\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069") {
		return false
	}
	for _, r := range model {
		if r < ' ' || r == 0x7f {
			return false
		}
	}
	switch strings.ToLower(model) {
	case "<synthetic>", "n/a", "-", "—", "unknown", "unknown model", "unspecified", "unidentified", "undefined", "null", "未识别模型", "未标明模型":
		return false
	}
	return true
}

type totals struct {
	year int
	// Codex worker goroutines share only the two deduplication indexes.
	mu         sync.Mutex
	records    map[string]record
	codexCalls map[signature]codexEntry
}

func newTotals(year int) *totals {
	return &totals{year: year, records: make(map[string]record), codexCalls: make(map[signature]codexEntry)}
}

func (t *totals) remember(id string, r record) {
	if r.tokens == 0 {
		return
	}
	k := r.key(id)
	prior, ok := t.records[k]
	if !ok || r.tokens > prior.tokens || r.tokens == prior.tokens && (prior.model == "" && r.model != "" || prior.model == r.model && r.at < prior.at) {
		t.records[k] = r
	}
}

func (t *totals) finish(ctx context.Context, result *report.Source) error {
	type group struct{ day, model string }
	daily := make(map[group]uint64)
	add := func(r record) {
		if r.tokens == 0 {
			return
		}
		at, ok := r.at.date()
		if !ok {
			result.Skipped++
			return
		}
		if at.Year() != t.year {
			return
		}
		model := strings.TrimSpace(r.model)
		if !validModel(model) {
			result.Skipped++
			return
		}
		key := group{at.Format(time.DateOnly), model}
		if math.MaxUint64-daily[key] < r.tokens {
			result.Skipped++
			return
		}
		daily[key] += r.tokens
	}
	for _, r := range t.records {
		if err := ctx.Err(); err != nil {
			return err
		}
		add(r)
	}
	for _, entry := range t.codexCalls {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.hasID {
			add(entry.row)
		}
	}
	for k, n := range daily {
		result.Rows = append(result.Rows, report.Row{Date: k.day, Model: k.model, Tokens: strconv.FormatUint(n, 10)})
	}
	return nil
}

func first(values ...string) string {
	for _, s := range values {
		if s != "" {
			return s
		}
	}
	return ""
}

func sum(values ...uint64) (uint64, bool) {
	var n uint64
	for _, v := range values {
		if math.MaxUint64-n < v {
			return 0, false
		}
		n += v
	}
	return n, true
}
