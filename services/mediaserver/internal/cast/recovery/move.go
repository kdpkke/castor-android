package recovery

import (
	"context"
	"log/slog"
)

// Android extension: a seek or a pause made within the attempt that plays, which keeps what it read.

// moves has the attempt that plays make s itself, through its mover, and says whether it did.
func (a Attempt) moves(ctx context.Context, mover Mover, s Seek) bool {
	if mover == nil {
		return false
	}
	if _, ok := a.at(s.At); !ok || !mover(s.At, s.Hold, s.Leaving) {
		return false
	}
	s.Accepted <- nil
	if s.Hold {
		slog.InfoContext(ctx, "the attempt that plays keeps what it read while the viewer's pause holds the cast", "at", s.At)
	} else {
		slog.InfoContext(ctx, "the attempt that plays moved the cast within what it read", "to", s.At)
	}
	return true
}
