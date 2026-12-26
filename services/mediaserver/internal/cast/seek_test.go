package cast

import (
	"context"
	"net/url"
	"slices"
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

func TestASeekMovesTheOriginalFileOnTheDeviceAndPreparesAnyOtherStreamAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		line := lend.NewLine()
		t.Cleanup(line.Leave)
		sought := make(chan time.Duration, 4)
		go func() {
			for {
				var cmd *mediav1.DeviceCommand
				select {
				case cmd = <-line.Outbox():
				case <-line.Done():
					return
				}
				call := cmd.GetCall()
				if seek := call.GetSeek(); seek != nil {
					sought <- seek.GetPosition().AsDuration()
				}
				line.Answer(&mediav1.AnswerRequest{CommandId: call.GetId(), Answer: &mediav1.AnswerRequest_Done_{Done: &mediav1.AnswerRequest_Done{}}})
			}
		}()
		d := lend.NewDevice(line, media.Capabilities{}, func() {}, func(*castorv1.Playhead) {}, func() {})
		c := &cast{ctx: t.Context(), seeks: make(chan recovery.Seek, 1)}
		c.now = latest.New(view{status: &castorv1.CastStatus{State: &castorv1.CastStatus_Casting{Casting: &castorv1.CastingStatus{Attempt: 1}}}})
		c.device.Store(d)
		ctx := t.Context()
		at := &url.URL{Scheme: "http", Host: "castor"}

		_ = d.Play(ctx, playback.Request{URL: at, Stream: playback.Source{ContentType: media.MP4, Timeline: playback.Finite(time.Hour)}})
		if err := c.seek(ctx, 20*time.Minute); err != nil {
			t.Fatal(err)
		}
		if got := <-sought; got != 20*time.Minute || len(c.seeks) != 0 {
			t.Errorf("the device sought %v and %d attempts were asked to move, want the device at 20m and none", got, len(c.seeks))
		}

		_ = d.Play(ctx, playback.Request{URL: at, Stream: playback.Progressive(media.MPEGTS, playback.Timeline{}, false)})
		moved := make(chan time.Duration, 1)
		go func() {
			s := <-c.seeks
			moved <- s.At
			s.Accepted <- nil
		}()
		if err := c.seek(ctx, 5*time.Minute); err != nil {
			t.Fatal(err)
		}
		if got := <-moved; got != 5*time.Minute || len(sought) != 0 {
			t.Errorf("the attempt was moved to %v and the device sought %d times, want the attempt prepared again at 5m", got, len(sought))
		}
	})
}

// On an LG C2 in Optimized mode, a seek left the playhead where the cast played before it for the 7 to 11 s castor
// took to prepare the stream again: the controls showed that position, and a +10 s pressed meanwhile counted from it.
func TestACastPreparedAgainFromASeekShowsWhereTheViewerMovedItUntilTheDeviceSaysWhereItPlays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		line := lend.NewLine()
		t.Cleanup(line.Leave)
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
				if call.GetPosition() != nil {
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
		at := &url.URL{Scheme: "http", Host: "castor"}

		_ = d.Play(ctx, playback.Request{URL: at, Stream: playback.Progressive(media.MPEGTS, playback.Finite(time.Hour), false)})
		d.Position(ctx)
		if err := c.seek(ctx, 5*time.Minute); err != nil {
			t.Fatal(err)
		}
		if h := head(); h.GetPosition().AsDuration() != 5*time.Minute || h.GetDuration().AsDuration() != time.Hour || h.GetPaused() || h.GetResuming() {
			t.Errorf("while castor prepares the cast again the playhead shows %v, want 5m of the hour", h)
		}
		// The device still plays the stream it was moved off: what it says of that stream is not where the cast is.
		d.Position(ctx)
		if h := head(); h.GetPosition().AsDuration() != 5*time.Minute {
			t.Errorf("the device's position in the stream it was moved off moved the playhead to %v, want 5m", h.GetPosition().AsDuration())
		}
		_ = d.Play(ctx, playback.Request{URL: at, Stream: playback.Progressive(media.MPEGTS, playback.Finite(55*time.Minute), false), Begins: 5 * time.Minute})
		d.Position(ctx)
		if h := head(); h.GetPosition().AsDuration() != 5*time.Minute+30*time.Second || h.GetDuration().AsDuration() != time.Hour {
			t.Errorf("the device handed the stream from 5m and 30s into it shows %v, want 5m30s of the hour", h)
		}
	})
}

// A Samsung told of seeks in time makes the viewer's seek itself. Where it does not, castor prepares the stream again, and
// the device is stopped before its stream is cut: it showed its viewer an error of the network until it had the next.
func TestADeviceThatAsksForItsStreamMakesTheSeekOrIsStoppedBeforeCastorDoes(t *testing.T) {
	for name, asks := range map[string]bool{"it asks for the stream there": true, "it does not": false} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				line := lend.NewLine()
				t.Cleanup(line.Leave)
				asked := make(chan struct{}, 1)
				var order []string
				go func() {
					for {
						var cmd *mediav1.DeviceCommand
						select {
						case cmd = <-line.Outbox():
						case <-line.Done():
							return
						}
						call := cmd.GetCall()
						switch call.GetOperation().(type) {
						case *mediav1.DeviceCommand_Call_Seek:
							order = append(order, "seek")
							if asks {
								asked <- struct{}{}
							}
						case *mediav1.DeviceCommand_Call_Stop:
							order = append(order, "stop")
						}
						line.Answer(&mediav1.AnswerRequest{CommandId: call.GetId(), Answer: &mediav1.AnswerRequest_Done_{Done: &mediav1.AnswerRequest_Done{}}})
					}
				}()
				c := &cast{ctx: t.Context(), seeks: make(chan recovery.Seek)}
				c.now = latest.New(view{status: &castorv1.CastStatus{State: &castorv1.CastStatus_Casting{Casting: &castorv1.CastingStatus{Attempt: 1}}}})
				d := lend.NewDevice(line, media.Capabilities{}, func() {}, c.heard, func() {})
				c.device.Store(d)
				go func() {
					select {
					case s := <-c.seeks:
						s.Leaving()
						s.Accepted <- nil
						// Recovery cuts the stream from here on.
						order = append(order, "cut")
					case <-line.Done():
					}
				}()
				ctx := t.Context()
				_ = d.Play(ctx, playback.Request{URL: &url.URL{Scheme: "http", Host: "castor"}, Stream: playback.Progressive(media.MPEGTS, playback.Finite(time.Hour), true), Asked: asked})
				if err := c.seek(ctx, 20*time.Minute); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				want := []string{"seek", "stop", "cut"}
				if asks {
					want = want[:1]
				}
				if !slices.Equal(order, want) {
					t.Errorf("the seek went %v, want %v", order, want)
				}
				now, _ := c.now.Load()
				if at := now.status.GetCasting().GetPlayhead().GetPosition().AsDuration(); at != 20*time.Minute {
					t.Errorf("the playhead shows %v, want 20m", at)
				}
			})
		})
	}
}

// A Samsung that took more than ten seconds to load its file from where the viewer moved it was handed the same file again,
// which it began anew. Castor waits for it, makes a stream from there only where the device refused, and holds up neither
// the end of the cast nor a viewer who gave up.
func TestADeviceSlowToSeekWithinItsFileIsWaitedFor(t *testing.T) {
	for _, tt := range []struct {
		name            string
		takes           time.Duration
		refuses         bool
		endsAt, leaveAt time.Duration
		moved, fails    bool
		within          time.Duration
	}{
		{name: "it answers late", takes: 20 * time.Second, within: 20 * time.Second},
		{name: "it refuses", takes: 8 * time.Second, refuses: true, moved: true, within: 8 * time.Second},
		{name: "the cast ends meanwhile", takes: 20 * time.Second, endsAt: 3 * time.Second, fails: true, within: 3 * time.Second},
		{name: "the viewer leaves meanwhile", takes: 20 * time.Second, leaveAt: 3 * time.Second, fails: true, within: 3 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				line := lend.NewLine()
				t.Cleanup(line.Leave)
				go func() {
					for {
						var cmd *mediav1.DeviceCommand
						select {
						case cmd = <-line.Outbox():
						case <-line.Done():
							return
						}
						call := cmd.GetCall()
						if call == nil {
							continue
						}
						go func() {
							answer := &mediav1.AnswerRequest{CommandId: call.GetId(), Answer: &mediav1.AnswerRequest_Done_{Done: &mediav1.AnswerRequest_Done{}}}
							if call.GetSeek() != nil {
								time.Sleep(tt.takes)
								if tt.refuses {
									answer.Answer = &mediav1.AnswerRequest_Error{Error: &mediav1.DeviceError{Error: &mediav1.DeviceError_Message{Message: "Transition not available"}}}
								}
							}
							line.Answer(answer)
						}()
					}
				}()
				ending, end := context.WithCancel(t.Context())
				defer end()
				c := &cast{ctx: ending, seeks: make(chan recovery.Seek)}
				c.now = latest.New(view{status: &castorv1.CastStatus{State: &castorv1.CastStatus_Casting{Casting: &castorv1.CastingStatus{Attempt: 1}}}})
				d := lend.NewDevice(line, media.Capabilities{}, func() {}, c.heard, func() {})
				c.device.Store(d)
				var moves []recovery.Seek
				go func() {
					select {
					case s := <-c.seeks:
						moves = append(moves, s)
						s.Leaving()
						s.Accepted <- nil
					case <-line.Done():
					}
				}()
				_ = d.Play(t.Context(), playback.Request{URL: &url.URL{Scheme: "http", Host: "castor"}, Stream: playback.Source{ContentType: media.MKV, Timeline: playback.Finite(time.Hour)}})
				viewer, leave := context.WithCancel(t.Context())
				defer leave()
				if tt.endsAt > 0 {
					time.AfterFunc(tt.endsAt, end)
				}
				if tt.leaveAt > 0 {
					time.AfterFunc(tt.leaveAt, leave)
				}
				began := time.Now()
				err := c.seek(viewer, 20*time.Minute)
				if took := time.Since(began); took > tt.within+time.Second || (err != nil) != tt.fails {
					t.Errorf("c.seek() = %v after %v, want it failed: %t within %v", err, took, tt.fails, tt.within)
				}
				synctest.Wait()
				if (len(moves) == 1) != tt.moved || len(moves) > 1 {
					t.Fatalf("%d streams were made from there, want one: %t", len(moves), tt.moved)
				}
				if tt.moved && (!moves[0].Refused || moves[0].At != 20*time.Minute) {
					t.Errorf("recovery was asked %+v, want a stream from 20m for a device that refused", moves[0])
				}
				time.Sleep(time.Minute)
			})
		})
	}
}
