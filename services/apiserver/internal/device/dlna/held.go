package dlna

import (
	"cmp"
	"context"
	"log/slog"
	"net/url"
	"time"
)

// Android extension: patience for a renderer that keeps Play unanswered behind a prompt on its screen.

const (
	// heldPlayPatience is how long a renderer may keep Play unanswered, as one does while a prompt it shows on
	// screen waits for the viewer: LG webOS 5 holds Play behind "Impossibile riconoscere il file" until OK is pressed.
	heldPlayPatience = 45 * time.Second
	heldPlayPoll     = time.Second
)

// sendHeldPlay sends the Play that hands over a stream and keeps the request open for its patience. Unanswered past
// actionTimeout, the renderer is watched meanwhile: playing the stream it was handed is the acknowledgement it has not
// sent yet. A session without that patience sends an ordinary Play.
func (s *session) sendHeldPlay(ctx context.Context, target *url.URL) error {
	if s.patience <= 0 {
		return s.sendPlay(ctx)
	}
	sending, cancel := context.WithTimeout(ctx, s.patience)
	defer cancel()
	answered := make(chan error, 1)
	go func() {
		answered <- s.perform(sending, "Play", &struct{ InstanceID, Speed string }{"0", "1"})
	}()
	select {
	case err := <-answered:
		return err
	case <-time.After(actionTimeout):
	}
	if s.playingStream(ctx, target) {
		slog.InfoContext(ctx, "device confirmed playback after Play timed out", "device", s.name())
		return nil
	}
	slog.WarnContext(ctx, "dlna renderer holds Play unanswered; it may be waiting on a prompt shown on its screen",
		"device", s.name(), "after", actionTimeout, "patience", s.patience)
	return s.watchHeldPlay(sending, target, answered)
}

// watchHeldPlay logs each change in what the renderer says while it holds Play, until it answers or plays target.
func (s *session) watchHeldPlay(ctx context.Context, target *url.URL, answered <-chan error) error {
	polls := time.NewTicker(heldPlayPoll)
	defer polls.Stop()
	held := time.Now()
	var last heldReading
	for {
		select {
		case err := <-answered:
			slog.InfoContext(ctx, "dlna renderer answered the held Play", "device", s.name(),
				"held_for", (actionTimeout + time.Since(held)).Round(time.Millisecond), "error", err)
			return err
		case <-polls.C:
		}
		now := s.readHeld(ctx, target)
		if now != last {
			slog.InfoContext(ctx, "dlna renderer while it holds Play", "device", s.name(), "state", now.state,
				"status", now.status, "holds", cmp.Or(now.holds, "unknown"), "error", now.fault)
			last = now
		}
		// Only the stream handed, playing, stands for the answer. Anything else, an error or an older stream still
		// playing behind a prompt, is waited out: the viewer may yet confirm, and the final check after Play decides.
		if now.state == statePlaying && now.status != transportStatusError && now.holds == holdsHanded {
			slog.InfoContext(ctx, "device confirmed playback while it held Play", "device", s.name(),
				"held_for", (actionTimeout + time.Since(held)).Round(time.Millisecond))
			return nil
		}
	}
}

// sendHeldSeek sends a seek to at, target on the renderer's clock, and keeps the request open for as long as ctx allows.
// Unanswered past actionTimeout, the renderer is watched meanwhile: playing from there is the answer it has not sent yet.
func (s *session) sendHeldSeek(ctx context.Context, target string, at time.Duration) error {
	sent := time.Now()
	answered := make(chan error, 1)
	go func() {
		answered <- s.perform(ctx, "Seek", &struct{ InstanceID, Unit, Target string }{"0", "REL_TIME", target})
	}()
	select {
	case err := <-answered:
		return err
	case <-time.After(actionTimeout):
	}
	polls := time.NewTicker(heldPlayPoll)
	defer polls.Stop()
	last := transportState("unasked")
	for {
		state := s.state(ctx)
		if state != last {
			slog.InfoContext(ctx, "dlna renderer holds Seek unanswered", "device", s.name(), "target", target, "state", state,
				"held_for", time.Since(sent).Round(time.Millisecond))
			last = state
		}
		if state == statePlaying || state == statePaused {
			if head, err := s.Position(ctx); err == nil && reached(head.At, at, sent) {
				slog.InfoContext(ctx, "device confirmed the seek while it held it", "device", s.name(), "target", target,
					"held_for", time.Since(sent).Round(time.Millisecond))
				return nil
			}
		}
		select {
		case err := <-answered:
			return err
		case <-polls.C:
		}
	}
}

// reached is whether a renderer told at sent to play from target may be at now: there, or as far past it as it has played.
func reached(now, target time.Duration, sent time.Time) bool {
	target = target.Truncate(time.Second)
	return now >= target && now <= target+time.Since(sent)+3*time.Second
}

const (
	holdsHanded  = "the handed stream"
	holdsAnother = "another stream"
)

// heldReading is what a renderer said while holding Play, comparable so that only a change is logged.
type heldReading struct {
	state  transportState
	status string
	// holds is whose stream the renderer names, empty where it did not say.
	holds string
	fault string
}

func (s *session) readHeld(ctx context.Context, target *url.URL) heldReading {
	asking, cancel := context.WithTimeout(ctx, actionTimeout)
	defer cancel()
	info, err := s.transportInfo(asking)
	if err != nil {
		return heldReading{fault: err.Error()}
	}
	r := heldReading{state: info.CurrentTransportState, status: info.CurrentTransportStatus}
	switch uri, err := s.currentURI(asking); {
	case err != nil:
		r.fault = err.Error()
	case uri == target.String():
		r.holds = holdsHanded
	case uri != "":
		r.holds = holdsAnother
	}
	return r
}
