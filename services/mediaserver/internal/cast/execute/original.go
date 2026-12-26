package execute

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/stupside/castor/services/mediaserver/internal/cast/compose"
	"github.com/stupside/castor/services/mediaserver/internal/cast/encoding"
	"github.com/stupside/castor/services/mediaserver/internal/cast/output"
	"github.com/stupside/castor/services/mediaserver/internal/cast/output/forward"
	"github.com/stupside/castor/services/mediaserver/internal/cast/output/progressive"
	"github.com/stupside/castor/services/mediaserver/internal/cast/playback"
	"github.com/stupside/castor/services/mediaserver/internal/media"
)

// Android extension: the source's own file or tracks played as they are, from its origin or through castor.

// composed is the kind of cast shape calls for, a device's own seek and the source's embedded subtitles considered.
func (s *preparation) composed(shape compose.Shape) compose.Kind {
	forwardReason := shape.OriginalForwardReason()
	kind := compose.For(shape)
	primary, _ := s.attempt.Program.PrimaryInput()
	probe, _ := s.attempt.Program.Measurement()
	start, length := s.attempt.Program.Start, s.attempt.Timeline().Length()
	if start > 0 && length > 0 {
		// A cast that begins further in, where the viewer moved it or changed its settings, is still the whole file to a
		// renderer that loads it and seeks: a stream made from there would leave its subtitles behind. If it refuses,
		// recovery prepares a phone-served stream at the original offset.
		shape.Program.Start = 0
		optedIn := shape.Delivery == compose.DeliveryPreferDirect || shape.Delivery == compose.DeliveryRedirect
		switch whole := compose.For(shape); {
		case optedIn && whole.DeviceFetches():
			kind = whole
		case whole == compose.Forward && !shape.Device.SelfFetch:
			kind, forwardReason = whole, "eligible, resumed by the device"
		}
	}
	matching, text, subtitleReason := s.embedded(shape, probe)
	if len(matching) > 0 && !shape.Device.SelfFetch && primary.ContentType == media.MKV &&
		shape.Device.CanPlaySourceIn(media.MKV, probe) && !kind.Original() {
		// Prefer the untouched file when it fits the requested settings and can carry the subtitles.
		original := shape
		original.Program.Start = start
		if length > 0 || probe.Duration > start {
			original.Program.Start = 0
		}
		original.PreserveSource = true
		if compose.For(original) == compose.Forward {
			kind, forwardReason = compose.Forward, "requested embedded subtitles kept in original"
		}
	}
	s.fetchesWhole = kind.Original()
	s.originalSubtitles = kind.Original() && len(matching) > 0 && !shape.Device.SelfFetch && primary.ContentType == media.MKV
	s.remuxSubtitles = nil
	if !kind.Original() && len(text) > 0 && !s.attempt.Unmoved {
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

// begins is where in the program what the device is handed starts: a device that plays the source's own file is handed
// it from its start, and seeks.
func (s *preparation) begins() time.Duration {
	if s.fetchesWhole {
		return 0
	}
	return s.attempt.Program.Start
}

// timeline is what is left to play: a file whose embedded subtitles are kept and whose source declared no length is as
// long as it was measured.
func (s *preparation) timeline() playback.Timeline {
	left := s.attempt.Timeline()
	if left.IsLive() || left.Length() > 0 || !s.originalSubtitles && len(s.remuxSubtitles) == 0 {
		return left
	}
	probe, _ := s.attempt.Program.Measurement()
	return playback.Finite(probe.Duration - s.attempt.Program.Start)
}

// original is where the device plays the source as it is, and how: from its origin, or through castor.
func (s *preparation) original(kind compose.Kind, captions []media.Caption) (*url.URL, route, error) {
	primary, ok := s.attempt.Program.PrimaryInput()
	if !ok {
		return nil, nil, fmt.Errorf("source handoff has no primary input")
	}
	source := handoff{Timeline: s.timeline(), ContentType: primary.ContentType, Direct: kind.DeviceFetches()}
	if start := s.attempt.Program.Start; s.fetchesWhole && start > 0 {
		// The device loads the whole source and seeks to where the attempt begins.
		source.ResumeAt = start
		source.Timeline = playback.Finite(source.Length() + start)
	}
	if kind == compose.Handoff {
		return primary.URL, source, nil
	}
	target, err := s.publishSource(primary, kind, captions, source.Length())
	return target, source, err
}

// publishSource keeps the file's local URL available for the lifetime of this attempt.
func (s *preparation) publishSource(in media.Input, kind compose.Kind, captions []media.Caption, length time.Duration) (*url.URL, error) {
	served := s.playbackCapabilities().Forwarded(in.ContentType)
	// The device may name the type its own way, as video/x-mkv for Matroska.
	contentType := cmp.Or(served["Content-Type"], in.ContentType)
	name := forward.Name(in.ContentType)
	mux := http.NewServeMux()
	client := &http.Client{Transport: forward.Transport()}
	// The connections kept ready for the device's next range close with this attempt.
	s.scope.Push(func() error {
		client.CloseIdleConnections()
		return nil
	})
	var handler http.Handler
	if kind == compose.Redirect {
		handler = forward.Redirect(client, in.URL, contentType, served)
	} else {
		file := forward.Handler(client, in.URL, in.Headers, contentType, served)
		if s.playbackCapabilities().IndexFirst(in.ContentType) {
			var moved bool
			var err error
			file, moved, err = forward.IndexFirst(s.ctx, client, in.URL, in.Headers, contentType, served)
			slog.InfoContext(s.ctx, "the device is given an MP4 with its index first", "index_moved", moved, "error", err)
		}
		handler = withMediaInfo(withCaptionInfo(s.ctx, file, captions), length)
	}
	mux.Handle("GET /"+name, handler)
	pub, err := s.Publisher.Publish(s.ctx, mux)
	if err != nil {
		return nil, fmt.Errorf("publishing the source: %w", err)
	}
	s.scope.Publication(pub.Close)
	return pub.URL(name), nil
}

// withCaptionInfo answers a renderer asking a forwarded source for the SRT published with it, as a stream castor makes
// answers it.
func withCaptionInfo(ctx context.Context, next http.Handler, published []media.Caption) http.Handler {
	var captionURL string
	for _, caption := range published {
		if caption.Format == media.CaptionSRT && caption.URL != nil {
			captionURL = caption.URL.String()
			break
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.Method == http.MethodHead || r.Method == http.MethodGet) && len(r.Header.Values("getCaptionInfo.sec")) > 0 {
			reason := "no SRT published"
			if captionURL != "" {
				w.Header().Set("CaptionInfo.sec", captionURL)
				reason = "SRT published"
			}
			slog.InfoContext(ctx, "stream caption info requested", "from", r.RemoteAddr, "method", r.Method,
				"sent", captionURL != "", "reason", reason)
		}
		next.ServeHTTP(w, r)
	})
}

// withMediaInfo answers a Samsung renderer asking a forwarded source how long it plays.
func withMediaInfo(next http.Handler, length time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		output.SetMediaInfo(w, r, length)
		next.ServeHTTP(w, r)
	})
}

// delivers is how much of the source the device is handed: its own file, or what opts makes of it.
func (s *preparation) delivers(opts *encodePlan) media.Delivery {
	probe, _ := s.attempt.Program.Measurement()
	d := media.Delivery{Fidelity: media.FidelityOriginalFile, DolbyVision: probe.VideoDolbyVision != nil}
	switch {
	case opts == nil:
	case opts.KeepsTracks():
		d.Fidelity = media.FidelityOriginalTracks
	default:
		d.Fidelity = media.FidelityConverted
	}
	return d
}

// selections is what the installed adapters offer f. A program played as it is keeps every fragment made of it, so the
// viewer can go back in it, and one whose text tracks are kept is offered in Matroska first.
func (s *preparation) selections(f feed, captions *output.Captions) []output.Selection {
	caps := s.playbackCapabilities()
	var runtime time.Duration
	if s.PreserveSource && caps.NativePlaybackTrial && !f.live() {
		runtime = s.attempt.Timeline().Length()
	}
	segmentedFirst := f.live() || runtime > 0
	selections := s.Outputs.Finite(runtime).Selections(caps, captions, segmentedFirst)
	if len(s.remuxSubtitles) == 0 || f.buffered != nil {
		return selections
	}
	mkv := caps
	mkv.Formats = slices.DeleteFunc(slices.Clone(caps.Formats), func(format media.FormatSupport) bool {
		return format.Transport != media.TransportMKV
	})
	return append(output.Factory{progressive.Adapter{Matroska: true}}.Selections(mkv, nil, segmentedFirst), selections...)
}

// validateOriginal checks that a delivery meant to keep the source's tracks does.
func (s *preparation) validateOriginal(ctx context.Context, path string, d delivery, opts encodePlan, expected media.TrackRequirements) error {
	_, videoEncoded := opts.Video.Encode()
	_, audioEncoded := opts.Audio.Encode()
	if videoEncoded || audioEncoded {
		return fmt.Errorf("%w: native playback cannot validate a re-encoded delivery", media.ErrNativeIncompatible)
	}
	return encoding.ValidateOriginalOutput(ctx, s.Probes.File(path), opts.Probe, expected, d.output.Done())
}

// shown is what a device is sent of the tracks a cast requires: a device that plays no picture, as a speaker, is sent none.
func shown(required media.TrackRequirements, device media.Capabilities) media.TrackRequirements {
	required.Video = required.Video && device.PlaysPicture()
	return required
}

// makesAgain is a speaker's stream, which one encoder makes over a read's whole buffer and can make again from elsewhere
// in it, where the viewer moves the cast, without reading the source again (move.go). A stream with a picture is not: no
// device that plays one was seen to need it, and none was tried with it.
func (s *preparation) makesAgain(f feed) bool {
	return !s.capabilities.PlaysPicture() && f.buffered != nil && f.buffered.reader.index != nil && f.buffered.transcript == nil
}
