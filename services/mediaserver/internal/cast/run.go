package cast

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/durationpb"

	castorv1 "github.com/stupside/castor/gen/castor/v1"
	"github.com/stupside/castor/internal/awake"
	"github.com/stupside/castor/internal/settings"
	"github.com/stupside/castor/services/mediaserver/internal/cast/recovery"
	"github.com/stupside/castor/services/mediaserver/internal/lend"
	"github.com/stupside/castor/services/mediaserver/internal/media"
	"github.com/stupside/castor/services/mediaserver/internal/wire"
)

// run finds the source's streams, readies them and casts them on d, then ends with how that went.
func (c *cast) run(d *lend.Device) {
	defer awake.Hold()()
	d.FollowEvery(time.Second)
	go d.Follow(c.ctx)
	c.end(eventEnd, outcome(c.ctx, c.play(d)))
}

func (c *cast) play(d *lend.Device) error {
	streams, err := c.source.streams()
	if err != nil {
		return err
	}
	c.fire(eventMeasure, func(next *view) { next.status.GetMeasuring().Streams = uint32(len(streams)) })
	ready, err := c.source.ready(c.ctx, c.caster, streams)
	if err != nil {
		return err
	}
	c.fire(eventRank, func(next *view) { next.status.GetMeasuring().Castable = new(uint32(len(ready))) })
	return c.caster.Play(c.ctx, d, c.publisher, ready, c.start, c, c.seeks)
}

// seek moves the cast to at in its media, refused while no attempt plays it. An original file the device fetches is
// sought by the device, as is a stream castor makes for one that asks for it by time; any other is prepared again from at.
func (c *cast) seek(ctx context.Context, at time.Duration) error {
	if c.ctx.Err() != nil {
		return errEnded
	}
	c.steering.Lock()
	defer c.steering.Unlock()
	if c.parked != nil {
		// A cast castor stopped for the viewer's pause stays stopped where they move it.
		if err := c.move(ctx, recovery.Seek{At: at, Hold: true}); err != nil {
			return err
		}
		c.park(at)
		return nil
	}
	refused := false
	if d := c.device.Load(); d != nil {
		// A device may take half a minute to seek, which the end of the cast does not wait for.
		seeking, cancel := context.WithCancel(ctx)
		defer cancel()
		defer context.AfterFunc(c.ctx, cancel)()
		err := d.Seek(seeking, at)
		switch {
		case err == nil:
			return nil
		case c.ctx.Err() != nil:
			return errEnded
		case ctx.Err() != nil:
			// No one waits for this seek any longer, and the device may yet make it.
			return context.Cause(ctx)
		}
		if refused = !errors.Is(err, lend.ErrNotNative) && !errors.Is(err, lend.ErrNotPlaying); refused {
			slog.InfoContext(ctx, "the device did not seek within its stream, so castor prepares one from there", "at", at, "error", err)
		}
	}
	if err := c.move(ctx, recovery.Seek{At: at, Refused: refused}); err != nil {
		return err
	}
	c.moving(at)
	return nil
}

// moving has the playhead at at while castor prepares the cast again from there: the device says nothing of that
// stream until it is handed it, and what it said of the stream it left is not where the cast plays. A resumed cast
// moved before its device plays is still being resumed.
func (c *cast) moving(at time.Duration) {
	now, _ := c.now.Load()
	was := now.status.GetCasting().GetPlayhead()
	head := &castorv1.Playhead{Position: durationpb.New(at), Duration: was.GetDuration(), Pauseless: was.GetPauseless(), Resuming: was.GetResuming()}
	c.heard(head)
}

// move has recovery prepare the cast again from where s asks, and, held, start it only once a move that is not held comes.
func (c *cast) move(ctx context.Context, s recovery.Seek) error {
	accepted := make(chan error, 1)
	s.Accepted, s.Leaving = accepted, func() { c.device.Load().Leave(ctx, s.At) }
	if s.Hold {
		// The pause that parks the cast stops the device itself (park.go).
		s.Leaving = func() { c.device.Load().Reload(s.At) }
	}
	select {
	// Recovery leaves the device before it starts the next attempt, so that attempt's Play always comes after.
	case c.seeks <- s:
	default:
		if c.ctx.Err() != nil {
			return errEnded
		}
		return lend.ErrNotPlaying
	}
	return <-accepted
}

// outcome preserves failures discovered while joining a canceled cast.
func outcome(ctx context.Context, err error) error {
	cause := context.Cause(ctx)
	if cause == nil {
		return err
	}
	if errors.Is(cause, context.Canceled) {
		cause = errStopped
	}
	if err == nil || err == context.Canceled {
		return cause
	}
	if errors.Is(err, cause) {
		return err
	}
	return errors.Join(cause, err)
}

// Attempting shows the cast on its try-th attempt.
func (c *cast) Attempting(try int) {
	c.fire(eventAttempt, func(next *view) {
		if next.status.GetCasting() == nil {
			measured := next.status.GetMeasuring()
			next.status.State = &castorv1.CastStatus_Casting{Casting: &castorv1.CastingStatus{
				Streams: measured.GetStreams(), Castable: measured.GetCastable(),
			}}
		}
		next.status.GetCasting().Attempt = uint32(try)
	})
}

// Revising shows the action the cast is revising its attempt with, and why.
func (c *cast) Revising(action recovery.Action, why string) {
	c.fire(eventRevise, func(next *view) {
		if action == recovery.OptimizeLive {
			next.status.GetCasting().OptimizedLive = true
		}
		next.status.GetCasting().Revision = &castorv1.Revision{Action: recoveryAction(action), Why: why}
	})
}

// Delivering shows how much of the source the playing attempt handed the device.
func (c *cast) Delivering(d media.Delivery) {
	c.fire(eventDeliver, func(next *view) { next.status.GetCasting().Handover = wire.Handover(d) })
}

// recoveryAction translates the engine's actions at the contract edge: switch-candidate is RECOVERY_ACTION_SWITCH_CANDIDATE.
func recoveryAction(action recovery.Action) castorv1.RecoveryAction {
	kind, ok := settings.ParseEnum[castorv1.RecoveryAction](strings.ReplaceAll(string(action), "-", "_"))
	if !ok {
		panic(fmt.Sprintf("unknown recovery action %q", action))
	}
	return kind
}
