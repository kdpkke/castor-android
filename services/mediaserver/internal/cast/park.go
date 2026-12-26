package cast

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"google.golang.org/protobuf/types/known/durationpb"

	castorv1 "github.com/stupside/castor/gen/castor/v1"
	"github.com/stupside/castor/services/mediaserver/internal/cast/recovery"
	"github.com/stupside/castor/services/mediaserver/internal/lend"
	"github.com/stupside/castor/services/mediaserver/internal/media"
)

// hold sets or ends the viewer's pause. A device with no pause of its own, as a renderer that answers Pause with
// UPnP 401, is stopped where it plays instead, and its resume prepares the cast again from there, as a seek does.
func (c *cast) hold(ctx context.Context, held bool) error {
	if c.ctx.Err() != nil {
		return errEnded
	}
	c.steering.Lock()
	defer c.steering.Unlock()
	d := c.device.Load()
	if d == nil {
		return lend.ErrNotPlaying
	}
	if c.parked != nil {
		if held {
			return nil
		}
		at := *c.parked
		if err := c.move(ctx, recovery.Seek{At: at}); err != nil {
			return err
		}
		c.parked = nil
		slog.InfoContext(ctx, "the viewer resumed the cast castor stopped for their pause", "at", at)
		c.show(at, false)
		return nil
	}
	err := d.Hold(ctx, lend.Viewer, held)
	if !held || !errors.Is(err, media.ErrUnsupported) {
		return err
	}
	at := d.Where()
	slog.InfoContext(ctx, "the device has no pause of its own, so castor stops it and prepares the cast again from there once the viewer resumes", "at", at, "error", err)
	if err := c.move(ctx, recovery.Seek{At: at, Hold: true}); err != nil {
		return err
	}
	c.park(at)
	// Recovery took the move before the device stops, so it never reads the stop as the end of the stream.
	if err := d.Stop(ctx); err != nil {
		slog.WarnContext(ctx, "the device did not stop, so it plays what it fetched before it falls silent", "error", err)
	}
	return nil
}

// park keeps the viewer's pause at at, which the playhead shows.
func (c *cast) park(at time.Duration) {
	c.parked = &at
	c.show(at, true)
}

// show has the playhead of a device with no pause of its own at at, paused or not, until the device says where it
// plays: a cast resumed is prepared again from there meanwhile, which the playhead says.
func (c *cast) show(at time.Duration, paused bool) {
	now, _ := c.now.Load()
	head := &castorv1.Playhead{Position: durationpb.New(at), Paused: paused, Pauseless: true, Resuming: !paused}
	if length := now.status.GetCasting().GetPlayhead().GetDuration(); length != nil {
		head.Duration = length
	}
	c.heard(head)
}
