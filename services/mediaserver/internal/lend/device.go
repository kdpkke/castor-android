package lend

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	mediav1 "github.com/stupside/castor/gen/castor/media/v1"
	castorv1 "github.com/stupside/castor/gen/castor/v1"
	"github.com/stupside/castor/internal/machine"
	"github.com/stupside/castor/services/mediaserver/internal/cast/health"
	"github.com/stupside/castor/services/mediaserver/internal/cast/playback"
	"github.com/stupside/castor/services/mediaserver/internal/media"
	"github.com/stupside/castor/services/mediaserver/internal/wire"
	"google.golang.org/protobuf/types/known/durationpb"
)

// ErrNotPlaying refuses castor's own pause, or a seek, before the device took a stream.
var ErrNotPlaying = errors.New("the device plays no stream yet")

// ErrNotNative refuses a seek the device cannot make within the stream it plays, so castor prepares one from there.
var ErrNotNative = errors.New("the device cannot seek within the stream it plays")

// errNotAsked is a device that took a seek within the stream castor makes, and never asked castor for it there.
var errNotAsked = errors.New("the device took the seek and did not ask for the stream from there")

// Holder is who holds the device paused; it plays while no one does.
type Holder uint8

const (
	Castor Holder = 1 << iota
	// Viewer owns a user pause, whether requested through Castor or the remote.
	Viewer
)

// deviceState is what the lent device is doing, as the last stream handed and the last hold left it.
type deviceState uint8

const (
	// noStream is a device that took no stream yet, or was moved off the one it took.
	noStream deviceState = iota
	playing
	// held is a device paused by at least one holder.
	held
)

func (s deviceState) String() string {
	return [...]string{noStream: "no-stream", playing: "playing", held: "held"}[s]
}

type deviceEvent uint8

const (
	streamHanded deviceEvent = iota
	streamLeft
	holdBegun
	holdEnded
)

func (e deviceEvent) String() string {
	return [...]string{streamHanded: "stream-handed", streamLeft: "stream-left", holdBegun: "hold-begun", holdEnded: "hold-ended"}[e]
}

// lentDevice is the lifecycle of a lent device: held exactly while someone holds it, and never without a stream.
func lentDevice() *machine.Machine[deviceState, deviceEvent] {
	return machine.New("lent device", noStream, nil, []machine.Edge[deviceState, deviceEvent]{
		{On: streamHanded, From: []deviceState{noStream, playing, held}, To: playing},
		{On: streamLeft, From: []deviceState{playing, held}, To: noStream},
		{On: holdBegun, From: []deviceState{playing}, To: held},
		{On: holdEnded, From: []deviceState{held}, To: playing},
	}, nil)
}

// Device is the lent device as the engine sees it: its lender holds it for the whole cast and plays what it is asked.
type Device struct {
	line  *Line
	caps  media.Capabilities
	left  func()
	heard func(*castorv1.Playhead)
	// unpaused hears the viewer's pause, pressed while the device had no stream, that the device could not make
	// on the stream handed: it has no pause of its own, and the cast makes one another way.
	unpaused func()

	// mu is held across pause and resume presses, so the viewer's and castor's never interleave.
	mu sync.Mutex
	// moves is held exactly while holders is not empty; only handStream, leaveStream and hold change either.
	moves   *machine.Machine[deviceState, deviceEvent]
	holders Holder
	// Position calls overlap. A command invalidates all outstanding readings,
	// and a newer accepted reading invalidates earlier ones.
	requested, accepted uint64
	begins, runtime     time.Duration
	at                  time.Duration
	// original is a stream the device fetches as the source's own file, which it seeks itself (Android extension).
	original bool
	// asked hears the device ask for the stream castor makes from another position, nil for a device castor does not have
	// seek such a stream (Android extension).
	asked <-chan struct{}
	// askedAt is the last time anyone asked where the device plays, saidAt the last it answered.
	askedAt, saidAt time.Time
	// followEvery is how often Follow asks, health.HeadEvery when zero.
	followEvery time.Duration
	// pressed is the viewer's last pause or resume pressed while the device had no stream, as while castor prepares
	// one from where they moved the cast, or a renderer keeps Play waiting; the next stream handed takes it.
	pressed *bool
	// pauseless is a device that refused a pause as a control it does not have; no later pause is pressed.
	pauseless bool
}

var _ playback.Device = (*Device)(nil)

// NewDevice plays on the device at the end of line, telling heard where it plays in the whole media, and
// unpaused when the viewer's pause, held for the stream castor handed next, is one the device cannot make.
func NewDevice(line *Line, caps media.Capabilities, left func(), heard func(*castorv1.Playhead), unpaused func()) *Device {
	return &Device{line: line, caps: caps, left: left, heard: heard, unpaused: unpaused, moves: lentDevice()}
}

// Play points the device at a stream, which plays whatever pause came before.
func (d *Device) Play(ctx context.Context, p playback.Request) error {
	play, err := played(p)
	if err != nil {
		return err
	}

	err = d.done(ctx, &mediav1.DeviceCommand_Call{Operation: &mediav1.DeviceCommand_Call_Play{Play: play}})
	if errors.Is(err, ErrLenderLeft) {
		// No attempt reaches a device whose lender has left, so recovery tries none.
		d.left()
	}
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.handStream(ctx)
	d.accepted = d.requested
	d.begins, d.runtime, d.saidAt = p.Begins, p.Stream.Length(), time.Time{}
	_, d.original = p.Stream.(playback.Source)
	d.asked = p.Asked
	if pressed := d.pressed; pressed != nil {
		d.pressed = nil
		// The viewer's press is newer than the stream it waited for, so it holds the stream that came.
		if *pressed {
			err := d.done(ctx, press(true))
			slog.InfoContext(ctx, "the viewer's pause, pressed while the device had no stream, is pressed on the stream handed", "error", err)
			switch {
			case err == nil:
				d.accepted = d.requested
				d.hold(ctx, Viewer)
			case errors.Is(err, media.ErrUnsupported):
				d.pauseless = true
				// The cast's own pause moves the device off this stream, so it is made once Play has returned.
				go d.unpaused()
			}
		}
	}
	return nil
}

func played(p playback.Request) (*mediav1.DeviceCommand_Play, error) {
	play := &mediav1.DeviceCommand_Play{Url: p.URL.String()}
	for _, c := range p.Captions {
		play.Captions = append(play.Captions, wire.Caption(c, c.URL))
	}
	switch s := p.Stream.(type) {
	case playback.Source:
		source := &mediav1.DeviceCommand_Play_Source{
			Container: wire.Container[mediav1.Container](s.ContentType),
			Direct:    s.Direct,
		}
		if s.ResumeAt > 0 {
			source.ResumeAt = durationpb.New(s.ResumeAt)
		}
		switch {
		case s.IsLive():
			source.Length = &mediav1.DeviceCommand_Play_Source_Live{Live: &mediav1.DeviceCommand_Play_Live{}}
		case s.Length() > 0:
			source.Length = &mediav1.DeviceCommand_Play_Source_Duration{Duration: durationpb.New(s.Length())}
		}
		play.Stream = &mediav1.DeviceCommand_Play_Source_{Source: source}
	case playback.Served:
		served := &mediav1.DeviceCommand_Play_Progressive{
			Container: wire.Container[mediav1.DeviceCommand_Play_Progressive_Container](s.ContentType),
		}
		switch {
		case s.IsLive():
			served.Timeline = &mediav1.DeviceCommand_Play_Progressive_Live{Live: &mediav1.DeviceCommand_Play_Live{}}
		case s.Length() > 0:
			runtime := &mediav1.DeviceCommand_Play_Runtime{Duration: durationpb.New(s.Length()), Seek: mediav1.DeviceCommand_Play_Runtime_SEEK_START}
			if s.TimeSeek() {
				runtime.Seek = mediav1.DeviceCommand_Play_Runtime_SEEK_TIME
			}
			served.Timeline = &mediav1.DeviceCommand_Play_Progressive_Runtime{Runtime: runtime}
		}
		play.Stream = &mediav1.DeviceCommand_Play_Progressive_{Progressive: served}
	case playback.Playlist:
		playlist := &mediav1.DeviceCommand_Play_Playlist{
			Segments: wire.Container[mediav1.DeviceCommand_Play_Playlist_Container](s.Segments),
		}
		switch {
		case s.IsLive():
			playlist.Length = &mediav1.DeviceCommand_Play_Playlist_Live{Live: &mediav1.DeviceCommand_Play_Live{}}
		case s.Length() > 0:
			playlist.Length = &mediav1.DeviceCommand_Play_Playlist_Duration{Duration: durationpb.New(s.Length())}
		}
		if s.EmbeddedCaptions {
			playlist.EmbeddedCaptions = &mediav1.DeviceCommand_Play_EmbeddedCaptions{}
		}
		play.Stream = &mediav1.DeviceCommand_Play_Playlist_{Playlist: playlist}
	default:
		return nil, errors.New("unsupported playback stream")
	}
	return play, nil
}

// AwaitEnd waits for the device's end; once its lender has left, the cast's deliveries decide it.
func (d *Device) AwaitEnd(ctx context.Context) error {
	err := d.done(ctx, &mediav1.DeviceCommand_Call{Operation: &mediav1.DeviceCommand_Call_AwaitEnd{AwaitEnd: &mediav1.DeviceCommand_AwaitEnd{}}})
	if errors.Is(err, ErrLenderLeft) {
		<-ctx.Done()
		return ctx.Err()
	}
	return err
}

// Reload leaves the stream the device plays behind until the next Play, as when the viewer moved the cast to at.
func (d *Device) Reload(at time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.leaveStream()
	d.accepted = d.requested
	d.begins, d.at, d.saidAt = at, 0, time.Time{}
}

// Where is where in the whole media the device plays, or where it is moved to while castor prepares a stream from there.
func (d *Device) Where() time.Duration {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.saidAt.IsZero() {
		// A device that has not said where it plays in the stream it was handed is at that stream's start.
		return d.begins
	}
	at := d.at
	// The device said where it played up to a second ago, and has played on since unless someone holds it.
	if d.moves.Is(playing) {
		at += time.Since(d.saidAt)
		if d.runtime > 0 {
			at = min(at, d.runtime)
		}
	}
	return d.begins + at
}

// Stop ends the stream the device plays, as castor holds a device that has no pause of its own.
func (d *Device) Stop(ctx context.Context) error {
	return d.done(ctx, &mediav1.DeviceCommand_Call{Operation: &mediav1.DeviceCommand_Call_Stop{Stop: &mediav1.DeviceCommand_Stop{}}})
}

// handStream is a stream handed, which plays whatever pause came before.
func (d *Device) handStream(ctx context.Context) {
	d.holders = 0
	d.moves.Take(ctx, streamHanded)
}

// leaveStream is the device moved off its stream, which no one holds any longer.
func (d *Device) leaveStream() {
	d.holders = 0
	d.moves.Take(context.Background(), streamLeft)
}

// hold is who holds the device now, paused while anyone does.
func (d *Device) hold(ctx context.Context, holders Holder) {
	before := d.holders
	d.holders = holders
	switch {
	case before == 0 && holders != 0:
		d.moves.Take(ctx, holdBegun)
	case before != 0 && holders == 0:
		d.moves.Take(ctx, holdEnded)
	}
}

func (d *Device) streaming() bool { return !d.moves.Is(noStream) }

// Pause and Resume are castor's hold while its read gets ahead.
func (d *Device) Pause(ctx context.Context) error { return d.Hold(ctx, Castor, true) }

func (d *Device) Resume(ctx context.Context) error { return d.Hold(ctx, Castor, false) }

// errPauseless refuses a pause on a device that refused one before as a control it does not have.
var errPauseless = fmt.Errorf("%w: the device refused a pause before", media.ErrUnsupported)

// Hold sets or ends by's pause, pressing the device when that changes whether it should be paused.
func (d *Device) Hold(ctx context.Context, by Holder, held bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.streaming() {
		if by != Viewer {
			return ErrNotPlaying
		}
		if held && d.pauseless {
			return errPauseless
		}
		d.pressed = &held
		slog.InfoContext(ctx, "the viewer's press waits for the stream castor hands next", "pause", held)
		return nil
	}
	holders := d.holders &^ by
	if held {
		holders |= by
	}
	if pause := holders != 0; pause != (d.holders != 0) {
		if pause && d.pauseless {
			return errPauseless
		}
		if err := d.done(ctx, press(pause)); err != nil {
			d.pauseless = d.pauseless || pause && errors.Is(err, media.ErrUnsupported)
			return err
		}
		d.accepted = d.requested
	}
	d.hold(ctx, holders)
	d.publish()
	return nil
}

// press is the call that pauses the device, or resumes it.
func press(pause bool) *mediav1.DeviceCommand_Call {
	if pause {
		return &mediav1.DeviceCommand_Call{Operation: &mediav1.DeviceCommand_Call_Pause{Pause: &mediav1.DeviceCommand_Pause{}}}
	}
	return &mediav1.DeviceCommand_Call{Operation: &mediav1.DeviceCommand_Call_Resume{Resume: &mediav1.DeviceCommand_Resume{}}}
}

func (d *Device) Position(ctx context.Context) (at time.Duration, paused, ok bool) {
	d.mu.Lock()
	d.requested++
	request := d.requested
	d.askedAt = time.Now()
	d.mu.Unlock()
	a, err := d.line.Call(ctx, &mediav1.DeviceCommand_Call{Operation: &mediav1.DeviceCommand_Call_Position{Position: &mediav1.DeviceCommand_Position{}}})
	p := a.GetPosition()
	if err != nil || p == nil {
		return 0, false, false
	}
	at, paused = p.GetAt().AsDuration(), p.GetPaused()
	d.mu.Lock()
	defer d.mu.Unlock()
	if request <= d.accepted || !d.streaming() {
		return 0, false, false
	}
	d.accepted = request

	switch {
	case paused && d.holders == 0:
		d.hold(ctx, Viewer)
	case !paused && d.holders&Castor != 0:
		// The viewer resumed, but buffering still requires a pause. Keep
		// that hold on failure so the next observation can retry it.
		d.hold(ctx, Castor)
		if err := d.done(ctx, press(true)); err != nil {
			return 0, false, false
		}
		d.accepted = d.requested
		paused = true
	case !paused && d.holders == Viewer:
		d.hold(ctx, 0)
	}

	d.at, d.saidAt = at, time.Now()
	d.publish()
	return at, paused, true
}

// Seek has the device move to at within the original file it plays: prepared again from there, castor would
// read and remux it, and the file's own signaling, such as Dolby Vision, would not reach the device. A device told that
// it may ask for a stream castor makes from any position moves within that one too, as its own remote has it do.
func (d *Device) Seek(ctx context.Context, at time.Duration) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.streaming() {
		return ErrNotPlaying
	}
	within := at - d.begins
	if !d.original && d.asked == nil || within < 0 || d.runtime > 0 && within > d.runtime {
		return ErrNotNative
	}
	seek := &mediav1.DeviceCommand_Call{Operation: &mediav1.DeviceCommand_Call_Seek{Seek: &mediav1.DeviceCommand_Seek{Position: durationpb.New(within)}}}
	// The device may take many seconds, to load its file or while castor makes the stream from there; the viewer sees the
	// playhead there meanwhile.
	d.at, d.saidAt = within, time.Now()
	d.publish()
	if d.asked != nil {
		if err := d.seekServed(ctx, seek); err != nil {
			return err
		}
	} else if err := d.done(ctx, seek); err != nil {
		return err
	}
	// What the device said before it moved is no longer where it plays.
	d.accepted = d.requested
	d.at, d.saidAt = within, time.Now()
	d.publish()
	return nil
}

// How long a device is given to answer a seek within the stream castor makes, and then to ask for the stream there. The
// viewer's seek is answered within ten seconds even where the device does neither and is stopped (leaveWait).
const (
	servedSeekWait = 7 * time.Second
	servedAskWait  = time.Second
)

// seekServed has the device seek within the stream castor makes. Only its asking castor for the stream from there says it
// moved: a Samsung answers once the picture is back, however long castor takes to make the stream, and a renderer may take
// a seek it does nothing with.
func (d *Device) seekServed(ctx context.Context, seek *mediav1.DeviceCommand_Call) error {
	select {
	case <-d.asked:
	default:
	}
	answering, cancel := context.WithTimeout(ctx, servedSeekWait)
	defer cancel()
	err := d.done(answering, seek)
	wait := time.NewTimer(servedAskWait)
	defer wait.Stop()
	if err != nil {
		wait.Reset(0)
	}
	select {
	case <-d.asked:
		return nil
	default:
	}
	select {
	case <-d.asked:
		return nil
	case <-ctx.Done():
		return errors.Join(err, context.Cause(ctx))
	case <-wait.C:
		return cmp.Or(err, errNotAsked)
	}
}

// leaveWait bounds the Stop of a device moved off its stream.
const leaveWait = 2 * time.Second

// Leave moves the device off the stream it plays, as Reload does. A device that asks for the stream castor makes is stopped
// first: the stream cut while it plays, a Samsung shows its viewer an error of the network until it is handed the next.
func (d *Device) Leave(ctx context.Context, at time.Duration) {
	d.mu.Lock()
	stop := d.asked != nil && d.streaming()
	d.mu.Unlock()
	d.Reload(at)
	if !stop {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), leaveWait)
	defer cancel()
	if err := d.Stop(ctx); err != nil {
		slog.InfoContext(ctx, "the device did not stop before castor takes its stream away", "error", err)
	}
}

// FollowEvery has Follow ask where the device plays each interval rather than every health.HeadEvery, as an app that
// draws the position asks for it (Android extension). It is set before Follow runs.
func (d *Device) FollowEvery(interval time.Duration) { d.followEvery = interval }

// Follow keeps the position shown in playback controls current, independently of the health sampler.
func (d *Device) Follow(ctx context.Context) {
	interval := cmp.Or(d.followEvery, health.HeadEvery)
	timer := time.NewTimer(interval)
	defer timer.Stop()
	defer d.moves.End(context.WithoutCancel(ctx))
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		wait := interval
		d.mu.Lock()
		if d.streaming() {
			wait = time.Until(d.askedAt.Add(interval))
		}
		d.mu.Unlock()
		if wait > 0 {
			timer.Reset(wait)
			continue
		}
		timer.Reset(interval)

		asking, cancel := context.WithTimeout(ctx, health.HeadEvery)
		d.Position(asking)
		cancel()
	}
}

// publish tells heard where the device plays in the whole media, once it said.
func (d *Device) publish() {
	if !d.streaming() || d.saidAt.IsZero() {
		return
	}
	head := &castorv1.Playhead{Position: durationpb.New(d.begins + d.at), Paused: d.moves.Is(held), Pauseless: d.pauseless}
	if d.runtime > 0 {
		head.Duration = durationpb.New(d.begins + d.runtime)
	}
	d.heard(head)
}

func (d *Device) Capabilities() media.Capabilities { return d.caps }

func (d *Device) done(ctx context.Context, cmd *mediav1.DeviceCommand_Call) error {
	a, err := d.line.Call(ctx, cmd)
	if err != nil {
		return err
	}
	if e := a.GetError(); e != nil {
		return wire.FromDeviceError(e)
	}
	return nil
}
