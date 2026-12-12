package ffmpeg

import (
	"bytes"
	"log/slog"
	"slices"
	"strings"
	"testing"
)

// A blocking write into a full stderr pipe stops the encode dead, so an over-long line must not stop the drain.
func TestTheDrainOutlastsALineTooLongToHold(t *testing.T) {
	marker := "[mp4 @ 0x1] [warning] Malformed AAC bitstream detected"
	tail, markers := drainLines(t, strings.Repeat("x", stderrLineBuffer*3), marker)
	if markers.failure() == nil || !slices.Contains(tail.snapshot(), marker) {
		t.Error("nothing printed after the over-long line was read")
	}
}

func drainLines(t *testing.T, lines ...string) (*ringTail, *markerWatch) {
	t.Helper()
	tail, markers := newRingTail(), &markerWatch{}
	drainStderr(t.Context(), strings.NewReader(strings.Join(lines, "\n")+"\n"), tail, markers)
	return tail, markers
}

// A complaint keeps its place whether or not ffmpeg named a context before the level tag.
func TestOnlyComplaintsAreRetained(t *testing.T) {
	tail, _ := drainLines(t, "[info] banner", "[hls @ 0x1] [verbose] opening seg", "[in#0 @ 0x1] [error] Error opening input", "[fatal] exiting", "[warning] slow")
	want := []string{"[in#0 @ 0x1] [error] Error opening input", "[fatal] exiting", "[warning] slow"}
	if got := tail.snapshot(); !slices.Equal(got, want) {
		t.Errorf("retained %q, want %q", got, want)
	}
}

// Each connection ffmpeg opens to its source is logged, and nothing else it chatters, so a slow start shows
// whether the origin was slow to answer or the file was read in pieces; a live read cannot flood the log.
func TestConnectionsAreLoggedWithoutTheChatter(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	opened := "[https @ 0x1] [info] Opening 'https://origin.test/v.mp4' for reading"
	attempt := "[tcp @ 0x2] [verbose] Starting connection attempt to 192.0.2.1 port 443"
	connected := "[tcp @ 0x2] [verbose] Successfully connected to 192.0.2.1 port 443"
	lines := []string{opened, attempt, connected, "[mov,mp4,m4a,3gp,3g2,mj2 @ 0x3] [verbose] demuxer chatter", "[info] Input #0, mov, from 'v.mp4':"}
	for range connectionLines {
		lines = append(lines, attempt)
	}
	drainLines(t, lines...)
	got := logs.String()
	for _, said := range []string{"Opening 'https://origin.test/v.mp4' for reading", "Starting connection attempt to 192.0.2.1 port 443", "Successfully connected to 192.0.2.1 port 443"} {
		if !strings.Contains(got, said) {
			t.Errorf("the connection line %q was not logged", said)
		}
	}
	for _, chatter := range []string{"demuxer chatter", "Input #0"} {
		if strings.Contains(got, chatter) {
			t.Errorf("%q is not a connection, yet it was logged", chatter)
		}
	}
	if n := strings.Count(got, `msg="ffmpeg connection" `); n != connectionLines {
		t.Errorf("logged %d connection lines, want the first %d", n, connectionLines)
	}
	if !strings.Contains(got, "ffmpeg opened more connections than are logged") {
		t.Error("the connection lines past the bound were dropped without a word")
	}
}
