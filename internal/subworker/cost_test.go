package subworker

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/yomiwatch/yomi-server/internal/probe"
	"github.com/yomiwatch/yomi-server/internal/proccost"
	"github.com/yomiwatch/yomi-server/internal/subsync"
)

// The subtitle run line carries what the speech detection cost; each file
// gets a line with its own cost, at Info when it was heavy.
func TestRunLogsTheCostOfSpeechDetection(t *testing.T) {
	e := newEnv(t)
	e.useSpeech()
	speech := e.w.cfg.Speech
	e.w.cfg.Speech = func(ctx context.Context, fileID int64, path string, info probe.Info) ([]subsync.Interval, error) {
		proccost.Record(ctx, proccost.Cost{Wall: 4 * time.Second, CPU: proccost.Heavy})
		return speech(ctx, fileID, path, info)
	}
	var buf bytes.Buffer
	e.w.log = slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	_, f, p := e.movie("Dune", 1, probeNoRef, 1)
	e.sidecar(f, filepath.Join(filepath.Dir(p), "Dune.nl.srt"), "nl", false, srt("SYNC", 30))
	e.run()
	var run, file map[string]any
	for _, l := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
		var m map[string]any
		if err := json.Unmarshal(l, &m); err != nil {
			t.Fatal(err)
		}
		switch m["msg"] {
		case "subtitle run":
			run = m
		case "speech in the audio of a file detected":
			file = m
		}
	}
	want := float64(proccost.Heavy.Milliseconds())
	if run == nil || run["ms"] != float64(4000) || run["cpuMs"] != want {
		t.Errorf("subtitle run line %v", run)
	}
	if file == nil || file["level"] != "INFO" || file["file"] != float64(f) || file["path"] != p ||
		file["ms"] != float64(4000) || file["cpuMs"] != want {
		t.Errorf("file line %v", file)
	}
}
