package proccost

import (
	"context"
	"log/slog"
	"os/exec"
	"sync"
	"testing"
	"time"
)

func TestDoneMeasuresAChildProcess(t *testing.T) {
	ctx, m := Start(context.Background())
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "i=0; while [ $i -lt 20000 ]; do i=$((i+1)); done")
	start := time.Now()
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	Done(ctx, cmd, start)
	c := m.Total()
	if c.CPU <= 0 || c.Wall <= 0 {
		t.Fatalf("Total = %+v, want CPU and wall time", c)
	}
	if c.Wall > time.Since(start) {
		t.Fatalf("wall %v longer than the run", c.Wall)
	}
}

func TestDoneWithoutStartRecordsNothing(t *testing.T) {
	ctx, m := Start(context.Background())
	cmd := exec.CommandContext(ctx, "/does/not/exist")
	start := time.Now()
	if err := cmd.Run(); err == nil {
		t.Fatal("ran a missing binary")
	}
	Done(ctx, cmd, start)
	if c := m.Total(); c != (Cost{}) {
		t.Fatalf("Total = %+v, want none", c)
	}
}

func TestNestedMetersAddUp(t *testing.T) {
	ctx, run := Start(context.Background())
	for range 2 {
		fctx, file := Start(ctx)
		Record(fctx, Cost{Wall: time.Second, CPU: 3 * time.Second})
		if c := file.Total(); c != (Cost{Wall: time.Second, CPU: 3 * time.Second}) {
			t.Fatalf("file = %+v", c)
		}
	}
	Record(ctx, Cost{Wall: time.Second})
	if c := run.Total(); c != (Cost{Wall: 3 * time.Second, CPU: 6 * time.Second}) {
		t.Fatalf("run = %+v", c)
	}
}

func TestRecordWithoutMeterIsANoOp(t *testing.T) {
	Record(context.Background(), Cost{CPU: time.Second}) // must not panic
}

func TestRecordIsSafeForConcurrentUse(t *testing.T) {
	ctx, m := Start(context.Background())
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() { Record(ctx, Cost{CPU: time.Millisecond}) })
	}
	wg.Wait()
	if got := m.Total().CPU; got != 50*time.Millisecond {
		t.Fatalf("CPU = %v", got)
	}
}

func TestAttrs(t *testing.T) {
	got := Cost{Wall: 1500 * time.Millisecond, CPU: 2*time.Minute + 250*time.Millisecond}.Attrs()
	want := []any{"ms", int64(1500), "cpuMs", int64(120250)}
	if len(got) != len(want) {
		t.Fatalf("Attrs = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Attrs = %v, want %v", got, want)
		}
	}
}

func TestLevelPromotesHeavyUnits(t *testing.T) {
	if l := (Cost{CPU: Heavy - time.Second}).Level(); l != slog.LevelDebug {
		t.Fatalf("light: %v", l)
	}
	if l := (Cost{CPU: Heavy}).Level(); l != slog.LevelInfo {
		t.Fatalf("heavy: %v", l)
	}
}
