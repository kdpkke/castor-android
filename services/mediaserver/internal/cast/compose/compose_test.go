package compose

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stupside/castor/services/mediaserver/internal/media"
	"github.com/stupside/castor/services/mediaserver/internal/source"
)

func TestTheCompositionADeviceGets(t *testing.T) {
	selfFetching := media.Capabilities{SelfFetch: true, Formats: []media.FormatSupport{{Transport: media.TransportMP4, Video: media.VideoSupport{Codec: media.CodecH264}, Audio: media.AudioSupport{Codec: media.CodecAAC, MaxChannels: 2}}}}
	hlsFetching := media.Capabilities{SelfFetch: true, Formats: []media.FormatSupport{{Transport: media.TransportHLS, Video: media.VideoSupport{Codec: media.CodecH264}, Audio: media.AudioSupport{Codec: media.CodecAAC, MaxChannels: 2}}}}
	pushOnly, pushOnlyHLS := selfFetching, hlsFetching
	pushOnly.SelfFetch, pushOnlyHLS.SelfFetch = false, false
	for _, tt := range []struct {
		name       string
		device     media.Capabilities
		sourceCT   string
		wrapped    media.SegmentEncodings
		preference DeliveryPreference
		want       Kind
	}{
		{"a push-only device is read once", media.Capabilities{}, media.MP4, nil, DeliveryAuto, ReadOnce},
		{
			"a self-fetching device that accepts the source is handed the URL",
			selfFetching,
			media.MP4,
			nil,
			DeliveryAuto,
			Handoff,
		},
		{"ordinary HLS is handed to a capable device", hlsFetching, media.HLS, nil, DeliveryAuto, Handoff},
		{"observed wrapped HLS is relayed", hlsFetching, media.HLS, media.SegmentEncodings{"marked"}, DeliveryAuto, Remux},
		{"a rejected container is remuxed", selfFetching, media.MKV, nil, DeliveryAuto, Remux},
		{
			"the serve preference relays what could have been handed over",
			selfFetching,
			media.MP4,
			nil,
			DeliveryServe,
			Remux,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			candidate := &source.Stream{
				URL:         &url.URL{Scheme: "https", Host: "cdn.example", Path: "/movie"},
				ContentType: tt.sourceCT,
				Probe: &media.ProbeInfo{
					VideoCodec:     media.CodecH264,
					VideoBitDepth:  8,
					AudioCodec:     media.CodecAAC,
					AudioChannels:  2,
					SourceSegments: tt.wrapped,
				},
			}
			program, err := source.ProgramFor(candidate)
			if err != nil {
				t.Fatal(err)
			}
			program.SetMeasurement(*candidate.Probe)
			if got := For(Shape{Device: tt.device, Program: program, Delivery: tt.preference}); got != tt.want {
				t.Errorf("composed %q, want %q", got, tt.want)
			}
		})
	}
	for _, tt := range []struct {
		name       string
		device     media.Capabilities
		sourceCT   string
		native     bool
		preference DeliveryPreference
		want       Kind
	}{
		{"a Native cast on a push-only device that plays the source gets its own bytes", pushOnly, media.MP4, true, DeliveryAuto, Forward},
		{"an opted-in Native cast gives the renderer the origin URL", pushOnly, media.MP4, true, DeliveryPreferDirect, Handoff},
		{"a redirect still hands the original to the renderer", pushOnly, media.MP4, true, DeliveryRedirect, Redirect},
		{"an opted-in optimized cast remains served", pushOnly, media.MP4, false, DeliveryPreferDirect, ReadOnce},
		{"a refused direct URL can still be forwarded", pushOnly, media.MP4, true, DeliveryForward, Forward},
		{"an optimized cast stays served, so castor keeps pacing it", pushOnly, media.MP4, false, DeliveryAuto, ReadOnce},
		{"a push-only device is served once it refused the source", pushOnly, media.MP4, true, DeliveryServe, ReadOnce},
		{"a container the push-only device does not name is read once", pushOnly, media.MKV, true, DeliveryAuto, ReadOnce},
		{"a playlist is never forwarded", pushOnlyHLS, media.HLS, true, DeliveryAuto, ReadOnce},
	} {
		t.Run(tt.name, func(t *testing.T) {
			shape := Shape{Device: tt.device, Program: measured(t, tt.sourceCT, nil), Delivery: tt.preference, PreserveSource: tt.native}
			if got := For(shape); got != tt.want {
				t.Errorf("composed %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDirectOriginalRequiresAnOriginTheRendererCanFetch(t *testing.T) {
	device := media.Capabilities{NativePlaybackTrial: true, Formats: []media.FormatSupport{{Transport: media.TransportMKV}}}
	for _, tt := range []struct {
		name string
		edit func(*media.Input)
	}{
		{"needs a header", func(in *media.Input) { in.Headers = http.Header{"Referer": {"https://example.test/"}} }},
		{"contains user information", func(in *media.Input) { in.URL.User = url.UserPassword("user", "secret") }},
		{"a file on the phone", func(in *media.Input) { in.URL.Host = "127.0.0.1" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			program := measured(t, media.MKV, nil)
			probe, _ := program.Measurement()
			tt.edit(&program.Inputs[0])
			program.SetMeasurement(probe)
			for _, delivery := range []DeliveryPreference{DeliveryPreferDirect, DeliveryRedirect} {
				if got := For(Shape{Device: device, Program: program, PreserveSource: true, Delivery: delivery}); got != Forward {
					t.Errorf("delivery %q composed %q, want a forward", delivery, got)
				}
			}
		})
	}
}

func TestAReceiverThatFetchesForItselfCanSeekInALocalFile(t *testing.T) {
	device := media.Capabilities{SelfFetch: true, NativePlaybackTrial: true, Formats: []media.FormatSupport{{Transport: media.TransportMP4}}}
	for _, tc := range []struct {
		name, host string
		native     bool
		delivery   DeliveryPreference
		want       Kind
	}{
		{"local original", "127.0.0.1", true, DeliveryAuto, Forward},
		{"remote original", "cdn.example", true, DeliveryAuto, Handoff},
		{"optimized local file", "127.0.0.1", false, DeliveryAuto, Remux},
		{"local original refused", "127.0.0.1", true, DeliveryServe, Remux},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program := measured(t, media.MP4, nil)
			probe, _ := program.Measurement()
			program.Inputs[0].URL.Host = tc.host
			program.SetMeasurement(probe)
			if got := For(Shape{Device: device, Program: program, Delivery: tc.delivery, PreserveSource: tc.native}); got != tc.want {
				t.Errorf("composed %q, want %q", got, tc.want)
			}
		})
	}
}

// measured is a header-free H.264/AAC program in contentType, measured as such.
func measured(t *testing.T, contentType string, wrapped media.SegmentEncodings) media.Program {
	t.Helper()
	candidate := &source.Stream{
		URL:         &url.URL{Scheme: "https", Host: "cdn.example", Path: "/movie"},
		ContentType: contentType,
		Probe:       &media.ProbeInfo{VideoCodec: media.CodecH264, VideoBitDepth: 8, AudioCodec: media.CodecAAC, AudioChannels: 2, SourceSegments: wrapped},
	}
	program, err := source.ProgramFor(candidate)
	if err != nil {
		t.Fatal(err)
	}
	program.SetMeasurement(*candidate.Probe)
	return program
}
