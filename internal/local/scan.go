// Package local reads selected applications' local logs and returns daily model
// totals. No raw JSON, prompt text, file names or response IDs leave the scanner.
package local

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/klauspost/compress/zstd"
	"tokenyear/internal/report"
)

type application struct {
	id, name string
	folders  []string
}

func applications(home string) []application {
	actual, _ := os.UserHomeDir()
	if home == "" {
		home = actual
	}
	if home == "" {
		return nil
	}
	config := func(env, folder string) string {
		if filepath.Clean(home) == filepath.Clean(actual) {
			if dir := os.Getenv(env); dir != "" {
				if strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, "~\\") {
					return filepath.Join(home, dir[2:])
				}
				return dir
			}
		}
		return filepath.Join(home, folder)
	}
	codex := config("CODEX_HOME", ".codex")
	return []application{
		{"codex", "Codex", []string{filepath.Join(codex, "sessions"), filepath.Join(codex, "archived_sessions")}},
		{"claude", "Claude Code", []string{filepath.Join(config("CLAUDE_CONFIG_DIR", ".claude"), "projects")}},
		{"antigravity", "Antigravity", []string{filepath.Join(home, ".gemini", "antigravity", "brain")}},
		{"harness", "DeepSeek Harness", []string{filepath.Join(home, ".dsh", "sessions")}},
		{"gemini", "Gemini CLI", []string{filepath.Join(home, ".gemini", "tmp")}},
	}
}

func matches(app, path string) bool {
	file := filepath.Base(path)
	ext := strings.ToLower(filepath.Ext(file))
	if ext == ".zst" || ext == ".zstd" {
		file = strings.TrimSuffix(file, filepath.Ext(file))
	}
	switch app {
	case "antigravity":
		return file == "transcript_full.jsonl"
	case "gemini":
		return filepath.Base(filepath.Dir(path)) == "chats" && strings.HasPrefix(file, "session-") && strings.HasSuffix(file, ".json")
	case "codex":
		if !strings.HasPrefix(file, "rollout-") {
			return false
		}
	}
	return ext == ".jsonl" || ext == ".zst" || ext == ".zstd"
}

// walk does not read file contents. A visitor can stop at the first matching log.
func (app application) walk(ctx context.Context, visit func(string) bool) (issues int) {
	for _, root := range app.folders {
		stop := false
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return fs.SkipAll
			}
			if err != nil {
				if !errors.Is(err, fs.ErrNotExist) {
					issues++
				}
				return nil
			}
			if entry.Type().IsRegular() && matches(app.id, path) && !visit(path) {
				stop = true
				return fs.SkipAll
			}
			return nil
		})
		if stop || ctx.Err() != nil {
			break
		}
	}
	return issues
}

// Detect checks only recognized log locations, without opening any session.
func Detect(home string) []string {
	ids := []string{}
	for _, app := range applications(home) {
		app.walk(context.Background(), func(_ string) bool {
			ids = append(ids, app.id)
			return false
		})
	}
	return ids
}

// Scan scans a single app. Progress reports files processed, including unreadable
// files. It is serialized and never includes local paths or user identifiers.
func Scan(ctx context.Context, home string, app string, year int, progress func(done, total int)) (report.Source, error) {
	if year < 1 || year > 9999 {
		return report.Source{}, errors.New("Invalid report year.")
	}
	for _, spec := range applications(home) {
		if spec.id == app {
			return spec.scan(ctx, year, progress)
		}
	}
	return report.Source{}, errors.New("Unknown local app.")
}

func (app application) scan(ctx context.Context, year int, progress func(int, int)) (report.Source, error) {
	result := report.Source{Name: app.name, Rows: []report.Row{}}
	var paths []string
	result.Errors = app.walk(ctx, func(p string) bool { paths = append(paths, p); return true })
	if err := ctx.Err(); err != nil {
		return report.Source{}, err
	}
	if progress != nil {
		progress(0, len(paths))
	}
	if len(paths) == 0 {
		return result, nil
	}

	usage := newTotals(year)
	workers := 1
	if app.id == "codex" {
		workers = min(4, runtime.GOMAXPROCS(0), len(paths))
	}
	queue := make(chan string, len(paths))
	for _, file := range paths {
		queue <- file
	}
	close(queue)
	type fileResult struct {
		skipped int
		err     error
	}
	results := make(chan fileResult, workers)
	var group sync.WaitGroup
	for i := 0; i < workers; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			buffer := bufio.NewReaderSize(nil, 256*1024)
			for path := range queue {
				if ctx.Err() != nil {
					return
				}
				skipped, err := readFile(ctx, path, app.id, buffer, usage)
				results <- fileResult{skipped, err}
			}
		}()
	}
	go func() { group.Wait(); close(results) }()
	for r := range results {
		result.Files++
		result.Skipped += r.skipped
		if r.err != nil {
			result.Errors++
		}
		if progress != nil && ctx.Err() == nil {
			progress(result.Files, len(paths))
		}
	}
	if err := ctx.Err(); err != nil {
		return report.Source{}, err
	}
	if err := usage.finish(ctx, &result); err != nil {
		return report.Source{}, err
	}
	sort.Slice(result.Rows, func(i, j int) bool {
		a, b := result.Rows[i], result.Rows[j]
		if a.Date == b.Date {
			return a.Model < b.Model
		}
		return a.Date < b.Date
	})
	return result, nil
}

type cancelReader struct {
	ctx context.Context
	r   io.Reader
}

func (r cancelReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func readFile(ctx context.Context, path, app string, buffer *bufio.Reader, usage *totals) (skipped int, err error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	var input io.Reader = cancelReader{ctx, file}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".zst", ".zstd":
		dec, err := zstd.NewReader(input, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true))
		if err != nil {
			return 0, err
		}
		defer dec.Close()
		input = dec
	}
	buffer.Reset(input)
	if prefix, _ := buffer.Peek(3); bytes.Equal(prefix, []byte("\xef\xbb\xbf")) {
		_, _ = buffer.Discard(3)
	}
	if app == "gemini" {
		return usage.gemini(ctx, buffer)
	}
	state := session{usage: usage}
	var parse func([]byte) bool
	switch app {
	case "codex":
		parse = state.codex
	case "claude":
		parse = state.claude
	case "antigravity":
		parse = state.antigravity
	case "harness":
		parse = state.harness
	}
	// ReadSlice avoids allocating or unmarshalling multi-megabyte tool payloads.
	// Keep fragments only when a line may contain a usage record.
	const maxRecord = 64 << 20
	var partial []byte
	var discard bool
	for {
		if err := ctx.Err(); err != nil {
			return skipped, err
		}
		line, err := buffer.ReadSlice('\n')
		if err != nil && err != bufio.ErrBufferFull && err != io.EOF {
			return skipped, err
		}
		if !discard && len(partial) == 0 && app == "codex" && !codexCandidate(line) {
			discard = true
		}
		if !discard && len(partial)+len(line) > maxRecord {
			discard = true
			skipped++
		}
		if err == bufio.ErrBufferFull {
			if !discard {
				partial = append(partial, line...)
			}
			continue
		}
		if !discard {
			if len(partial) > 0 {
				line = append(partial, line...)
			}
			line = bytes.TrimSpace(line)
			if len(line) > 0 && !parse(line) {
				skipped++
			}
		}
		discard = false
		partial = partial[:0]
		if err == io.EOF {
			return skipped, nil
		}
	}
}
