package cast

import (
	"fmt"
	"net/url"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/types/known/durationpb"

	mediav1 "github.com/stupside/castor/gen/castor/media/v1"
	castorv1 "github.com/stupside/castor/gen/castor/v1"
	"github.com/stupside/castor/internal/latest"
	"github.com/stupside/castor/services/mediaserver/internal/cast/playback"
	"github.com/stupside/castor/services/mediaserver/internal/cast/recovery"
	"github.com/stupside/castor/services/mediaserver/internal/lend"
	"github.com/stupside/castor/services/mediaserver/internal/media"
)

// Gigaset's speakers answer Pause with UPnP 401: the viewer's pause did nothing, and the cast played on.
func TestAPauseTheDeviceCannotMakeStopsItWhereItPlaysAndResumesFromThere(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		line := lend.NewLine()
		t.Cleanup(line.Leave)
		var mu sync.Mutex
		var events []string
		record := func(e string) { mu.Lock(); events = append(events, e); mu.Unlock() }
		seen := func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(events) }
		go func() {
			for {
				var cmd *mediav1.DeviceCommand
				select {
				case cmd = <-line.Outbox():
				case <-line.Done():
					return
				}
				call := cmd.GetCall()
				answer := &mediav1.AnswerRequest{CommandId: call.GetId(), Answer: &mediav1.AnswerRequest_Done_{Done: &mediav1.AnswerRequest_Done{}}}
				switch call.GetOperation().(type) {
				case *mediav1.DeviceCommand_Call_Pause:
					record("pause")
					answer.Answer = &mediav1.AnswerRequest_Error{Error: &mediav1.DeviceError{Error: &mediav1.DeviceError_Unsupported_{Unsupported: &mediav1.DeviceError_Unsupported{Cause: "UPnPError 401 Invalid Action"}}}}
				case *mediav1.DeviceCommand_Call_Stop:
					record("stop")
				case *mediav1.DeviceCommand_Call_Position:
					answer.Answer = &mediav1.AnswerRequest_Position_{Position: &mediav1.AnswerRequest_Position{At: durationpb.New(30 * time.Second)}}
				}
				line.Answer(answer)
			}
		}()
		c := &cast{ctx: t.Context(), seeks: make(chan recovery.Seek)}
		c.now = latest.New(view{status: &castorv1.CastStatus{State: &castorv1.CastStatus_Casting{Casting: &castorv1.CastingStatus{Attempt: 1}}}})
		d := lend.NewDevice(line, media.Capabilities{}, func() {}, c.heard, func() {})
		c.device.Store(d)
		// Recovery takes each move the cast asks for, leaving the device's stream behind.
		go func() {
			for {
				select {
				case s := <-c.seeks:
					record(fmt.Sprintf("move %s held %t", s.At, s.Hold))
					s.Leaving()
					s.Accepted <- nil
				case <-line.Done():
					return
				}
			}
		}()
		head := func() *castorv1.Playhead {
			now, _ := c.now.Load()
			return now.status.GetCasting().GetPlayhead()
		}
		ctx := t.Context()

		// Asked is a device castor stops before a move takes its stream away: a pause stops it once all the same.
		_ = d.Play(ctx, playback.Request{URL: &url.URL{Scheme: "http", Host: "castor"}, Stream: playback.Progressive(media.MPEGTS, playback.Finite(time.Hour), false), Asked: make(chan struct{})})
		d.Position(ctx)
		time.Sleep(2 * time.Second)
		if err := c.hold(ctx, true); err != nil {
			t.Fatalf("the viewer's pause on a device without one: %v", err)
		}
		if want := []string{"pause", "move 32s held true", "stop"}; !slices.Equal(seen(), want) {
			t.Errorf("the pause did %v, want %v: the cast held where the device played, then the device stopped", seen(), want)
		}
		if h := head(); h.GetPosition().AsDuration() != 32*time.Second || !h.GetPaused() || h.GetDuration().AsDuration() != time.Hour || !h.GetPauseless() || h.GetResuming() {
			t.Errorf("the playhead shows %v, want paused at 32s of the hour, on a device with no pause of its own", h)
		}
		if err := c.hold(ctx, true); err != nil || len(seen()) != 3 {
			t.Errorf("a second pause: %v, did %v; want nothing more", err, seen())
		}

		if err := c.seek(ctx, 45*time.Second); err != nil {
			t.Fatal(err)
		}
		if h := head(); h.GetPosition().AsDuration() != 45*time.Second || !h.GetPaused() {
			t.Errorf("the playhead of the cast moved while paused shows %v, want paused at 45s", h)
		}
		if err := c.hold(ctx, false); err != nil {
			t.Fatal(err)
		}
		if h := head(); h.GetPosition().AsDuration() != 45*time.Second || h.GetPaused() || c.parked != nil || !h.GetResuming() || !h.GetPauseless() {
			t.Errorf("the playhead of the resumed cast shows %v, want playing from 45s once the cast is prepared again", h)
		}

		// Paused again before the stream from 45s reached the device, the cast is held without asking the device.
		if err := c.hold(ctx, true); err != nil {
			t.Fatal(err)
		}
		want := []string{"pause", "move 32s held true", "stop", "move 45s held true", "move 45s held false", "move 45s held true", "stop"}
		if !slices.Equal(seen(), want) {
			t.Errorf("did %v, want %v", seen(), want)
		}

		// Resumed, the cast is prepared again until the device is handed it and says it plays.
		if err := c.hold(ctx, false); err != nil {
			t.Fatal(err)
		}
		_ = d.Play(ctx, playback.Request{URL: &url.URL{Scheme: "http", Host: "castor"}, Stream: playback.Progressive(media.MPEGTS, playback.Finite(time.Hour), false), Begins: 45 * time.Second})
		d.Position(ctx)
		if h := head(); h.GetResuming() || !h.GetPauseless() || h.GetPaused() {
			t.Errorf("the playhead of the device that plays the resumed cast shows %v, want it playing, still with no pause of its own", h)
		}

		// Moved before the resumed cast reached the device, the cast is still being prepared again, from where it was moved.
		if err := c.hold(ctx, true); err != nil {
			t.Fatal(err)
		}
		if err := c.hold(ctx, false); err != nil {
			t.Fatal(err)
		}
		if err := c.seek(ctx, time.Minute); err != nil {
			t.Fatal(err)
		}
		if h := head(); h.GetPosition().AsDuration() != time.Minute || !h.GetResuming() || !h.GetPauseless() || h.GetPaused() {
			t.Errorf("the resumed cast moved before the device plays it shows %v, want it prepared again from 1m, on a device with no pause of its own", h)
		}
	})
}
