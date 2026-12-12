package execute

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/stupside/castor/services/mediaserver/internal/cast/encoding"
	"github.com/stupside/castor/services/mediaserver/internal/cast/output"
	"github.com/stupside/castor/services/mediaserver/internal/cast/output/storage"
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
	made *production
	// run holds what the last move started, released once another takes its place; nil before any move.
	run   *releases
	moves int
}

var _ producer = (*movable)(nil)

// moveLead is how much media past where the viewer moved the cast the read must hold to make the stream from there:
// with less, the device would wait on the read as on a new one.
const moveLead = 2 * time.Second

var errNotHeld = errors.New("the read does not hold where the viewer moved the cast")

// unit is the encoder that makes the delivery now.
func (m *movable) unit() *production {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.made
}

// Done is closed once the encoder that makes the delivery now has ended; a move replaces it, so a watcher asks again.
func (m *movable) Done() <-chan struct{}    { return m.unit().Done() }
func (m *movable) Err() error               { return m.unit().Err() }
func (m *movable) Evidence() []string       { return m.unit().Evidence() }
func (m *movable) Fed() bool                { return m.unit().Fed() }
func (m *movable) onHardware() bool         { return m.unit().onHardware() }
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
	run := &releases{ctx: m.s.releases.ctx}
	out, err := storage.NewSpool(path)
	if err != nil {
		return 0, fmt.Errorf("opening the spool a moved stream is made in: %w", err)
	}
	run.push(out.Close)
	in, err := splice.Open(m.s.ctx, m.reader.spool, cut.Offset, cut.Tables, nil)
	if err != nil {
		return 0, errors.Join(err, run.release())
	}
	proc, err := m.s.startEncoder(m.opts, in, nil, m.dir)
	if err != nil {
		_ = in.Close()
		return 0, errors.Join(err, run.release())
	}
	write := func(ctx context.Context, from io.Reader) error {
		_, err := io.Copy(out, from)
		err = teardown.Failures(ctx, err)
		// A stopped write is truncated: a killed encoder ends its copy as cleanly as a finished one.
		out.CloseWrite(cmp.Or(err, ctx.Err()))
		return err
	}
	made := startProduction(m.s.ctx, proc, in, onHardware(m.opts.Video), write)
	run.worker(made.stop, func() error {
		<-made.Done()
		return made.Err()
	})
	if err := ctx.Err(); err != nil {
		return 0, errors.Join(err, run.release())
	}
	// The stream moves on before what it leaves stops, so no client takes that end for the stream's.
	m.stream.Restart(began, out)
	m.mu.Lock()
	left, leftRun := m.made, m.run
	m.made, m.run = made, run
	m.mu.Unlock()
	left.stop()
	if leftRun != nil {
		// Released now, so the encoder it left does not outlive it, and joined with the attempt, which hears how that went.
		released := make(chan error, 1)
		go func() { released <- leftRun.release() }()
		m.s.releases.worker(nil, func() error { return <-released })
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

// take answers the viewer's seek: one within what the read of a playing delivery holds is made by this attempt, after
// the move under way where there is one, which a later seek replaces. A pause there, while no move is under way, hands
// the device nothing: the attempt keeps its read for the seek that resumes the cast.
func (c *coordinator) take(m move) {
	d := c.presentation.delivery
	playing := c.machine.Is(playingBack) || c.machine.Is(draining)
	if !playing || d == nil || d.moves == nil || len(c.presentation.captions) > 0 || m.hold && c.moving != nil {
		m.taken <- false
		return
	}
	if _, _, ok := d.moves.within(m.at - c.presentation.reached.began); !ok {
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
	if c.moving != nil {
		c.queued = &m
		return
	}
	c.startMove(m)
}

// startMove calls off what watches the stream the device plays, which the move replaces, then makes that stream again
// from where the viewer moved the cast and hands it to the device.
func (c *coordinator) startMove(m move) {
	d := c.presentation.delivery
	c.unwatch()
	c.handed++
	ready, handed, at := *c.ready, c.handed, m.at-c.presentation.reached.began
	c.moving = c.launch(deliveryMoved, func() error {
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
	c.unmade()
	c.unawait()
	if c.stopHealth != nil {
		c.stopHealth()
		c.stopHealth = nil
	}
	if c.stopDrain != nil {
		c.stopDrain()
		c.stopDrain = nil
	}
}

// moved watches the stream the device was handed again, unless the viewer moved the cast meanwhile.
func (c *coordinator) moved() {
	c.moving, c.shift = nil, c.shifting
	if q := c.queued; q != nil {
		c.queued = nil
		// The device took the stream of the move before, which this one moves it off again.
		q.leaving()
		c.startMove(*q)
		return
	}
	d := c.presentation.delivery
	c.watchProduction()
	c.awaitEnd()
	c.settle(d)
	c.watchHealth(d)
}

// shifted is a device's playhead counted from the attempt's start, for a device handed a stream that begins by into it.
type shifted struct {
	Device
	by time.Duration
}

func (s shifted) Position(ctx context.Context) (time.Duration, bool, bool) {
	at, held, ok := s.Device.Position(ctx)
	if ok {
		at += s.by
	}
	return at, held, ok
}
