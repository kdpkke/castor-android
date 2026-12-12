package dlna

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"time"
)

const (
	playTransitionTimeout = 8 * time.Second
	playTransitionPoll    = 300 * time.Millisecond
	playTransitionLimit   = 5
)

const (
	// heldPlayPatience is how long a renderer may keep Play unanswered, as one does while a prompt it shows on
	// screen waits for the viewer: LG webOS 5 holds Play behind "Impossibile riconoscere il file" until OK is pressed.
	heldPlayPatience = 45 * time.Second
	heldPlayPoll     = time.Second
)

// sendPlay sends Play and keeps the request open for heldPlayPatience. Unanswered past actionTimeout, the renderer
// is watched meanwhile: playing the stream it was handed is the acknowledgement it has not sent yet.
func (s *session) sendPlay(ctx context.Context, target *url.URL) error {
	sending, cancel := context.WithTimeout(ctx, heldPlayPatience)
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
	slog.WarnContext(ctx, "dlna renderer holds Play unanswered; it may be waiting on a prompt shown on its screen",
		"device", s.name(), "after", actionTimeout, "patience", heldPlayPatience)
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
		if now.state == statePlaying && now.holds == holdsHanded {
			slog.InfoContext(ctx, "device confirmed playback while it held Play", "device", s.name(),
				"held_for", (actionTimeout + time.Since(held)).Round(time.Millisecond))
			return nil
		}
	}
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

// recoverPlayTransition gives a busy renderer time to settle after it answers Play with 701.
func (s *session) recoverPlayTransition(ctx context.Context, target *url.URL, play func(context.Context) error, attempts int, fault error) error {
	var info transportInfo
	var loggedAttempt int
	fail := func(reason error) error {
		slog.InfoContext(ctx, "dlna play handover abandoned", "device", s.name(), "state", info.CurrentTransportState,
			"status", info.CurrentTransportStatus, "reason", reason)
		return fmt.Errorf("sending DLNA Play in state %q (status %q): %w; recovery: %w",
			info.CurrentTransportState, info.CurrentTransportStatus, fault, reason)
	}
	for {
		if ctx.Err() != nil {
			return fail(context.Cause(ctx))
		}
		current, err := s.transportInfo(ctx)
		if err != nil {
			if ctx.Err() != nil {
				err = context.Cause(ctx)
			}
			return fail(err)
		}
		if loggedAttempt != attempts || current.CurrentTransportState != info.CurrentTransportState ||
			current.CurrentTransportStatus != info.CurrentTransportStatus {
			slog.InfoContext(ctx, "dlna transport after Play 701", "device", s.name(), "attempt", attempts,
				"state", current.CurrentTransportState, "status", current.CurrentTransportStatus)
			loggedAttempt = attempts
		}
		info = current
		if info.CurrentTransportStatus == transportStatusError {
			return fail(fmt.Errorf("renderer reported %s", transportStatusError))
		}
		switch info.CurrentTransportState {
		case statePlaying:
			if err := s.holdsURI(ctx, target); err != nil {
				return fail(err)
			}
			slog.InfoContext(ctx, "dlna renderer started on its own", "device", s.name())
			return nil
		case stateStopped, statePaused:
			if attempts >= playTransitionLimit {
				return fail(errors.New("Play attempt limit reached"))
			}
			// A second controller may have changed the resource while the renderer was busy.
			if err := s.holdsURI(ctx, target); err != nil {
				return fail(err)
			}
			attempts++
			err := play(ctx)
			if err == nil {
				slog.InfoContext(ctx, "dlna renderer accepted Play after retry", "device", s.name(), "attempt", attempts)
				return nil
			}
			if !upnpError(err, transitionUnavailable) {
				return fail(err)
			}
		case stateTransitioning:
			// Wait for the new resource to start or for the renderer to accept Play.
		default:
			return fail(errors.New("renderer is not ready to play"))
		}
		select {
		case <-ctx.Done():
			return fail(context.Cause(ctx))
		case <-time.After(playTransitionPoll):
		}
	}
}
