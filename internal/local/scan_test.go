package local

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	"tokenyear/internal/report"
)

func fixture(t *testing.T, home, name string, events ...string) {
	t.Helper()
	path := filepath.Join(home, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	var content []byte
	if ext := filepath.Ext(path); ext == ".zst" || ext == ".zstd" {
		enc, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
		if err != nil {
			t.Fatal(err)
		}
		defer enc.Close()
		for _, event := range events {
			content = enc.EncodeAll([]byte(event+"\n"), content)
		}
	} else {
		content = []byte(strings.Join(events, "\n"))
	}
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
}

func scanFixture(t *testing.T, home, app string) report.Source {
	t.Helper()
	var seq int
	s, err := Scan(context.Background(), home, app, 2026, func(done, total int) {
		if done != seq || done > total {
			t.Errorf("unexpected progress %d/%d", done, total)
		}
		seq++
	})
	if err != nil {
		t.Fatal(err)
	}
	if seq != s.Files+1 {
		t.Errorf("expected one callback per file plus initial progress, got %d", seq)
	}
	data, err := json.Marshal(s)
	if err != nil || strings.Contains(string(data), "private") || strings.Contains(string(data), home) {
		t.Fatal("unexpected non-aggregate in report")
	}
	return s
}

func singleRow(t *testing.T, s report.Source, name, date, count string) {
	t.Helper()
	if len(s.Rows) != 1 || s.Rows[0] != (report.Row{Model: name, Date: date, Tokens: count}) {
		t.Fatalf("unexpected totals: %+v", s)
	}
}

func TestCodexRollouts(t *testing.T) {
	home := t.TempDir()
	const turn = `{"type":"turn_context","payload":{"model":"gpt-4o"}}`
	const legacy = `{"timestamp":"2026-03-01T00:00:00Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":9,"output_tokens":3,"cached_input_tokens":5,"reasoning_output_tokens":2},"total_token_usage":{"total_tokens":12}}}}`
	const modern = `{"timestamp":"2026-03-01T00:00:00Z","type":"token_usage_record","payload":{"usage":{"input_tokens":9,"output_tokens":3,"cached_input_tokens":5,"reasoning_output_tokens":2},"thread_token_usage":{"total_tokens":12},"response_id":"private-id","model":"gpt-4o"}}`
	const delta = `{"timestamp":"2026-03-01T00:00:10Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":24}}}}`
	tool := `{"type":"response_item","payload":"` + strings.Repeat("x", 1000000) + `"}`
	fixture(t, home, ".codex/sessions/2026/rollout-a.jsonl", turn, tool, legacy, delta, delta)
	fixture(t, home, ".codex/sessions/rollout-b.jsonl.zst", turn, legacy, modern, modern, delta)
	fixture(t, home, ".codex/archived_sessions/rollout-c.jsonl", turn, legacy, delta)
	fixture(t, home, ".codex/sessions/ignore.jsonl", strings.ReplaceAll(modern, "private-id", "private-other"))
	s := scanFixture(t, home, "codex")
	if s.Files != 3 || s.Errors != 0 || s.Skipped != 0 {
		t.Fatalf("unexpected scan: %+v", s)
	}
	singleRow(t, s, "gpt-4o", "2026-03-01", "24")
}

func TestCodexConcurrentCopies(t *testing.T) {
	home := t.TempDir()
	const line = `{"timestamp":"2026-03-07T00:00:00Z","type":"token_usage_record","payload":{"model":"gpt-5","response_id":"private-%d","usage":{"total_tokens":50}}}`
	for i := 0; i < 16; i++ {
		fixture(t, home, fmt.Sprintf(".codex/sessions/rollout-%d.jsonl", i), fmt.Sprintf(line, i%4))
	}
	singleRow(t, scanFixture(t, home, "codex"), "gpt-5", "2026-03-07", "200")
}

func TestClaudePartialAndUTC(t *testing.T) {
	home := t.TempDir()
	event := `{"type":"assistant","timestamp":"2027-01-01T01:00:00+08:00","message":{"model":"claude-test","id":"private-message","content":"private prompt","usage":{"input_tokens":11,"output_tokens":%d,"cache_creation_input_tokens":5,"cache_read_input_tokens":6}}}`
	prior := strings.ReplaceAll(fmt.Sprintf(event, 61), "2027", "2026")
	fixture(t, home, ".claude/projects/folder/private.jsonl",
		fmt.Sprintf(event, 3), fmt.Sprintf(event, 23), strings.ReplaceAll(prior, "private-message", "prior"), "{bad")
	s := scanFixture(t, home, "claude")
	singleRow(t, s, "claude-test", "2026-12-31", "45")
	if s.Skipped != 1 {
		t.Errorf("malformed line not recorded")
	}
}

func TestAntigravityAndGeminiAreIndependent(t *testing.T) {
	home := t.TempDir()
	const event = `{"created_at":"2026-01-01T00:00:00Z","model":"gemini-test","input_tokens":10,"output_tokens":3,"cache_read_tokens":9}`
	fixture(t, home, ".gemini/antigravity/brain/private/artifacts/transcript_full.jsonl", event, event,
		`{"created_at":"2026-01-01T00:00:00Z","input_tokens":55}`)
	fixture(t, home, ".gemini/tmp/id/chats/session-x.json", `{"messages":[{"id":"private-id","timestamp":"2026-02-12","model":"gemini-flash","type":"gemini","tokens":{"input":9,"output":3,"thoughts":4,"cached":7}}]}`)
	s := scanFixture(t, home, "antigravity")
	singleRow(t, s, "gemini-test", "2026-01-01", "22")
	if s.Skipped != 1 {
		t.Error("missing model not recorded")
	}
	singleRow(t, scanFixture(t, home, "gemini"), "gemini-flash", "2026-02-12", "16")
}

func TestHarnessReplayAndStream(t *testing.T) {
	home := t.TempDir()
	const usage = `{"type":"assistant/message","time":1767225600000,"data":{"stream":[{"chunk":{"replayState":{"response":{"responseId":"private-1","model":"deepseek-pro"}}}},{"chunk":{"usage":{"totalTokens":100,"inputTokens":23,"cacheReadTokens":90}}}]}}`
	const fallback = `{"type":"assistant/attempt","time":1767225600001,"data":{"usage":{"inputTokens":3,"outputTokens":4,"cacheWriteTokens":5,"cacheReadTokens":6}}}`
	fixture(t, home, ".dsh/sessions/xyz.zstd", `{"type":"model/selection","data":{"model":"deepseek-pro"}}`, usage, usage, fallback)
	s := scanFixture(t, home, "harness")
	singleRow(t, s, "deepseek-pro", "2026-01-01", "118")
}

func TestDetectionAndErrors(t *testing.T) {
	home := t.TempDir()
	if len(Detect(home)) != 0 {
		t.Fatal("unexpected app detection")
	}
	fixture(t, home, ".codex/archived_sessions/rollout-a.zst", "")
	fixture(t, home, ".claude/projects/log.jsonl", "")
	fixture(t, home, ".gemini/tmp/folder/irrelevant.json", "")
	fixture(t, home, ".gemini/antigravity/brain/abc/transcript_full.jsonl", "")
	fixture(t, home, ".dsh/sessions/log.jsonl", "")
	if got := Detect(home); !reflect.DeepEqual(got, []string{"codex", "claude", "antigravity", "harness"}) {
		t.Error(got)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex", "archived_sessions", "rollout-a.zst"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	s := scanFixture(t, home, "codex")
	if s.Errors != 1 || s.Files != 1 || s.Rows == nil || len(s.Rows) != 0 {
		t.Fatal(s)
	}
	if _, err := Scan(context.Background(), home, "../../private", 2026, nil); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal("unknown app not handled")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := Scan(ctx, home, "claude", 2026, func(_, _ int) { cancel() }); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation must discard partial totals")
	}
}

func TestEnvironmentOverrides(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, "custom"))
	t.Setenv("CLAUDE_CONFIG_DIR", "~/another")
	fixture(t, home, "custom/sessions/rollout-a.jsonl", "")
	fixture(t, home, "another/projects/file.jsonl", "")
	if got := Detect(home); !reflect.DeepEqual(got, []string{"codex", "claude"}) {
		t.Errorf("config overrides: %v", got)
	}
}

func TestInvalidModelDoesNotBlockValidUsage(t *testing.T) {
	home := t.TempDir()
	line := `{"type":"assistant","timestamp":"2026-05-20","message":{"model":"%s","usage":{"input_tokens":20}}}`
	fixture(t, home, ".claude/projects/sample/session.jsonl",
		"\ufeff"+fmt.Sprintf(line, "claude-test"), fmt.Sprintf(line, "＝value"), fmt.Sprintf(line, "@example"))
	s := scanFixture(t, home, "claude")
	singleRow(t, s, "claude-test", "2026-05-20", "20")
	if s.Skipped != 2 {
		t.Error("invalid labels should be skipped")
	}
}
