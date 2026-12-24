package execute

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/stupside/castor/services/mediaserver/internal/cast/compose"
	"github.com/stupside/castor/services/mediaserver/internal/cast/encoding"
	"github.com/stupside/castor/services/mediaserver/internal/cast/health"
	"github.com/stupside/castor/services/mediaserver/internal/cast/output"
	"github.com/stupside/castor/services/mediaserver/internal/cast/output/forward"
	"github.com/stupside/castor/services/mediaserver/internal/cast/recovery"
	"github.com/stupside/castor/services/mediaserver/internal/media"
	"github.com/stupside/castor/services/mediaserver/internal/subtitle"
)

// preparation builds one presentation within the attempt's context and resource
// scope. It cannot command the device or transition the attempt state machine.
type preparation struct {
	Machinery
	Publisher      output.Publisher
	Timelines      Timelines
	Captions       *Captions
	MaxHeight      media.HeightCap
	PreserveSource bool
	MaxBitrate     media.Bitrate
	Resolver       recovery.SourceResolver
	capabilities   media.Capabilities
	ctx            context.Context
	attempt        recovery.Attempt
	releases       *releases
	failures       chan<- error
	subtitles      Subtitles
	// caption is the source caption fetched once, nil where none can be shown.
	caption *fetchedCaption
	// Published with the presentation and immutable while its handlers serve.
	publishedCaptions []media.Caption
	remuxSubtitles    []media.SubtitleTrack
	originalSubtitles bool
}

func newPreparation(ctx context.Context, c Cast, a recovery.Attempt, releases *releases, failures chan<- error) *preparation {
	p := &preparation{Machinery: c.Machinery, Publisher: c.Publisher, Timelines: c.Timelines,
		Captions: c.Captions, MaxHeight: c.MaxHeight, PreserveSource: c.PreserveSource && !a.OptimizedLive, MaxBitrate: c.MaxBitrate, Resolver: c.Resolver, ctx: ctx, attempt: a, releases: releases, failures: failures}
	if c.Device != nil {
		p.capabilities = c.Device.Capabilities()
	}
	if c.Transcription != nil {
		p.subtitles = c.Transcription(ctx, a.Rendition.AudioLanguage)
	}
	return p
}

// presentation is the result of preparation, handed to the coordinator only
// after preparation returns. Its resources remain in the attempt's ownership.
type presentation struct {
	captions    []media.Caption
	target      *url.URL
	contentType string
	segments    string
	// embeddedCaptions is a playlist that lists the generated captions itself.
	embeddedCaptions bool
	source           bool
	direct           bool
	resumeAt         time.Duration
	// runtime is what is left of the program from where the attempt begins, zero where the source declared none.
	runtime time.Duration
	// live is a program with no end, which has no runtime.
	live      bool
	readiness presentationReadiness
	delivery  *delivery
	feed      feed
	reached   ran
	// delivers is how much of the source the device is handed, once planned.
	delivers media.Delivery
}

// inspectedPresentation retains the selected reading and any validated local
// buffer. Only this result can be passed to output planning.
type inspectedPresentation struct {
	presentation
	kind compose.Kind
	work string
	burn burnRenderer
}

// plannedPresentation binds codec and delivery decisions to their input.
type plannedPresentation struct {
	inspectedPresentation
	options encodePlan
}

func (s *preparation) inspectPresentation() (p inspectedPresentation, err error) {
	if err := s.ctx.Err(); err != nil {
		return p, err
	}
	s.caption = s.fetchCaption()
	s.measureEmbeddedInput()
	p.kind = s.compose()
	if s.PreserveSource && s.transcribing() {
		return p, fmt.Errorf("%w: generated subtitles require conversion", media.ErrNativeIncompatible)
	}
	if err := s.ctx.Err(); err != nil {
		return p, err
	}
	p.runtime, p.live, p.reached.began = s.attempt.Runtime(), s.attempt.Live(), s.attempt.Program.Start
	if p.runtime == 0 && (s.originalSubtitles || len(s.remuxSubtitles) > 0) {
		probe, _ := s.attempt.Program.Measurement()
		p.runtime = max(0, probe.Duration-s.attempt.Program.Start)
	}
	if p.kind.DeviceFetches() {
		p.resumeAt, p.reached.began = p.reached.began, 0
		p.runtime += p.resumeAt
	}
	p.captions = s.shownCaptions(p.reached.began)
	s.publishedCaptions = p.captions
	switch p.kind {
	case compose.Handoff:
		primary, _ := s.attempt.Program.PrimaryInput()
		p.target, p.contentType, p.source = primary.URL, primary.ContentType, true
		p.direct = true
		return p, nil
	case compose.Forward, compose.Redirect:
		primary, _ := s.attempt.Program.PrimaryInput()
		target, err := s.publishSource(primary, p.kind)
		if err != nil {
			return p, err
		}
		p.target, p.contentType, p.source = target, primary.ContentType, true
		p.direct = p.kind == compose.Redirect
		return p, nil
	}
	work, program, err := s.prepare()
	if err != nil {
		return p, err
	}
	p.work = work
	p.feed = feed{program: program}
	if p.kind == compose.ReadOnce {
		buf, err := s.read(work, program)
		if err != nil {
			return p, err
		}
		p.reached.reached, p.reached.reader = health.Reading, buf.reader
		if err := gate(s.ctx, buf); err != nil {
			return p, err
		}
		ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
		err = encoding.ValidateTracks(ctx, s.Probes.File(buf.reader.spool.ProbePath()), buf.expected, buf.reader.Done())
		cancel()
		if err != nil {
			return p, fmt.Errorf("validating buffered read: %w", err)
		}
		p.feed = feed{buffered: buf}
		if _, native := s.nativeOutput(p.feed); buf.transcript != nil && !native {
			p.burn = subtitle.NewCueFile(work, buf.transcript.Cues())
		}
	}
	return p, nil
}

func (s *preparation) planPresentation(inspected inspectedPresentation) (plannedPresentation, error) {
	p := plannedPresentation{inspectedPresentation: inspected}
	if err := s.ctx.Err(); err != nil {
		return p, err
	}
	probe, _ := s.attempt.Program.Measurement()
	p.delivers = media.Delivery{Fidelity: media.FidelityOriginalFile, DolbyVision: probe.VideoDolbyVision != nil}
	if p.kind.Original() {
		p.readiness = sourceEligible
		return p, nil
	}
	opts, err := s.encode(p.feed, p.burn)
	if err != nil {
		return p, err
	}
	p.options = opts
	p.delivers.Fidelity = media.FidelityConverted
	if opts.KeepsTracks() {
		p.delivers.Fidelity = media.FidelityOriginalTracks
	}
	return p, nil
}

func (s *preparation) producePresentation(planned plannedPresentation) (presentation, error) {
	p := planned.presentation
	if err := s.ctx.Err(); err != nil {
		return p, err
	}
	d, err := s.produce(planned.work, p.feed, planned.options, planned.burn)
	if err != nil {
		return p, err
	}
	p.delivery = &d
	p.reached.reached = health.Opening
	if err := awaitArtifact(s.ctx, d); err != nil {
		return p, wedgedOn(err, d)
	}
	if err := s.validateOutput(d, planned.options, p.feed); err != nil {
		return p, err
	}
	p.target, p.contentType, p.segments = d.URL(), planned.options.Format.ContentType, planned.options.Format.Segments
	p.embeddedCaptions = planned.options.captioned
	p.readiness = outputValidated
	return p, nil
}

// prepare is the work directory and the program with its followed timelines, which a cast castor serves starts from.
func (s *preparation) prepare() (string, media.Program, error) {
	work, err := os.MkdirTemp("", "castor-")
	if err != nil {
		return "", media.Program{}, fmt.Errorf("creating work directory: %w", err)
	}
	s.releases.push(func() error { return os.RemoveAll(work) })
	program, unfollow, err := s.follow(s.attempt.Program)
	if err != nil {
		return "", media.Program{}, err
	}
	s.releases.push(unfollow)
	return work, program, nil
}

// compose is the kind of cast this attempt calls for.
func (s *preparation) compose() compose.Kind {
	shape := compose.Shape{
		Device:         s.playbackCapabilities(),
		Program:        s.attempt.Program,
		Delivery:       s.attempt.Delivery,
		Height:         s.attempt.SelfFetchHeight(),
		MaxHeight:      s.MaxHeight,
		MaxBitrate:     s.MaxBitrate,
		Rate:           s.attempt.SelfFetchRate(),
		PreserveSource: s.PreserveSource,
	}
	forwardReason := shape.OriginalForwardReason()
	kind := compose.For(shape)
	if (shape.Delivery == compose.DeliveryPreferDirect || shape.Delivery == compose.DeliveryRedirect) && shape.Program.Start > 0 && s.attempt.Runtime() > 0 {
		// The opted-in renderer can try the whole file and seek; if it refuses,
		// recovery prepares a phone-served stream at the original offset.
		shape.Program.Start = 0
		if whole := compose.For(shape); whole.DeviceFetches() {
			kind = whole
		}
	}
	primary, _ := s.attempt.Program.PrimaryInput()
	probe, _ := s.attempt.Program.Measurement()
	matching, text, subtitleReason := s.embedded(shape, probe)
	if len(matching) > 0 && !shape.Device.SelfFetch && primary.ContentType == media.MKV &&
		shape.Device.CanPlaySourceIn(media.MKV, probe) && !kind.Original() {
		// Prefer the untouched file when it fits the requested settings and can carry the subtitles.
		original := shape
		original.Program.Start = s.attempt.Program.Start
		original.PreserveSource = true
		if compose.For(original) == compose.Forward {
			kind, forwardReason = compose.Forward, "requested embedded subtitles kept in original"
		}
	}
	s.originalSubtitles = kind.Original() && len(matching) > 0 && !shape.Device.SelfFetch && primary.ContentType == media.MKV
	s.remuxSubtitles = nil
	if !kind.Original() && len(text) > 0 {
		kind, s.remuxSubtitles = compose.Remux, text
	}
	// Requested transcription needs a buffered PCM feed when there are no usable source subtitles.
	transcribing := s.transcribing()
	if transcribing {
		kind = compose.ReadOnce
	}
	slog.InfoContext(s.ctx, "cast composition", "composition", string(kind),
		"delivery", shape.Delivery, "native", shape.PreserveSource, "offset", s.attempt.Program.Start,
		"source_type", primary.ContentType, "inputs", len(s.attempt.Program.Inputs),
		"track_selection", s.attempt.Program.NeedsTrackSelection,
		"transcribing", transcribing, "original_forward", forwardReason)
	if kind.Original() {
		if len(matching) > 0 {
			slog.InfoContext(s.ctx, "embedded subtitles kept by delivering the original file", "requested_matches", len(matching))
		}
		s.logEmbedded(probe, nil, true, "")
	} else if len(s.remuxSubtitles) == 0 {
		s.logEmbedded(probe, nil, false, subtitleReason)
	}
	return kind
}

// publishSource keeps the file's local URL available for the lifetime of this attempt.
func (s *preparation) publishSource(in media.Input, kind compose.Kind) (*url.URL, error) {
	served := s.playbackCapabilities().Served(in.ContentType)
	name := forward.Name(in.ContentType)
	mux := http.NewServeMux()
	client := &http.Client{Transport: forward.Transport()}
	// The connections kept ready for the device's next range close with this attempt.
	s.releases.push(func() error {
		client.CloseIdleConnections()
		return nil
	})
	var handler http.Handler
	if kind == compose.Redirect {
		handler = forward.Redirect(client, in.URL, in.ContentType, served)
	} else {
		file := forward.Handler(client, in.URL, in.Headers, in.ContentType, served)
		if s.playbackCapabilities().IndexFirst(in.ContentType) {
			var moved bool
			var err error
			file, moved, err = forward.IndexFirst(s.ctx, client, in.URL, in.Headers, in.ContentType, served)
			slog.InfoContext(s.ctx, "the device is given an MP4 with its index first", "index_moved", moved, "error", err)
		}
		handler = withCaptionInfo(s.ctx, file, s.publishedCaptions)
	}
	mux.Handle("GET /"+name, handler)
	pub, err := s.Publisher.Publish(s.ctx, mux)
	if err != nil {
		return nil, fmt.Errorf("publishing the source: %w", err)
	}
	s.releases.push(pub.Close)
	return pub.URL(name), nil
}

// transcribing is a cast whose subtitles castor makes from the sound, since the source shows none.
func (s *preparation) transcribing() bool {
	return s.subtitles != nil && s.caption == nil && !s.originalSubtitles && len(s.remuxSubtitles) == 0
}

// follow points the inputs whose timelines castor keeps at castor's republished playlists, which unfollow gives back.
func (s *preparation) follow(program media.Program) (followed media.Program, unfollow func() error, err error) {
	followed, unfollow, err = s.Timelines.Republish(s.ctx, program)
	if err != nil {
		return media.Program{}, nil, &timelineUnreadable{err: err}
	}
	return followed, unfollow, nil
}

// timelineUnreadable is a source whose timeline castor must keep and could not read.
type timelineUnreadable struct{ err error }

func (e *timelineUnreadable) Error() string {
	return "following the source's timeline: " + e.err.Error()
}
func (e *timelineUnreadable) Unwrap() error { return e.err }
