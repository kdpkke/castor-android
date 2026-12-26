package dlna

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/stupside/castor/services/apiserver/internal/device"
)

func (s *session) Controls() device.Controls {
	p := s.played.Load()
	return device.Controls{Pause: true, Seek: p != nil && p.seekable}
}

// How long a seek is waited for. A Samsung UE50RU7170 answers one once the picture is back: in 1.3 to 8.7 s, and five times
// not within ten, while it was already reading its file from there. Given up on, it was handed the file anew, from its
// start. Until it plays again it refuses the next seek with 701.
const (
	// seekPatience bounds the viewer's seek, its refusals included.
	seekPatience   = 30 * time.Second
	seekRetryEvery = 500 * time.Millisecond
	// seekRetryFor is how long a renderer may refuse a seek while it says it is ready for one.
	seekRetryFor = 6 * time.Second
)

func (s *session) Seek(ctx context.Context, at time.Duration) error {
	p := s.played.Load()
	if at < 0 || p == nil || !p.seekable {
		return device.ErrUnsupportedControl
	}
	// AVTransport's REL_TIME refers to the current track, including a paused one.
	target := fmt.Sprintf("%d:%02d:%02d", int64(at/time.Hour), int64(at/time.Minute)%60, int64(at/time.Second)%60)
	ctx, cancel := context.WithTimeout(ctx, seekPatience)
	defer cancel()
	seek := func() error { return s.sendHeldSeek(ctx, target, at) }
	err := seek()
	if upnpError(err, transitionUnavailable) {
		err = s.seekSettled(ctx, seek, err)
	}
	if upnpError(err, actionFailed) && p.file && s.state(ctx) == statePaused {
		// LG's renderer seeks a file only while it plays, so it is played, sought and held again.
		// Not a stream castor makes: that renderer stalls seeking one while it plays.
		err = s.Resume(ctx)
		if err == nil {
			s.awaitPlaying(ctx)
			err = errors.Join(seek(), s.Pause(ctx))
		}
	}
	if err != nil {
		return fmt.Errorf("seeking playback: %w", err)
	}
	return nil
}

// seekSettled sends a refused seek again once the renderer plays or holds its stream. A Samsung UE50RU7170 sought while it
// still loads from the last seek refuses with 701, and castor then made the stream anew from there, which kept the picture
// away for ten seconds and more.
func (s *session) seekSettled(ctx context.Context, seek func() error, refused error) error {
	// ready is since when it may have been refusing for another reason than that it loads.
	ready, last := time.Now(), transportState("unasked")
	for upnpError(refused, transitionUnavailable) && time.Since(ready) < seekRetryFor {
		select {
		case <-ctx.Done():
			return refused
		case <-time.After(seekRetryEvery):
		}
		state, busy := s.settling(ctx)
		if state != last {
			slog.InfoContext(ctx, "the renderer refused to seek", "device", s.name(), "state", state, "busy", busy)
			last = state
		}
		switch {
		case busy:
			ready = time.Now()
		case state == statePlaying, state == statePaused:
			refused = seek()
		case state != "":
			// It holds no stream to seek within.
			return refused
		}
	}
	return refused
}

// settling is the renderer's transport state, and whether it is still busy with what it was told before: moving, or too
// taken up to answer.
func (s *session) settling(ctx context.Context) (state transportState, busy bool) {
	asking, cancel := context.WithTimeout(ctx, actionTimeout)
	defer cancel()
	info, err := s.transportInfo(asking)
	return info.CurrentTransportState, info.CurrentTransportState == stateTransitioning || err != nil && asking.Err() != nil
}

// state is the renderer's transport state, empty where it does not answer.
func (s *session) state(ctx context.Context) transportState {
	ctx, cancel := context.WithTimeout(ctx, actionTimeout)
	defer cancel()
	info, _ := s.transportInfo(ctx)
	return info.CurrentTransportState
}

// awaitPlaying gives a renderer told to play a moment to say it does.
func (s *session) awaitPlaying(ctx context.Context) {
	for range 25 {
		if state := s.state(ctx); state == "" || state == statePlaying {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
}
