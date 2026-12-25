package hls

import (
	"strings"
	"testing"
	"time"

	"github.com/stupside/castor/services/mediaserver/internal/cast/output"
	"github.com/stupside/castor/services/mediaserver/internal/cast/playback"
	"github.com/stupside/castor/services/mediaserver/internal/media"
	"github.com/stupside/castor/services/mediaserver/internal/subtitle"
)

func TestRollingOutputsNeverOutrunReceiverPlayback(t *testing.T) {
	for _, captions := range []*output.Captions{nil, {Cues: &subtitle.Cues{}}} {
		plan, ok := (Adapter{}).Select(media.FormatSupport{Transport: media.TransportHLSWebVTT}, captions)
		if !ok {
			t.Fatal("supported envelope refused")
		}
		if plan.Format().Cuts != nil {
			t.Fatal("rolling output offered to join encoder streams")
		}
		for _, burn := range []bool{false, true} {
			pace := plan.Pace(burn)
			if pace.Realtime != 1 || pace.Catchup > 1 {
				t.Fatalf("rolling output can delete unwatched media: %+v", pace)
			}
		}
	}
}

func TestFiniteHLSKeepsEarlierSegmentsAvailableForSeeking(t *testing.T) {
	plan, ok := (Adapter{}).Finite(2*time.Hour).Select(media.FormatSupport{Transport: media.TransportHLS}, nil)
	if !ok {
		t.Fatal("finite HLS refused")
	}
	args := strings.Join(plan.EncoderFormat().Tuning.Args, " ")
	if !strings.Contains(args, "-hls_playlist_type event") || !strings.Contains(args, "-hls_list_size 0") || strings.Contains(args, "delete_segments") {
		t.Fatalf("finite video loses its seekable history: %s", args)
	}
	if !strings.Contains(args, "-master_pl_name master.m3u8") {
		t.Fatalf("finite native stream must declare its actual codecs: %s", args)
	}
	if pace := plan.Pace(false); pace.Realtime != 0 {
		t.Fatalf("finite remux is paced as a rolling live window: %+v", pace)
	}
}

func TestPlaylistDescribesItsOwnSegmentsAndCaptions(t *testing.T) {
	for _, cues := range []*output.Captions{nil, {Cues: &subtitle.Cues{}}} {
		plan := hlsPlan{captions: cues}
		for _, timeline := range []playback.Timeline{{}, playback.Live(), playback.Finite(time.Hour)} {
			want := playback.Playlist{Timeline: timeline, Segments: media.MP4, EmbeddedCaptions: cues != nil}
			if got := plan.Stream(timeline, false); got != want {
				t.Errorf("playlist = %+v, want %+v", got, want)
			}
		}
	}
}
