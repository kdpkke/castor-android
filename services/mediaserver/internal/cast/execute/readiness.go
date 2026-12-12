package execute

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/stupside/castor/services/mediaserver/internal/media"
)

// presentationReadiness records the evidence preparation acquired before a
// device may receive a URL. The two paths have different evidence: a source
// handoff is eligible for self-fetch, while a served output was validated.
type presentationReadiness uint8

const (
	sourceEligible presentationReadiness = iota + 1
	outputValidated
)

// readyPresentation is the only presentation the coordinator may hand to a
// device. Preparation can retain a partial presentation for cleanup and
// failure evidence without making it ready for playback.
type readyPresentation struct{ presentation }

func certifyPresentation(p presentation) (readyPresentation, error) {
	if p.target == nil || p.contentType == "" {
		return readyPresentation{}, fmt.Errorf("presentation has no playable target")
	}
	switch p.readiness {
	case sourceEligible:
		if !p.source || p.delivery != nil {
			return readyPresentation{}, fmt.Errorf("source handoff has inconsistent delivery")
		}
	case outputValidated:
		if p.source || p.delivery == nil {
			return readyPresentation{}, fmt.Errorf("validated output has inconsistent delivery")
		}
	default:
		return readyPresentation{}, fmt.Errorf("presentation has no readiness evidence")
	}
	return readyPresentation{presentation: p}, nil
}

func (p readyPresentation) play(ctx context.Context, device Device) error {
	return hand(ctx, device, Playback{URL: p.target, Captions: p.captions, Stream: p.stream(), Begins: p.reached.began})
}

// movedTo is what the device is handed for the stream made again began into the attempt's program: its URL tells it
// apart from the stream the device plays, which a renderer handed the same URL may keep playing.
func (p readyPresentation) movedTo(began time.Duration, handed int) Playback {
	target := *p.target
	query := target.Query()
	query.Set("moved", strconv.Itoa(handed))
	target.RawQuery = query.Encode()
	stream := p.stream()
	if served, ok := stream.(Served); ok && served.Runtime != nil {
		runtime := *served.Runtime
		runtime.Length -= began
		served.Runtime = &runtime
		stream = served
	}
	return Playback{URL: &target, Captions: p.captions, Stream: stream, Begins: p.reached.began + began}
}

// stream is how what the device is handed reaches it.
func (p presentation) stream() Stream {
	switch {
	case p.source:
		return Source{ContentType: p.contentType, Direct: p.direct, ResumeAt: p.resumeAt, Runtime: p.runtime, Live: p.live}
	case p.contentType == media.HLS:
		return Playlist{Runtime: p.runtime, Segments: p.segments, Live: p.live, EmbeddedCaptions: p.embeddedCaptions}
	}
	served := Served{ContentType: p.contentType, Live: p.live}
	if p.runtime > 0 {
		served.Runtime = &Runtime{Length: p.runtime, TimeSeek: p.delivery != nil && p.delivery.sought != nil}
	}
	return served
}
