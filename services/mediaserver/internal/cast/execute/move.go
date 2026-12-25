package execute

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/stupside/castor/services/mediaserver/internal/cast/encoding"
	"github.com/stupside/castor/services/mediaserver/internal/cast/execute/attempt"
	"github.com/stupside/castor/services/mediaserver/internal/cast/execute/production"
	"github.com/stupside/castor/services/mediaserver/internal/cast/output"
	"github.com/stupside/castor/services/mediaserver/internal/cast/output/storage"
	"github.com/stupside/castor/services/mediaserver/internal/cast/playback"
	"github.com/stupside/castor/services/mediaserver/internal/cast/recovery"
	"github.com/stupside/castor/services/mediaserver/internal/cast/splice"
	"github.com/stupside/castor/services/mediaserver/internal/cast/teardown"
	"github.com/stupside/castor/services/mediaserver/internal/media"
)

// Android extension: the viewer's seek within what the attempt read, made without another attempt.

// movable is a delivery one encoder makes over the read's buffer, which a move makes again from elsewhere in that
// buffer for a device the viewer moved there: the source is not read again, and its read goes on.
type movable struct {
	s      *preparation
	opts   encoding.EncodeOptions
	dir    string
	stream output.Seekable
	reader *pull

	// mu guards what follows; only the coordinator's move operation, one at a time, changes it.
	mu   sync.Mutex
	made *production.Stream
	// run holds what the last move started, released once another takes its place; nil before any move.
	run   *teardown.Scope
	moves int
}

var _ producer = (*movable)(nil)

// newMovable is the delivery made now, whose last move is released with the attempt.
func newMovable(s *preparation, opts encoding.EncodeOptions, dir string, stream output.Seekable, reader *pull, made *production.Stream) *movable {
	m := &movable{s: s, opts: opts, dir: dir, stream: stream, reader: reader, made: made}
	s.scope.Push(func() error {
		m.mu.Lock()
		run := m.run
		m.mu.Unlock()
		if run == nil {
			return nil
		}
		return run.Release()
	})
	return m
}

// moveLead is how much media past where the viewer moved the cast the read must hold to make the stream from there:
// with less, the device would wait on the read as on a new one.
const moveLead = 2 * time.Second

var errNotHeld = errors.New("the read does not hold where the viewer moved the cast")

// unit is the encoder that makes the delivery now.
func (m *movable) unit() *production.Stream {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.made
}

// Done is closed once the encoder that makes the delivery now has ended; a move replaces it, so a watcher asks again.
func (m *movable) Done() <-chan struct{}    { return m.unit().Done() }
func (m *movable) Err() error               { return m.unit().Err() }
func (m *movable) Evidence() []string       { return m.unit().Evidence() }
func (m *movable) Fed() bool                { return m.unit().Fed() }
func (m *movable) HardwareEncoder() string  { return m.unit().HardwareEncoder() }
func (m *movable) Progress() media.Progress { return m.unit().Progress() }

// within is the cut a stream made from at, a position in the attempt's program, starts at, and where in the program
// that cut is; false where the read does not hold at with moveLead past it, or past it to the end of a read done.
func (m *movable) within(at time.Duration) (splice.Cut, time.Duration, bool) {
	index := m.reader.index
	origin, ok := index.First()
	if !ok || at < 0 {
		return splice.Cut{}, 0, false
	}
	held := index.Extent()
	if at+moveLead > held && !(m.read() && at < held) {
		return splice.Cut{}, 0, false
	}
	cut, ok := index.Before(origin + at)
	if !ok {
		return splice.Cut{}, 0, false
	}
	return cut, cut.PTS - origin, true
}

// read is a read that reached its end, so all it will hold it holds.
func (m *movable) read() bool {
	select {
	case <-m.reader.Done():
		return m.reader.Err() == nil
	default:
		return false
	}
}

// move makes the delivery again from at, a position in the attempt's program, and serves that stream to every
// request from now on; it returns where in the program the stream begins.
func (m *movable) move(ctx context.Context, at time.Duration) (time.Duration, error) {
	cut, began, ok := m.within(at)
	if !ok {
		return 0, errNotHeld
	}
	m.mu.Lock()
	m.moves++
	path := filepath.Join(m.dir, fmt.Sprintf("moved-%d%s", m.moves, m.opts.Format.Extension))
	m.mu.Unlock()
	run := teardown.NewScope(m.s.ctx)
	out, err := storage.NewSpool(path)
	if err != nil {
		return 0, fmt.Errorf("opening the spool a moved stream is made in: %w", err)
	}
	run.Push(out.Close)
	in, err := splice.Open(m.s.ctx, m.reader.spool, cut.Offset, cut.Tables, nil)
	if err != nil {
		return 0, errors.Join(err, run.Release())
	}
	proc, err := production.Encoder{Path: m.s.FFmpegPath, Dir: m.dir}.Start(m.s.ctx, m.opts, in, nil)
	if err != nil {
		_ = in.Close()
		return 0, errors.Join(err, run.Release())
	}
	write := func(ctx context.Context, from io.Reader) error {
		_, err := io.Copy(out, from)
		err = teardown.Failures(ctx, err)
		// A stopped write is truncated: a killed encoder ends its copy as cleanly as a finished one.
		out.CloseWrite(cmp.Or(err, ctx.Err()))
		return err
	}
	made := production.Package(m.s.ctx, proc, in, production.HardwareEncoder(m.opts.Video), write)
	run.Worker(made.Stop, made.Wait)
	if err := ctx.Err(); err != nil {
		return 0, errors.Join(err, run.Release())
	}
	// The stream moves on before what it leaves stops, so no client takes that end for the stream's.
	m.stream.Restart(began, out)
	m.mu.Lock()
	left, leftRun := m.made, m.run
	m.made, m.run = made, run
	m.mu.Unlock()
	left.Stop()
	if leftRun != nil {
		// Released now, so the encoder it left does not outlive it; the attempt hears how that went.
		m.s.scope.Retire(leftRun)
	}
	slog.InfoContext(ctx, "the stream is made again from what the read holds, where the viewer moved the cast", "asked", at, "at", began.Round(time.Millisecond))
	return began, nil
}

// move is the viewer's seek offered to the attempt, which taken says it makes.
type move struct {
	at      time.Duration
	hold    bool
	leaving func()
	taken   chan<- bool
}

// moving is the coordinator's account of the viewer's seeks within what the attempt read.
type moving struct {
	// movers hears the attempt's mover, nil where recovery takes none; moves takes the viewer's seeks the mover offers
	// until looped is closed, once the loop has ended.
	movers chan<- recovery.Mover
	moves  chan move
	looped chan struct{}
	// unawait calls off the wait for the device's end of the stream it was handed last.
	unawait context.CancelCauseFunc
	// under is the move under way, nil for none, and queued the latest seek taken while it was.
	under  *operation
	queued *move
	// handed counts the streams the device was handed again by a move; shift is where in the attempt's program the
	// stream the device plays begins, and shifting that of the move under way.
	handed          int
	shift, shifting time.Duration
}

func newMoving(a recovery.Attempt) moving {
	return moving{movers: a.Movers, moves: make(chan move), looped: make(chan struct{})}
}

// offerMover hands recovery the attempt's mover, which takes no seek until the attempt plays a delivery it can make
// again, and none once the attempt ends.
func (c *coordinator) offerMover() {
	if c.movers == nil {
		return
	}
	go func() {
		select {
		case c.movers <- c.mover:
		case <-c.ctx.Done():
		}
	}()
}

// mover is the attempt's recovery.Mover: it hands the loop the viewer's seek, and takes none once the loop ended.
func (c *coordinator) mover(at time.Duration, hold bool, leaving func()) bool {
	taken := make(chan bool, 1)
	select {
	case c.moves <- move{at: at, hold: hold, leaving: leaving, taken: taken}:
		return <-taken
	case <-c.looped:
		return false
	}
}

// awaitEnd waits for the device's end of the stream it was handed last, which a move calls off to hand it another.
func (c *coordinator) awaitEnd() {
	awaiting, stop := context.WithCancelCause(c.ctx)
	c.unawait = stop
	c.launchUntil(awaiting, attempt.PlaybackEnded, func() error { return c.device.AwaitEnd(awaiting) })
}

// head is the device as the watches ask it where it plays: one handed the stream from where the viewer moved the cast
// says where it plays in that stream.
func (c *coordinator) head() playback.Device {
	if c.shift == 0 {
		return c.device
	}
	return shifted{Device: c.device, by: c.shift}
}

// movedTo is what the device is handed for the stream made again began into the attempt's program: its URL tells it
// apart from the stream the device plays, which a renderer handed the same URL may keep playing.
func (p *readyPresentation) movedTo(began time.Duration, handed int) playback.Request {
	target := *p.target
	query := target.Query()
	query.Set("moved", strconv.Itoa(handed))
	target.RawQuery = query.Encode()
	stream := p.stream()
	if served, ok := stream.(playback.Served); ok && served.Length() > 0 {
		stream = playback.Progressive(served.ContentType, playback.Finite(served.Length()-began), served.TimeSeek())
	}
	return playback.Request{URL: &target, Captions: p.captions, Stream: stream, Begins: p.reached.began + began}
}

// take answers the viewer's seek: one within what the read of a playing delivery holds is made by this attempt, after
// the move under way where there is one, which a later seek replaces. A pause there, while no move is under way, hands
// the device nothing: the attempt keeps its read for the seek that resumes the cast.
func (c *coordinator) take(m move) {
	d := c.ready.local()
	playing := c.machine.Is(attempt.PlayingBack) || c.machine.Is(attempt.Draining)
	if !playing || d == nil || d.moves == nil || len(c.ready.captions) > 0 || m.hold && c.under != nil {
		m.taken <- false
		return
	}
	if _, _, ok := d.moves.within(m.at - c.ready.reached.began); !ok {
		m.taken <- false
		return
	}
	m.leaving()
	if m.hold {
		// Castor stops the device once the pause is taken; what watched it is called off first, so none hears that
		// stop as the end of the stream.
		c.unwatch()
		m.taken <- true
		return
	}
	m.taken <- true
	if c.under != nil {
		c.queued = &m
		return
	}
	c.startMove(m)
}

// startMove calls off what watches the stream the device plays, which the move replaces, then makes that stream again
// from where the viewer moved the cast and hands it to the device.
func (c *coordinator) startMove(m move) {
	d := c.ready.local()
	c.unwatch()
	c.handed++
	ready, handed, at := c.ready, c.handed, m.at-c.ready.reached.began
	c.under = c.launch(attempt.DeliveryMoved, func() error {
		began, err := d.moves.move(c.ctx, at)
		if err != nil {
			return err
		}
		c.shifting = began
		return hand(c.ctx, c.device, ready.movedTo(began, handed))
	})
}

// unwatch calls off what watches the stream the device plays, which a move replaces and a pause stops.
func (c *coordinator) unwatch() {
	c.unmade(errSuperseded)
	c.unawait(errSuperseded)
	if c.stopHealth != nil {
		c.stopHealth(errSuperseded)
		c.stopHealth = nil
	}
	if c.stopDrain != nil {
		c.stopDrain(errSuperseded)
		c.stopDrain = nil
	}
}

// moved watches the stream the device was handed again, unless the viewer moved the cast meanwhile.
func (c *coordinator) moved() {
	c.under, c.shift = nil, c.shifting
	c.operations = slices.DeleteFunc(c.operations, (*operation).finishedBeforeSeek)
	if q := c.queued; q != nil {
		c.queued = nil
		// The device took the stream of the move before, which this one moves it off again.
		q.leaving()
		c.startMove(*q)
		return
	}
	d := c.ready.local()
	c.watchProduction()
	c.awaitEnd()
	c.settle(d)
	c.watchHealth(d)
}

// shifted is a device's playhead counted from the attempt's start, for a device handed a stream that begins by into it.
type shifted struct {
	playback.Device
	by time.Duration
}

func (s shifted) Position(ctx context.Context) (time.Duration, bool, bool) {
	at, held, ok := s.Device.Position(ctx)
	if ok {
		at += s.by
	}
	return at, held, ok
}
