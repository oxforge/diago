package layoutdbg

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func newCapturingCtx(level slog.Level) (context.Context, *bytes.Buffer) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: level}))
	return NewContext(context.Background(), logger), &buf
}

func parseLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("invalid JSON line: %q (%v)", line, err)
		}
		out = append(out, entry)
	}
	return out
}

func TestDecision_EmitsJSONWhenDebug(t *testing.T) {
	ctx, buf := newCapturingCtx(slog.LevelDebug)
	Decision(ctx, "sibling_blocks_check",
		"insider", "web", "sibling", "mobile", "blocks", false)
	entries := parseLines(t, buf)
	if len(entries) != 1 {
		t.Fatalf("want 1 entry, got %d", len(entries))
	}
	e := entries[0]
	if e["decision"] != "sibling_blocks_check" {
		t.Errorf("decision = %v, want sibling_blocks_check", e["decision"])
	}
	if e["insider"] != "web" {
		t.Errorf("insider = %v, want web", e["insider"])
	}
	if e["blocks"] != false {
		t.Errorf("blocks = %v, want false", e["blocks"])
	}
}

func TestDecision_DropsWhenInfo(t *testing.T) {
	ctx, buf := newCapturingCtx(slog.LevelInfo)
	Decision(ctx, "anything", "k", "v")
	if buf.Len() != 0 {
		t.Errorf("want empty buffer, got %q", buf.String())
	}
}

func TestFrom_NilContextReturnsNopLogger(t *testing.T) {
	// Intentionally pass nil context to verify from's nil-safety contract.
	logger := from(nil) //nolint:staticcheck // SA1012: testing nil-context safety on purpose
	if logger == nil {
		t.Fatal("from(nil) returned nil")
	}
	// Calling Debug on the nop logger must not panic and must produce no output.
	logger.Debug("should be dropped")
}

func TestFrom_NoLoggerInContext(t *testing.T) {
	logger := from(context.Background())
	if logger == nil {
		t.Fatal("from(empty ctx) returned nil")
	}
	// Should be the nop logger.
	logger.Debug("should be dropped")
}

func TestWith_EveryDecisionCarriesTheAttrs(t *testing.T) {
	ctx, buf := newCapturingCtx(slog.LevelDebug)
	Decision(With(ctx, "run", "again"), "placed", "node", "a")
	Decision(ctx, "placed", "node", "b")
	entries := parseLines(t, buf)
	if len(entries) != 2 {
		t.Fatalf("want 2 entries, got %d", len(entries))
	}
	if entries[0]["run"] != "again" || entries[0]["node"] != "a" || entries[0]["decision"] != "placed" {
		t.Errorf("the child's decision: %v", entries[0])
	}
	if _, ok := entries[1]["run"]; ok {
		t.Errorf("the parent's decision carries the child's attrs: %v", entries[1])
	}
}

func TestWith_UnarmedReturnsTheContext(t *testing.T) {
	ctx, buf := newCapturingCtx(slog.LevelInfo)
	if got := With(ctx, "run", "again"); got != ctx {
		t.Errorf("an unarmed With made a new context")
	}
	bare := context.Background()
	if got := With(bare, "run", "again"); got != bare {
		t.Errorf("With without a logger made a new context")
	}
	Decision(With(ctx, "run", "again"), "placed")
	if buf.Len() != 0 {
		t.Errorf("an unarmed decision wrote %q", buf.String())
	}
}
