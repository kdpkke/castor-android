package execute

import (
	"slices"
	"testing"

	"github.com/stupside/castor/services/mediaserver/internal/cast/compose"
	"github.com/stupside/castor/services/mediaserver/internal/cast/recovery"
	"github.com/stupside/castor/services/mediaserver/internal/media"
)

func TestEmbeddedSubtitleSelectionNormalizesLanguagesAndLeavesBitmapsOutOfRemux(t *testing.T) {
	probe := media.ProbeInfo{SubtitleTracks: []media.SubtitleTrack{
		{Index: 2, Codec: "hdmv_pgs_subtitle", Language: "ita"},
		{Index: 3, Codec: "subrip", Language: "ita"},
		{Index: 4, Codec: "ass", Language: "ita-IT"},
		{Index: 5, Codec: "webvtt", Language: "eng"},
		{Index: 6, Codec: "dvb_subtitle", Language: "eng"},
		{Index: 7, Codec: "dvd_subtitle", Language: "eng"},
		{Index: 8, Codec: "mov_text", Language: "fra"},
	}}
	s := &preparation{Captions: &Captions{Languages: []string{"en", "it", "it-IT"}}}
	s.attempt = recovery.Attempt{Program: media.Program{Inputs: []media.Input{{ContentType: media.MKV}}}}
	shape := compose.Shape{Program: s.attempt.Program, Device: media.Capabilities{
		Formats: []media.FormatSupport{{Transport: media.TransportMKV}},
	}}
	matched, selected, reason := s.embedded(shape, probe)
	if len(matched) != 6 || reason != "" {
		t.Fatalf("matched %v, reason %q", matched, reason)
	}
	var indices []int
	for _, track := range selected {
		indices = append(indices, track.Index)
	}
	if !slices.Equal(indices, []int{5, 3, 4}) {
		t.Fatalf("selected tracks = %v, want English followed by both Italian text tracks", selected)
	}
}
