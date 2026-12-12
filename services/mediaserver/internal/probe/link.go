package probe

import (
	"context"
	"log/slog"
	"net/url"
	"time"

	"github.com/stupside/castor/services/mediaserver/internal/media"
)

// Link is a found stream as castor would read it: where, and the arguments its reader opens it with.
type Link struct {
	URL  *url.URL
	Args []string
}

// Link binds a found stream to this ffprobe, measured within timeout.
func (bin FFprobe) Link(l Link, timeout time.Duration) media.Prober {
	return linkProber{ffprobePath: string(bin), timeout: timeout, link: l}
}

type linkProber struct {
	ffprobePath string
	timeout     time.Duration
	link        Link
}

func (p linkProber) Probe(ctx context.Context) (media.ProbeInfo, media.Reach, error) {
	l := p.link
	slog.DebugContext(ctx, "running ffprobe", "host", l.URL.Host)
	began := time.Now()
	info, reach, err := pass{
		ffprobePath: p.ffprobePath,
		budget:      p.timeout,
		inputArgs:   l.Args,
		input:       l.URL.String(),
	}.run(ctx)
	// How long the origin took to answer: every later opening of a slow one costs as much again.
	slog.DebugContext(ctx, "ffprobe answered", "host", l.URL.Host, "took", time.Since(began).Round(time.Millisecond), "failed", err != nil)
	if err != nil {
		return media.ProbeInfo{}, reach, err
	}
	if info.ContentType == "" {
		slog.DebugContext(ctx, "unrecognised container; the source will be read rather than handed over",
			"host", l.URL.Host)
	}
	return info, reach, nil
}
