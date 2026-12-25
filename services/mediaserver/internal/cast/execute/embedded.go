package execute

import (
	"log/slog"
	"slices"

	"github.com/stupside/castor/services/mediaserver/internal/cast/compose"
	"github.com/stupside/castor/services/mediaserver/internal/cast/encoding"
	"github.com/stupside/castor/services/mediaserver/internal/cast/encoding/container"
	"github.com/stupside/castor/services/mediaserver/internal/cast/encoding/fetch"
	"github.com/stupside/castor/services/mediaserver/internal/cast/execute/inspection"
	"github.com/stupside/castor/services/mediaserver/internal/media"
	"github.com/stupside/castor/services/mediaserver/internal/source"
)

// Only an unmeasured finite file with an embedded subtitle request needs this probe.
func (s *preparation) measureEmbeddedInput() {
	program := &s.attempt.Program
	if _, ok := program.Measurement(); ok || s.capabilities.SelfFetch ||
		s.Captions == nil || len(s.Captions.Languages) == 0 || s.attempt.Program.Live() || len(program.Inputs) != 1 ||
		program.Inputs[0].Fetching().Segmented {
		return
	}
	policies := s.attempt.Fetch.Encoding(*program, fetch.Pace{})
	bound, err := encoding.NewProgramSource(*program, policies, s.Binary, s.InputArgs)
	if err != nil {
		return
	}
	facts := inspection.Measure(s.ctx, "the input with requested embedded subtitles", s.Probes.Source(*program, bound.ProbeInputs()))
	if facts.Complete {
		program.SetMeasurement(facts.Probe)
	}
}

// embedded finds tracks on the single finite input a DLNA renderer could play as Matroska.
func (s *preparation) embedded(shape compose.Shape, probe media.ProbeInfo) (matched, text []media.SubtitleTrack, reason string) {
	if s.Captions == nil || len(s.Captions.Languages) == 0 {
		return nil, nil, "no subtitles requested"
	}
	for _, language := range s.Captions.Languages {
		for _, track := range probe.SubtitleTracks {
			if source.SameLanguage(language, track.Language) && !slices.Contains(matched, track) {
				matched = append(matched, track)
				if track.MatroskaEncoder() != "" {
					text = append(text, track)
				}
			}
		}
	}
	switch {
	case len(matched) == 0:
		return nil, nil, "no matching embedded subtitle language"
	case shape.Device.SelfFetch:
		return matched, nil, "embedded subtitle fallback is for DLNA delivery"
	case !slices.ContainsFunc(shape.Device.Formats, func(f media.FormatSupport) bool { return f.Transport == media.TransportMKV }):
		return matched, nil, "renderer does not advertise Matroska"
	case len(shape.Program.Inputs) != 1 || s.attempt.Program.Live() || shape.Program.Inputs[0].Fetching().Segmented:
		return matched, nil, "Matroska remux needs one finite file input"
	case len(text) == 0:
		return matched, nil, "no matching text track supported by the remux"
	default:
		return matched, text, ""
	}
}

func (s *preparation) logEmbedded(probe media.ProbeInfo, remuxed []media.SubtitleTrack, original bool, why string) {
	for _, track := range probe.SubtitleTracks {
		delivery, reason := "none", why
		switch {
		case original:
			delivery, reason = "passthrough", "original file"
		case slices.Contains(remuxed, track):
			delivery, reason = "remux", "requested text track"
		case track.Kind() == "bitmap":
			if reason != "" {
				reason += "; "
			}
			reason += "bitmap subtitles need burn-in when the original cannot be handed off"
		case len(remuxed) > 0:
			reason = "language not requested or subtitle codec not supported by the remux"
		}
		slog.InfoContext(s.ctx, "embedded subtitle track", "index", track.Index, "codec", track.Codec,
			"language", track.Language, "kind", track.Kind(), "delivery", delivery, "reason", reason)
	}
}

// remuxedInto is the text tracks a delivery in into carries along, none but in Matroska.
func (s *preparation) remuxedInto(into container.Format, probe media.ProbeInfo) []media.SubtitleTrack {
	if len(s.remuxSubtitles) == 0 {
		return nil
	}
	var tracks []media.SubtitleTrack
	if into.ContentType == media.MKV {
		tracks = s.remuxSubtitles
	}
	s.logEmbedded(probe, tracks, false, "Matroska output was unavailable for the selected playback envelope")
	return tracks
}
