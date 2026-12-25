package lend

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	mediav1 "github.com/stupside/castor/gen/castor/media/v1"
	castorv1 "github.com/stupside/castor/gen/castor/v1"
	"github.com/stupside/castor/services/mediaserver/internal/cast/health"
	"github.com/stupside/castor/services/mediaserver/internal/cast/playback"
	"github.com/stupside/castor/services/mediaserver/internal/media"
	"google.golang.org/protobuf/types/known/durationpb"
)

// remote is a device that says it plays at, paused when its own remote paused it, and records every press it takes.
type remote struct {
	presses     []string
	plays       []*mediav1.DeviceCommand_Play
	heads       []*castorv1.Playhead
	paused      bool
	refusePause bool
	// late, where set, holds where the device says it plays until it is closed.
	late chan struct{}
	// pauseless answers Pause as a control the device does not have, as Gigaset's speakers answer UPnP 401.
	pauseless bool
	// unpaused hears the viewer's held pause the device could not make on the stream handed.
	unpaused chan struct{}
	// sought is what the device does on a seek, nil for nothing; refuseSeek has it refuse one.
	sought     func()
	refuseSeek bool
}

func (r *remote) device(t *testing.T, at time.Duration) *Device {
	t.Helper()
	l, sent := attached(t)
	t.Cleanup(l.Leave)
	go func() {
		for {
			var cmd *mediav1.DeviceCommand
			select {
			case cmd = <-sent:
			case <-l.Done():
				return
			}
			call := cmd.GetCall()
			answer := &mediav1.AnswerRequest{CommandId: call.GetId(), Answer: &mediav1.AnswerRequest_Done_{Done: &mediav1.AnswerRequest_Done{}}}
			switch op := call.GetOperation().(type) {
			case *mediav1.DeviceCommand_Call_Play:
				r.presses = append(r.presses, "play")
				r.plays = append(r.plays, op.Play)
			case *mediav1.DeviceCommand_Call_Pause:
				r.presses = append(r.presses, "pause")
				switch {
				case r.pauseless:
					answer.Answer = &mediav1.AnswerRequest_Error{Error: &mediav1.DeviceError{Error: &mediav1.DeviceError_Unsupported_{Unsupported: &mediav1.DeviceError_Unsupported{Cause: "UPnPError 401 Invalid Action"}}}}
				case r.refusePause:
					answer.Answer = &mediav1.AnswerRequest_Error{Error: &mediav1.DeviceError{Error: &mediav1.DeviceError_Message{Message: "busy"}}}
				default:
					r.paused = true
				}
			case *mediav1.DeviceCommand_Call_Stop:
				r.presses = append(r.presses, "stop")
			case *mediav1.DeviceCommand_Call_Resume:
				r.paused = false
				r.presses = append(r.presses, "resume")
			case *mediav1.DeviceCommand_Call_Seek:
				r.presses = append(r.presses, "seek "+call.GetSeek().GetPosition().AsDuration().String())
				if r.refuseSeek {
					answer.Answer = &mediav1.AnswerRequest_Error{Error: &mediav1.DeviceError{Error: &mediav1.DeviceError_Message{Message: "UPnPError 701"}}}
				}
				if r.sought != nil {
					r.sought()
				}
			case *mediav1.DeviceCommand_Call_Position:
				answer.Answer = &mediav1.AnswerRequest_Position_{Position: &mediav1.AnswerRequest_Position{At: durationpb.New(at), Paused: r.paused}}
				if late := r.late; late != nil {
					go func() { <-late; l.Answer(answer) }()
					continue
				}
			}
			l.Answer(answer)
		}
	}()
	return NewDevice(l, media.Capabilities{}, func() {}, func(head *castorv1.Playhead) { r.heads = append(r.heads, head) }, func() {
		if r.unpaused != nil {
			r.unpaused <- struct{}{}
		}
	})
}

func TestADeviceWithoutAPauseOfItsOwnIsPressedForOneOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{pauseless: true}
		d := r.device(t, 0)
		ctx := t.Context()
		_ = d.Play(ctx, fromAMinuteIn)
		if err := d.Hold(ctx, Viewer, true); !errors.Is(err, media.ErrUnsupported) {
			t.Fatalf("the viewer's pause on a device without one = %v, want %v", err, media.ErrUnsupported)
		}
		if err := d.Hold(ctx, Castor, true); !errors.Is(err, media.ErrUnsupported) {
			t.Errorf("castor's own hold = %v, want %v", err, media.ErrUnsupported)
		}
		d.Reload(2 * time.Minute)
		if err := d.Hold(ctx, Viewer, true); !errors.Is(err, media.ErrUnsupported) {
			t.Errorf("the viewer's pause between streams = %v, want %v rather than a press held for the next", err, media.ErrUnsupported)
		}
		_ = d.Play(ctx, fromAMinuteIn)
		d.mu.Lock()
		state := d.moves.State()
		d.mu.Unlock()
		if want := []string{"play", "pause", "play"}; !slices.Equal(r.presses, want) || state != playing {
			t.Errorf("pressed %v, the device %s; want %v, playing: a device that refused a pause is not pressed for another", r.presses, state, want)
		}
	})
}

func TestTheViewersHeldPauseADeviceCannotMakeIsHandedBackToTheCast(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{pauseless: true, unpaused: make(chan struct{}, 1)}
		d := r.device(t, 0)
		ctx := t.Context()
		_ = d.Play(ctx, fromAMinuteIn)
		d.Reload(2 * time.Minute)
		if err := d.Hold(ctx, Viewer, true); err != nil {
			t.Fatalf("the viewer's pause between streams on a device not known to lack one: %v", err)
		}
		if err := d.Play(ctx, fromAMinuteIn); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if len(r.unpaused) != 1 {
			t.Errorf("the cast heard of %d pauses the device could not make, want the viewer's one", len(r.unpaused))
		}
	})
}

func TestTheDeviceIsWhereItSaidItPlaysOrWhereItIsMoved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{}
		d := r.device(t, 30*time.Second)
		ctx := t.Context()
		_ = d.Play(ctx, fromAMinuteIn)
		if at := d.Where(); at != time.Minute {
			t.Errorf("a device that has not said where it plays is at %v, want where its stream begins, 1m", at)
		}
		d.Position(ctx)
		time.Sleep(5 * time.Second)
		if at := d.Where(); at != time.Minute+35*time.Second {
			t.Errorf("a device that said 30s into its stream 5s ago is at %v, want 1m35s", at)
		}
		r.paused = true
		d.Position(ctx)
		time.Sleep(5 * time.Second)
		if at := d.Where(); at != time.Minute+30*time.Second {
			t.Errorf("a device paused from its own remote is at %v, want where it said, 1m30s", at)
		}
		_ = d.Play(ctx, playback.Request{URL: fromAMinuteIn.URL, Stream: fromAMinuteIn.Stream, Begins: 20 * time.Minute})
		if at := d.Where(); at != 20*time.Minute {
			t.Errorf("a device handed a stream from 20m, as recovery hands the next link, is at %v before it says where it plays", at)
		}
		d.Reload(7 * time.Minute)
		if at := d.Where(); at != 7*time.Minute {
			t.Errorf("a device moved to 7m is at %v", at)
		}
		if err := d.Stop(ctx); err != nil || r.presses[len(r.presses)-1] != "stop" {
			t.Errorf("stopping the device: %v, pressed %v", err, r.presses)
		}
	})
}

// fromAMinuteIn is ninety minutes of the media handed from a minute in.
var fromAMinuteIn = playback.Request{URL: &url.URL{Scheme: "http", Host: "castor"}, Stream: playback.Source{Timeline: playback.Finite(90 * time.Minute)}, Begins: time.Minute}

func TestTheDevicePlaysOnlyOnceNeitherTheViewerNorCastorHoldsIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{}
		d := r.device(t, 0)
		ctx := t.Context()
		for _, err := range []error{
			d.Play(ctx, fromAMinuteIn),
			d.Hold(ctx, Viewer, true),
			d.Resume(ctx),
			d.Pause(ctx),
			d.Hold(ctx, Viewer, false),
			d.Hold(ctx, Viewer, false),
			d.Resume(ctx),
		} {
			if err != nil {
				t.Fatal(err)
			}
		}
		if want := []string{"play", "pause", "resume"}; !slices.Equal(r.presses, want) {
			t.Errorf("the device was pressed %v, want %v", r.presses, want)
		}
	})
}

func TestANewStreamPlaysWhateverPauseCameBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{}
		d := r.device(t, 0)
		ctx := t.Context()
		if err := d.Hold(ctx, Viewer, true); err != nil {
			t.Errorf("the viewer's pause before the device was handed a stream: %v, want it kept for the stream", err)
		}
		_ = d.Play(ctx, fromAMinuteIn)
		_ = d.Hold(ctx, Viewer, true)
		_ = d.Play(ctx, fromAMinuteIn)
		_ = d.Hold(ctx, Viewer, true)
		if want := []string{"play", "pause", "play", "pause"}; !slices.Equal(r.presses, want) {
			t.Errorf("the device was pressed %v, want %v", r.presses, want)
		}
	})
}

func TestThePlayheadIsInTheWholeMediaNotTheStreamHanded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{}
		d := r.device(t, 30*time.Second)
		ctx := t.Context()
		d.Position(ctx)
		_ = d.Play(ctx, fromAMinuteIn)
		_ = d.Hold(ctx, Viewer, true)
		d.Position(ctx)
		if len(r.heads) != 1 {
			t.Fatalf("heard %v, want one playhead: none before the device took a stream or said where it plays", r.heads)
		}
		if head := r.heads[0]; head.GetPosition().AsDuration() != 90*time.Second || head.GetDuration().AsDuration() != 91*time.Minute || !head.GetPaused() {
			t.Errorf("playhead %v, want 1m30s into 1h31m, paused by the viewer", head)
		}
	})
}

func TestFollowingAPlayingDevicePublishesItsPositionEachIntervalAskedFor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{}
		d := r.device(t, 30*time.Second)
		published := func() int {
			d.mu.Lock()
			defer d.mu.Unlock()
			return len(r.heads)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		if err := d.Play(ctx, fromAMinuteIn); err != nil {
			t.Fatal(err)
		}
		d.FollowEvery(time.Second)
		go d.Follow(ctx)
		synctest.Wait()
		for second := 1; second <= 3; second++ {
			time.Sleep(time.Second)
			synctest.Wait()
			if got := published(); got != second {
				t.Fatalf("after %d seconds, published %d playheads, want %d", second, got, second)
			}
		}
		time.Sleep(500 * time.Millisecond)
		if _, _, ok := d.Position(ctx); !ok {
			t.Fatal("the health sampler could not read the position")
		}
		time.Sleep(500 * time.Millisecond)
		synctest.Wait()
		if got := published(); got != 4 {
			t.Fatalf("polled again less than a second after the health sampler: %d playheads", got)
		}
		time.Sleep(500 * time.Millisecond)
		synctest.Wait()
		if got := published(); got != 5 {
			t.Fatalf("one second after the health sampler, published %d playheads, want 5", got)
		}
	})
}

func TestFollowPollsOneIntervalAfterAnIndependentReading(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{}
		d := r.device(t, 30*time.Second)
		published := func() int {
			d.mu.Lock()
			defer d.mu.Unlock()
			return len(r.heads)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		if err := d.Play(ctx, fromAMinuteIn); err != nil {
			t.Fatal(err)
		}
		go d.Follow(ctx)
		synctest.Wait()
		time.Sleep(health.HeadEvery / 2)
		if _, _, ok := d.Position(ctx); !ok {
			t.Fatal("independent position reading failed")
		}
		time.Sleep(health.HeadEvery / 2)
		synctest.Wait()
		if got := published(); got != 1 {
			t.Fatalf("position reports before the interval elapsed = %d, want 1", got)
		}
		time.Sleep(health.HeadEvery / 2)
		synctest.Wait()
		if got := published(); got != 2 {
			t.Fatalf("position reports one interval after the independent reading = %d, want 2", got)
		}
	})
}

func TestAPlaylistTellsTheDeviceWhatItIsCutInto(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{}
		d := r.device(t, 0)
		if err := d.Play(t.Context(), playback.Request{URL: &url.URL{Scheme: "http", Host: "castor"}, Stream: playback.Playlist{Segments: media.MP4}}); err != nil {
			t.Fatal(err)
		}
		if got := r.plays[0].GetPlaylist().GetSegments(); got != mediav1.DeviceCommand_Play_Playlist_CONTAINER_MP4 {
			t.Errorf("segments = %v, want MP4", got)
		}
	})
}

func TestAStreamTellsTheDeviceWhetherItEndsAndHowLong(t *testing.T) {
	told := func(p *mediav1.DeviceCommand_Play) (live bool, length time.Duration) {
		live = p.GetSource().GetLive() != nil || p.GetProgressive().GetLive() != nil || p.GetPlaylist().GetLive() != nil
		length = cmp.Or(p.GetSource().GetDuration(), p.GetProgressive().GetRuntime().GetDuration(), p.GetPlaylist().GetDuration()).AsDuration()
		return live, length
	}
	for _, tt := range []struct {
		name   string
		stream playback.Stream
		live   bool
		length time.Duration
	}{
		{name: "a source of an hour", stream: playback.Source{Timeline: playback.Finite(time.Hour)}, length: time.Hour},
		{name: "a live source", stream: playback.Source{Timeline: playback.Live()}, live: true},
		{name: "a source that declared none", stream: playback.Source{}},
		{name: "a served stream of an hour", stream: playback.Served{Timeline: playback.Finite(time.Hour)}, length: time.Hour},
		{name: "a live served stream", stream: playback.Served{Timeline: playback.Live()}, live: true},
		{name: "a served stream that declared none", stream: playback.Served{}},
		{name: "a playlist of an hour", stream: playback.Playlist{Timeline: playback.Finite(time.Hour), Segments: media.MP4}, length: time.Hour},
		{name: "a live playlist", stream: playback.Playlist{Timeline: playback.Live(), Segments: media.MP4}, live: true},
		{name: "a playlist that declared none", stream: playback.Playlist{Segments: media.MP4}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := &remote{}
				d := r.device(t, 0)
				if err := d.Play(t.Context(), playback.Request{URL: &url.URL{Scheme: "http", Host: "castor"}, Stream: tt.stream}); err != nil {
					t.Fatal(err)
				}
				if live, length := told(r.plays[0]); live != tt.live || length != tt.length {
					t.Errorf("the device was told live=%v and length %v, want live=%v and length %v", live, length, tt.live, tt.length)
				}
			})
		})
	}
}

func TestTheViewerResumesADeviceItsOwnRemotePaused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{paused: true}
		d := r.device(t, 0)
		ctx := t.Context()
		_ = d.Play(ctx, fromAMinuteIn)
		d.Position(ctx)
		if err := d.Hold(ctx, Viewer, false); err != nil {
			t.Fatal(err)
		}
		_ = d.Hold(ctx, Viewer, true)
		_ = d.Hold(ctx, Viewer, true)
		if want := []string{"play", "resume", "pause"}; !slices.Equal(r.presses, want) {
			t.Errorf("the device was pressed %v, want %v: resumed though no holder paused it, and paused once however often asked", r.presses, want)
		}
		if head := r.heads[len(r.heads)-1]; !head.GetPaused() {
			t.Errorf("playhead %v, want paused", head)
		}
		r.paused = false
		_ = d.Hold(ctx, Viewer, false)
		if head := r.heads[len(r.heads)-1]; head.GetPaused() {
			t.Errorf("playhead %v after the viewer resumed, want playing", head)
		}
	})
}

func TestWhatTheDeviceSaidBeforeAPressOrAStreamIsDropped(t *testing.T) {
	for _, change := range []string{"press", "stream"} {
		synctest.Test(t, func(t *testing.T) {
			r := &remote{paused: true, late: make(chan struct{})}
			d := r.device(t, 30*time.Second)
			ctx := t.Context()
			_ = d.Play(ctx, fromAMinuteIn)
			asked := make(chan bool)
			go func() { _, _, ok := d.Position(ctx); asked <- ok }()
			synctest.Wait()
			if change == "press" {
				_ = d.Hold(ctx, Viewer, true)
				_ = d.Hold(ctx, Viewer, false)
			} else {
				_ = d.Play(ctx, fromAMinuteIn)
			}
			close(r.late)
			if <-asked || len(r.heads) != 0 {
				t.Errorf("after a %s, the paused answer asked before it was kept: %v", change, r.heads)
			}
			_ = d.Pause(ctx)
			if got := r.presses[len(r.presses)-1]; got != "pause" {
				t.Errorf("after a %s, castor's pause pressed %v, want it pressed though the stale answer said paused", change, r.presses)
			}
		})
	}
}

func TestCastorNeverResumesADeviceItsViewerPaused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{paused: true}
		d := r.device(t, 0)
		ctx := t.Context()
		_ = d.Play(ctx, fromAMinuteIn)
		d.Position(ctx)
		_ = d.Resume(ctx)
		_ = d.Pause(ctx)
		_ = d.Resume(ctx)
		if want := []string{"play"}; !slices.Equal(r.presses, want) {
			t.Errorf("the device was pressed %v, want %v: castor held nothing, so it resumes nothing", r.presses, want)
		}
	})
}

func TestWhatTheDeviceSaysOfAStreamItWasMovedOffIsDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{}
		d := r.device(t, 30*time.Second)
		ctx := t.Context()
		_ = d.Play(ctx, fromAMinuteIn)
		d.Reload(2 * time.Minute)
		if _, _, ok := d.Position(ctx); ok || len(r.heads) != 0 {
			t.Errorf("a position of the stream the viewer moved off was kept: %v", r.heads)
		}
		if err := d.Hold(ctx, Viewer, true); err != nil || !slices.Equal(r.presses, []string{"play"}) {
			t.Errorf("the viewer's pause between streams: %v, pressed %v; want it kept, pressing nothing", err, r.presses)
		}
	})
}

// The viewer pausing while castor prepares the stream from where they moved the cast, or while a renderer keeps
// Play waiting on a prompt, was told the device plays no stream; the press now waits for the stream to come.
func TestTheViewersLastPressBetweenStreamsHoldsTheNextOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{}
		d := r.device(t, 0)
		ctx := t.Context()
		_ = d.Play(ctx, fromAMinuteIn)
		d.Reload(2 * time.Minute)
		if err := d.Hold(ctx, Viewer, true); err != nil {
			t.Fatalf("the viewer's pause while the cast moves: %v", err)
		}
		if err := d.Play(ctx, fromAMinuteIn); err != nil {
			t.Fatal(err)
		}
		d.mu.Lock()
		state, holders := d.moves.State(), d.holders
		d.mu.Unlock()
		if want := []string{"play", "play", "pause"}; !slices.Equal(r.presses, want) || state != held || holders != Viewer {
			t.Fatalf("pressed %v, the device %s held by %b; want %v, held by the viewer", r.presses, state, holders, want)
		}
		d.Reload(2 * time.Minute)
		_ = d.Hold(ctx, Viewer, true)
		_ = d.Hold(ctx, Viewer, false)
		_ = d.Play(ctx, fromAMinuteIn)
		if want := []string{"play", "play", "pause", "play"}; !slices.Equal(r.presses, want) {
			t.Errorf("pressed %v, want %v: the viewer's last press was to play", r.presses, want)
		}
		if err := d.Hold(ctx, Castor, true); err != nil {
			t.Fatal(err)
		}
		d.Reload(2 * time.Minute)
		if err := d.Hold(ctx, Castor, true); !errors.Is(err, ErrNotPlaying) {
			t.Errorf("castor's own hold between streams = %v, want %v", err, ErrNotPlaying)
		}
	})
}

func TestTheViewersResumeOfARemotePauseWaitsForCastorsHold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{paused: true}
		d := r.device(t, 0)
		ctx := t.Context()
		_ = d.Play(ctx, fromAMinuteIn)
		d.Position(ctx)
		_ = d.Pause(ctx)
		_ = d.Hold(ctx, Viewer, false)
		if want := []string{"play"}; !slices.Equal(r.presses, want) {
			t.Errorf("the device was pressed %v, want %v: resumed while castor still held it", r.presses, want)
		}
		_ = d.Resume(ctx)
		if want := []string{"play", "resume"}; !slices.Equal(r.presses, want) {
			t.Errorf("the device was pressed %v, want %v once castor let go", r.presses, want)
		}
	})
}

func TestADeviceResumedFromItsOwnRemoteIsHeldByNoOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{paused: true}
		d := r.device(t, 0)
		ctx := t.Context()
		_ = d.Play(ctx, fromAMinuteIn)
		d.Position(ctx)
		r.paused = false
		d.Position(ctx)
		if head := r.heads[len(r.heads)-1]; head.GetPaused() {
			t.Errorf("playhead %v after the device's own remote resumed it, want playing", head)
		}
		_ = d.Pause(ctx)
		if want := []string{"play", "pause"}; !slices.Equal(r.presses, want) {
			t.Errorf("the device was pressed %v, want %v: castor's pause pressed once the remote let go", r.presses, want)
		}
	})
}

func TestCastorsHoldOverARemotePauseIsPressedOnceTheRemotePlaysOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{paused: true}
		d := r.device(t, 0)
		ctx := t.Context()
		_ = d.Play(ctx, fromAMinuteIn)
		d.Position(ctx)
		_ = d.Pause(ctx)
		r.paused = false
		d.Position(ctx)
		if want := []string{"play", "pause"}; !slices.Equal(r.presses, want) {
			t.Errorf("the device was pressed %v, want %v: castor still held it when its remote played on", r.presses, want)
		}
		if head := r.heads[len(r.heads)-1]; !head.GetPaused() {
			t.Errorf("playhead %v, want paused while castor holds it", head)
		}
		_ = d.Resume(ctx)
		if want := []string{"play", "pause", "resume"}; !slices.Equal(r.presses, want) {
			t.Errorf("the device was pressed %v, want %v once castor let go", r.presses, want)
		}
	})
}

func TestAPlaylistTellsTheDeviceWhenItListsItsOwnCaptions(t *testing.T) {
	for _, tt := range []struct {
		name     string
		playlist playback.Playlist
		want     bool
	}{
		{"a playlist that lists the generated captions", playback.Playlist{Segments: media.MP4, EmbeddedCaptions: true}, true},
		{"a playlist that lists none", playback.Playlist{Segments: media.MP4}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := &remote{}
				d := r.device(t, 0)
				if err := d.Play(t.Context(), playback.Request{URL: &url.URL{Scheme: "http", Host: "castor"}, Stream: tt.playlist}); err != nil {
					t.Fatal(err)
				}
				if got := r.plays[0].GetPlaylist().GetEmbeddedCaptions() != nil; got != tt.want {
					t.Errorf("the device was told its playlist lists captions = %v, want %v", got, tt.want)
				}
			})
		})
	}
}

// A device is held exactly while someone holds it, and a device with no stream is held by no one.
func TestTheDeviceIsHeldExactlyWhileSomeoneHoldsItAndNeverWithoutAStream(t *testing.T) {
	r := &remote{}
	d := r.device(t, time.Minute)
	if err := d.Hold(t.Context(), Castor, true); !errors.Is(err, ErrNotPlaying) {
		t.Fatalf("holding a device that took no stream = %v, want %v", err, ErrNotPlaying)
	}
	if err := d.Play(t.Context(), fromAMinuteIn); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		name    string
		do      func()
		state   deviceState
		holders Holder
	}{
		{"it plays what it was handed", func() {}, playing, 0},
		{"the viewer resumes an already playing device", func() { _ = d.Hold(t.Context(), Viewer, false) }, playing, 0},
		{"castor holds it", func() { _ = d.Hold(t.Context(), Castor, true) }, held, Castor},
		{"castor repeats its hold", func() { _ = d.Hold(t.Context(), Castor, true) }, held, Castor},
		{"the viewer holds it too", func() { _ = d.Hold(t.Context(), Viewer, true) }, held, Castor | Viewer},
		{"castor lets go while the viewer holds", func() { _ = d.Hold(t.Context(), Castor, false) }, held, Viewer},
		{"the viewer lets go", func() { _ = d.Hold(t.Context(), Viewer, false) }, playing, 0},
		{"castor holds it again", func() { _ = d.Hold(t.Context(), Castor, true) }, held, Castor},
		{"the viewer moves the cast off its stream", func() { d.Reload(2 * time.Minute) }, noStream, 0},
	} {
		step.do()
		d.mu.Lock()
		state, holders := d.moves.State(), d.holders
		d.mu.Unlock()
		if state != step.state || holders != step.holders || (holders != 0) != (state == held) {
			t.Fatalf("after %q the device is %s held by %b, want %s held by %b", step.name, state, holders, step.state, step.holders)
		}
	}
	if err := d.Hold(t.Context(), Castor, true); !errors.Is(err, ErrNotPlaying) {
		t.Errorf("holding a device moved off its stream = %v, want %v", err, ErrNotPlaying)
	}
}

func TestTheDeviceSeeksWithinTheOriginalFileItPlaysAndNothingElse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{}
		d := r.device(t, 0)
		ctx := t.Context()
		if err := d.Seek(ctx, time.Hour); !errors.Is(err, ErrNotPlaying) {
			t.Fatalf("a seek before any stream = %v, want ErrNotPlaying", err)
		}
		_ = d.Play(ctx, fromAMinuteIn)
		if err := d.Seek(ctx, 31*time.Minute); err != nil {
			t.Fatal(err)
		}
		if head := r.heads[len(r.heads)-1]; head.GetPosition().AsDuration() != 31*time.Minute {
			t.Errorf("playhead %v, want 31m in the whole media", head)
		}
		// Before the file's start or past its end, the device has nothing to move to.
		for _, at := range []time.Duration{30 * time.Second, 92 * time.Minute} {
			if err := d.Seek(ctx, at); !errors.Is(err, ErrNotNative) {
				t.Errorf("a seek to %v = %v, want ErrNotNative", at, err)
			}
		}
		served := playback.Request{URL: fromAMinuteIn.URL, Stream: playback.Progressive(media.MPEGTS, playback.Finite(time.Hour), true)}
		_ = d.Play(ctx, served)
		if err := d.Seek(ctx, 10*time.Minute); !errors.Is(err, ErrNotNative) {
			t.Errorf("a seek in a stream castor makes = %v, want ErrNotNative", err)
		}
		if want := []string{"play", "seek 30m0s", "play"}; !slices.Equal(r.presses, want) {
			t.Errorf("the device was pressed %v, want %v: only the original file is sought by the device, from its own start", r.presses, want)
		}
	})
}

// A Samsung UE50RU7170 told of seeks in time moves within the stream castor makes, by asking castor for it from there.
// One that takes the seek and asks for nothing, or refuses it, has castor prepare the stream instead.
func TestTheDeviceSeeksWithinTheStreamCastorMakesByAskingForItFromThere(t *testing.T) {
	for name, c := range map[string]struct {
		asks, refuses, slow bool
		want                error
	}{
		"it asks for the stream there":                 {asks: true},
		"it asks, and answers once castor has made it": {asks: true, slow: true},
		"it answers and asks for nothing":              {want: errNotAsked},
		"it refuses":                                   {refuses: true, want: errors.New("UPnPError 701")},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				asked := make(chan struct{}, 1)
				r := &remote{refuseSeek: c.refuses}
				d := r.device(t, 0)
				r.sought = func() {
					if c.asks {
						asked <- struct{}{}
					}
					if c.slow {
						time.Sleep(2 * servedSeekWait)
					}
				}
				ctx := t.Context()
				stream := playback.Progressive(media.MPEGTS, playback.Finite(time.Hour), true)
				_ = d.Play(ctx, playback.Request{URL: fromAMinuteIn.URL, Stream: stream, Begins: time.Minute, Asked: asked})
				// What the device asked for before the seek says nothing of it.
				asked <- struct{}{}
				began := time.Now()
				err := d.Seek(ctx, 31*time.Minute)
				if (err == nil) != (c.want == nil) || c.want != nil && !errors.Is(err, c.want) && !strings.Contains(err.Error(), c.want.Error()) {
					t.Errorf("the seek = %v, want %v", err, c.want)
				}
				if took := time.Since(began); took > servedSeekWait+servedAskWait {
					t.Errorf("the viewer's seek took %v, want no more than %v", took, servedSeekWait+servedAskWait)
				}
				if want := []string{"play", "seek 30m0s"}; !slices.Equal(r.presses, want) {
					t.Errorf("the device was pressed %v, want %v", r.presses, want)
				}
				if head := r.heads[len(r.heads)-1]; head.GetPosition().AsDuration() != 31*time.Minute {
					t.Errorf("playhead %v, want 31m in the whole media", head)
				}
				if err := d.Seek(ctx, 30*time.Second); !errors.Is(err, ErrNotNative) {
					t.Errorf("a seek before where the stream begins = %v, want ErrNotNative", err)
				}
				time.Sleep(3 * servedSeekWait)
			})
		})
	}
}

// Cut while it plays, the stream castor makes had a Samsung show an error of the network until it was handed the next.
func TestADeviceThatAsksForItsStreamIsStoppedBeforeCastorTakesItAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for name, asked := range map[string]chan struct{}{"a device that asks": make(chan struct{}, 1), "any other": nil} {
			r := &remote{}
			d := r.device(t, 0)
			ctx := t.Context()
			_ = d.Play(ctx, playback.Request{URL: fromAMinuteIn.URL, Stream: playback.Progressive(media.MPEGTS, playback.Finite(time.Hour), true), Asked: asked})
			d.Leave(ctx, time.Minute)
			d.Leave(ctx, 2*time.Minute)
			want := []string{"play"}
			if asked != nil {
				want = append(want, "stop")
			}
			if !slices.Equal(r.presses, want) || d.Where() != 2*time.Minute {
				t.Errorf("%s was pressed %v and is at %v, want %v at 2m", name, r.presses, d.Where(), want)
			}
		}
	})
}

func TestPlayRejectsUnsupportedStreamBeforeCallingDevice(t *testing.T) {
	var d Device
	for _, s := range []playback.Stream{nil, (*playback.Served)(nil), &playback.Served{ContentType: media.MP4}} {
		if err := d.Play(t.Context(), playback.Request{URL: fromAMinuteIn.URL, Stream: s}); err == nil {
			t.Errorf("accepted stream %T", s)
		}
	}
}

func TestViewerCanPauseAgainAfterRemoteResume(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{}
		d := r.device(t, 30*time.Second)
		ctx := t.Context()
		if err := d.Play(ctx, fromAMinuteIn); err != nil {
			t.Fatal(err)
		}
		if err := d.Hold(ctx, Viewer, true); err != nil {
			t.Fatal(err)
		}
		if _, paused, ok := d.Position(ctx); !ok || !paused {
			t.Fatal("pause unconfirmed")
		}
		r.paused = false
		if _, paused, ok := d.Position(ctx); !ok || paused {
			t.Fatal("resume unconfirmed")
		}
		if r.heads[len(r.heads)-1].GetPaused() {
			t.Error("published a pause after the receiver resumed")
		}
		if err := d.Hold(ctx, Viewer, true); err != nil {
			t.Fatal(err)
		}
		if want := []string{"play", "pause", "pause"}; !slices.Equal(r.presses, want) {
			t.Errorf("presses %v, want %v", r.presses, want)
		}
	})
}

func TestLatePositionCannotRestoreAnOldPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		late := make(chan struct{})
		r := &remote{paused: true, late: late}
		d := r.device(t, 30*time.Second)
		ctx := t.Context()
		if err := d.Play(ctx, fromAMinuteIn); err != nil {
			t.Fatal(err)
		}
		first := make(chan bool, 1)
		go func() { _, _, ok := d.Position(ctx); first <- ok }()
		synctest.Wait()
		r.late = nil
		r.paused = false
		if _, paused, ok := d.Position(ctx); !ok || paused {
			t.Fatal("new position missing")
		}
		close(late)
		if <-first || len(r.heads) != 1 {
			t.Errorf("accepted a stale position, published %v", r.heads)
		}
	})
}

func TestBufferingHoldSurvivesARefusedPauseAfterRemoteResume(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &remote{paused: true}
		d := r.device(t, 0)
		ctx := t.Context()
		if err := d.Play(ctx, fromAMinuteIn); err != nil {
			t.Fatal(err)
		}
		d.Position(ctx)
		if err := d.Pause(ctx); err != nil {
			t.Fatal(err)
		}
		r.paused = false
		r.refusePause = true
		d.Position(ctx)
		r.refusePause = false
		if _, paused, ok := d.Position(ctx); !ok || !paused {
			t.Fatalf("buffering hold lost, presses %v", r.presses)
		}
		if err := d.Resume(ctx); err != nil {
			t.Fatal(err)
		}
		if want := []string{"play", "pause", "pause", "resume"}; !slices.Equal(r.presses, want) {
			t.Errorf("presses %v, want %v", r.presses, want)
		}
	})
}
