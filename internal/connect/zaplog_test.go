package connect

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"

	"go.uber.org/zap"
)

// CertMagic logs through zap; those lines go to Yomi's own logger, as JSON
// like the rest, with the logger's name and fields; debug is dropped.
func TestZapToSlog(t *testing.T) {
	var buf bytes.Buffer
	l := zapToSlog(slog.New(slog.NewJSONHandler(&buf, nil)))
	l.Named("maintenance").Info("started background certificate maintenance", zap.String("cache", "0x1"))
	l.Named("acme_client").With(zap.Strings("names", []string{"a.yomi.direct"})).Warn("renewal failed", zap.Int("attempt", 2))
	l.Debug("noise")
	var lines []map[string]any
	for _, b := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("%q: %v", b, err)
		}
		lines = append(lines, m)
	}
	if len(lines) != 2 {
		t.Fatalf("lines %v", lines)
	}
	if m := lines[0]; m["level"] != "INFO" || m["msg"] != "started background certificate maintenance" || m["component"] != "certmagic" ||
		m["logger"] != "maintenance" || m["cache"] != "0x1" {
		t.Errorf("first %v", m)
	}
	if m := lines[1]; m["level"] != "WARN" || m["logger"] != "acme_client" || m["attempt"] != float64(2) {
		t.Errorf("second %v", m)
	}
	if names, _ := lines[1]["names"].([]any); len(names) != 1 || names[0] != "a.yomi.direct" {
		t.Errorf("names %v", lines[1]["names"])
	}
}
