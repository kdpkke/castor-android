package inspection

import (
	"context"
	"log/slog"

	"github.com/stupside/castor/services/mediaserver/internal/media"
)

// AtResolution is what resolution measured of program, where that holds for reading it now (Android extension): one
// file, opened as resolution opened it, which a slow origin would take as long to answer again. A playlist was measured
// through resolution's own copy of it, and a live edge has moved on since, so those are measured where they are read.
func AtResolution(ctx context.Context, subject string, program media.Program) (Facts, bool) {
	if len(program.Inputs) != 1 {
		return Facts{}, false
	}
	if fetching := program.Inputs[0].Fetching(); fetching.Segmented || fetching.Live {
		return Facts{}, false
	}
	info, ok := program.Measurement()
	if !ok {
		return Facts{}, false
	}
	slog.InfoContext(ctx, "measured at resolution, not opened again", "subject", subject)
	return Facts{Probe: info, Complete: true}, true
}
