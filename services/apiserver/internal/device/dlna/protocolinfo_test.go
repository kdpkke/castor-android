package dlna

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"buf.build/go/protovalidate"
	"github.com/huin/goupnp"
	mediav1 "github.com/stupside/castor/gen/castor/media/v1"
	"google.golang.org/protobuf/proto"

	"github.com/stupside/castor/services/apiserver/internal/device"
	"github.com/stupside/castor/services/apiserver/internal/device/devicetest"
)

func TestSamsungRendererOffersSRTWithoutAdvertisingIt(t *testing.T) {
	location := &url.URL{Scheme: "http", Host: "renderer.test", Path: "/description.xml"}
	for _, manufacturer := range []string{"Samsung Electronics", "sAmSuNg", "Other"} {
		root := &goupnp.RootDevice{Device: goupnp.Device{Manufacturer: manufacturer}}
		caps, _, err := negotiateCaps(t.Context(), root, location)
		if err != nil {
			t.Fatal(err)
		}
		want := []mediav1.CaptionFormat(nil)
		if manufacturer != "Other" {
			want = []mediav1.CaptionFormat{mediav1.CaptionFormat_CAPTION_FORMAT_SRT}
		}
		if got := caps.Formats[0].GetCaptions(); !slices.Equal(got, want) {
			t.Errorf("%s captions = %v, want %v", manufacturer, got, want)
		}
	}
}

func TestEveryRenderersMP4IsAskedForWithItsIndexFirst(t *testing.T) {
	const manager = "urn:schemas-upnp-org:service:ConnectionManager:1"
	tv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:GetProtocolInfoResponse xmlns:u="`+manager+
			`"><Source></Source><Sink>http-get:*:video/mp4:*,http-get:*:video/mp2t:*,http-get:*:video/x-matroska:*</Sink></u:GetProtocolInfoResponse></s:Body></s:Envelope>`)
	}))
	defer tv.Close()
	location, _ := url.Parse(tv.URL)
	for _, manufacturer := range []string{"Samsung Electronics", "LG Electronics", ""} {
		root := &goupnp.RootDevice{Device: goupnp.Device{Manufacturer: manufacturer, Services: []goupnp.Service{{
			ServiceType: manager, ControlURL: goupnp.URLField{URL: *location, Ok: true},
		}}}}
		caps, _, err := negotiateCaps(t.Context(), root, location)
		if err != nil {
			t.Fatal(err)
		}
		if err := protovalidate.Validate(caps); err != nil {
			t.Fatal(err)
		}
		var mp4 bool
		for _, f := range caps.GetFormats() {
			p := f.GetProgressive()
			isMP4 := p.GetContainer() == mediav1.ProgressiveSupport_CONTAINER_MP4
			mp4 = mp4 || isMP4
			if p.GetIndexFirst() != isMP4 {
				t.Errorf("%q: %v has its index first: %v", manufacturer, p.GetContainer(), p.GetIndexFirst())
			}
		}
		if !mp4 {
			t.Fatalf("%q: the sink's MP4 was not negotiated: %v", manufacturer, caps)
		}
	}
}

func TestAnMKVAliasAllowsTheSameNativeTrialAsMatroska(t *testing.T) {
	caps, sinks := parseSinkProtocolInfo("http-get:*:video/x-mkv:*")
	if !caps.GetNativePlaybackTrial() || len(caps.GetFormats()) != 1 {
		t.Fatalf("native MKV capabilities = %v", caps)
	}
	if got := sinks[mediav1.Container_CONTAINER_MKV].mime; got != "video/x-mkv" {
		t.Fatalf("MKV announced as %q, want the receiver's MIME", got)
	}
}

func TestRendererWithoutConnectionManagerKeepsConservativePlayback(t *testing.T) {
	location, err := url.Parse("http://renderer.test/description.xml")
	if err != nil {
		t.Fatal(err)
	}
	caps, sinks, err := negotiateCaps(context.Background(), &goupnp.RootDevice{}, location)
	if err != nil {
		t.Fatal(err)
	}
	if err := protovalidate.Validate(caps); err != nil {
		t.Fatalf("fallback is not a valid capability envelope: %v", err)
	}
	if len(caps.Formats) != 1 || caps.Formats[0].GetProgressive().GetContainer() != mediav1.ProgressiveSupport_CONTAINER_MPEGTS ||
		caps.Formats[0].GetAv().GetVideo().GetH264() == nil ||
		caps.Formats[0].GetAv().GetAudio().GetCodec() != mediav1.AudioCodec_AUDIO_CODEC_AAC ||
		caps.Formats[0].GetAv().GetAudio().GetMaxChannels() != 2 {
		t.Fatalf("unsafe DLNA fallback: %v", caps)
	}
	entry := sinks[mediav1.Container_CONTAINER_MPEGTS]
	if entry.mime != "video/mp2t" || entry.features != "*" {
		t.Fatalf("fallback advertised receiver-specific features: entry=%+v", entry)
	}
}

func TestFailedConnectionManagerQueryKeepsConservativePlayback(t *testing.T) {
	location, err := url.Parse("http://renderer.test/description.xml")
	if err != nil {
		t.Fatal(err)
	}
	root := &goupnp.RootDevice{Device: goupnp.Device{Services: []goupnp.Service{{
		ServiceType: "urn:schemas-upnp-org:service:ConnectionManager:1",
		// The unsupported URL scheme makes the SOAP request fail without a network socket.
		ControlURL: goupnp.URLField{URL: url.URL{Scheme: "unsupported", Host: "renderer.test", Path: "/control"}, Ok: true},
	}}}}
	caps, sinks, err := negotiateCaps(context.Background(), root, location)
	if err != nil {
		t.Fatal(err)
	}
	if err := protovalidate.Validate(caps); err != nil {
		t.Fatalf("query failure produced invalid capabilities: %v", err)
	}
	if len(caps.Formats) != 1 || caps.Formats[0].GetProgressive().GetContainer() != mediav1.ProgressiveSupport_CONTAINER_MPEGTS || sinks[mediav1.Container_CONTAINER_MPEGTS].features != "*" {
		t.Fatalf("query failure lost the MPEG-TS fallback: caps=%v sinks=%v", caps, sinks)
	}
}

func TestCancelledCapabilityNegotiationDoesNotUseFallback(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	caps, sinks, err := negotiateCaps(ctx, &goupnp.RootDevice{}, &url.URL{Scheme: "http", Host: "renderer.test"})
	if !errors.Is(err, context.Canceled) || caps != nil || sinks != nil {
		t.Fatalf("cancelled negotiation = caps %v, sinks %v, err %v", caps, sinks, err)
	}
}

func TestParseSinkProtocolInfo(t *testing.T) {
	avcSink := "http-get:*:audio/mpeg:*," +
		"http-get:*:video/mp2t:DLNA.ORG_PN=AVC_TS_HD_50_AC3_ISO," +
		"http-get:*:video/mp4:DLNA.ORG_PN=AVC_MP4_MP_HD_AAC"

	caps, _ := parseSinkProtocolInfo(avcSink)
	withHEVC, _ := parseSinkProtocolInfo(avcSink + ",http-get:*:video/mp2t:DLNA.ORG_PN=HEVC_TS_MAIN_HD_AAC")
	if !slices.ContainsFunc(withHEVC.Formats, func(f *mediav1.FormatSupport) bool {
		return f.GetAv().GetVideo().GetHevc() != nil
	}) {
		t.Fatal("HEVC tuple missing")
	}
	if len(caps.Formats) != 2 || caps.Formats[0].GetAv().GetAudio().GetCodec() != mediav1.AudioCodec_AUDIO_CODEC_AC3 || caps.Formats[1].GetProgressive().GetContainer() != mediav1.ProgressiveSupport_CONTAINER_MP4 || caps.Formats[1].GetAv().GetAudio().GetCodec() != mediav1.AudioCodec_AUDIO_CODEC_AAC {
		t.Fatalf("tuples=%v", caps.Formats)
	}
	// A sink without a usable video tuple leaves negotiation to the fallback.
	if got, _ := parseSinkProtocolInfo("garbage,http-get:*:audio/mpeg:*"); len(got.Formats) != 0 {
		t.Errorf("unusable sink should yield no video, got %v", got.Formats)
	}
}

// lgC2Sink is the video part of an LG OLED42C24LA's GetProtocolInfo answer: codecs only for a CIF baseline MP4.
const lgC2Sink = "http-get:*:video/mp4:DLNA.ORG_PN=AVC_MP4_BL_CIF15_AAC_520,http-get:*:video/vnd.dlna.mpeg-tts:DLNA.ORG_PN=MPEG_TS_HD_KO," +
	"http-get:*:video/vnd.dlna.mpeg-tts:DLNA.ORG_PN=AVC_TS_NA_T,http-get:*:video/x-ms-wmv:*,http-get:*:video/mpeg:*," +
	"http-get:*:video/mp4:*,http-get:*:video/x-matroska:*,http-get:*:video/mp2t:*,http-get:*:video/x-msvideo:*"

func TestContainersListedWithoutAProfileLeaveNativeTracksToTheRenderer(t *testing.T) {
	caps, sinks := parseSinkProtocolInfo(lgC2Sink)
	if !caps.GetNativePlaybackTrial() {
		t.Fatal("a renderer naming containers without codecs must leave Native track support to its verdict")
	}
	var order []mediav1.ProgressiveSupport_Container
	for _, f := range caps.Formats {
		order = append(order, f.GetProgressive().GetContainer())
	}
	// A row admitting several sounds lists one format per sound; the order of the containers is what counts.
	if want := []mediav1.ProgressiveSupport_Container{
		mediav1.ProgressiveSupport_CONTAINER_MPEGTS,
		mediav1.ProgressiveSupport_CONTAINER_MP4,
		mediav1.ProgressiveSupport_CONTAINER_MKV,
	}; !slices.Equal(slices.Compact(order), want) {
		t.Fatalf("containers %v, want %v: served output prefers MPEG-TS and never a Matroska still being muxed", order, want)
	}
	if got := sinks[mediav1.Container_CONTAINER_MKV]; got.mime != "video/x-matroska" || got.features != "*" {
		t.Fatalf("Matroska sink entry = %+v", got)
	}
	// A profile naming codecs still stands on its own, without trial.
	if profiled, _ := parseSinkProtocolInfo("http-get:*:video/mp4:DLNA.ORG_PN=AVC_MP4_MP_HD_AAC"); profiled.GetNativePlaybackTrial() {
		t.Fatal("a profile naming its codecs is not a trial")
	}
}

func TestAContainerNamedWithoutAProfilePlaysTheFamilyDefault(t *testing.T) {
	caps, sinks := parseSinkProtocolInfo(lgC2Sink)
	fallback, _ := fallbackCaps()
	if !slices.ContainsFunc(caps.Formats, func(f *mediav1.FormatSupport) bool { return proto.Equal(f, fallback.Formats[0]) }) {
		t.Fatalf("formats %v, want the MPEG-TS family default %v among them", caps.Formats, fallback.Formats[0])
	}
	if !slices.ContainsFunc(caps.Formats, func(f *mediav1.FormatSupport) bool {
		return f.GetProgressive().GetContainer() == mediav1.ProgressiveSupport_CONTAINER_MP4 &&
			slices.Contains(f.GetAv().GetVideo().GetH264().GetProfiles(), mediav1.H264Support_PROFILE_HIGH)
	}) {
		t.Errorf("formats %v: a profile-less MP4 row must admit High H.264, not only the CIF baseline profile", caps.Formats)
	}
	// The stream must not claim the CIF profile.
	if got := sinks[mediav1.Container_CONTAINER_MP4]; got.features != "*" {
		t.Errorf("MP4 sink entry = %+v, want no DLNA profile", got)
	}
	if got := sinks[mediav1.Container_CONTAINER_MPEGTS]; got != (sinkEntry{mime: "video/mp2t", features: "*"}) {
		t.Errorf("MPEG-TS sink entry = %+v, want the renderer's own profile-less row", got)
	}
}

func TestAnSCTEProfileAdmitsEverySoundItsStandardDoes(t *testing.T) {
	caps, _ := parseSinkProtocolInfo(lgC2Sink)
	var sounds []mediav1.AudioCodec
	for _, f := range caps.Formats {
		if f.GetProgressive().GetContainer() == mediav1.ProgressiveSupport_CONTAINER_MPEGTS && f.GetAv().GetVideo().GetH264() != nil {
			sounds = append(sounds, f.GetAv().GetAudio().GetCodec())
		}
	}
	for _, want := range []mediav1.AudioCodec{mediav1.AudioCodec_AUDIO_CODEC_AC3, mediav1.AudioCodec_AUDIO_CODEC_EAC3, mediav1.AudioCodec_AUDIO_CODEC_AAC} {
		if !slices.Contains(sounds, want) {
			t.Errorf("H.264 in MPEG-TS plays %v, want %v too: the C2 names AVC_TS_NA_T", sounds, want)
		}
	}
}

func TestAProfileAdmittingSeveralSoundsKeepsItsOwnEntry(t *testing.T) {
	_, sinks := parseSinkProtocolInfo("http-get:*:video/mp2t:DLNA.ORG_PN=AVC_TS_NA_ISO")
	if got, want := sinks[mediav1.Container_CONTAINER_MPEGTS], (sinkEntry{mime: "video/mp2t", features: "DLNA.ORG_PN=AVC_TS_NA_ISO"}); got != want {
		t.Errorf("MPEG-TS entry = %+v, want the row's own %+v: its sounds are not alternatives of each other", got, want)
	}
}

func TestATimestampedRowNeverAnnouncesCastorsStream(t *testing.T) {
	for name, sink := range map[string]string{
		"SCTE":         "http-get:*:video/vnd.dlna.mpeg-tts:DLNA.ORG_PN=MPEG_TS_HD_KO,http-get:*:video/vnd.dlna.mpeg-tts:DLNA.ORG_PN=AVC_TS_NA_T",
		"single sound": "http-get:*:video/vnd.dlna.mpeg-tts:DLNA.ORG_PN=AVC_TS_HD_60_AC3_T",
		"zero stamped": "http-get:*:video/vnd.dlna.mpeg-tts:DLNA.ORG_PN=AVC_TS_HD_50_AC3",
	} {
		caps, sinks := parseSinkProtocolInfo(sink)
		if got, want := sinks[mediav1.Container_CONTAINER_MPEGTS], (sinkEntry{mime: "video/mp2t", features: "*"}); len(caps.Formats) == 0 || got != want {
			t.Errorf("%s: MPEG-TS entry %+v over %d formats, want %+v: castor writes 188-byte packets", name, got, len(caps.Formats), want)
		}
	}
}

func TestATimestampedRowLeavesAnISORowItsOwnEntry(t *testing.T) {
	const stamped, iso = "http-get:*:video/vnd.dlna.mpeg-tts:DLNA.ORG_PN=AVC_TS_HD_50_AC3_T", "http-get:*:video/mp2t:DLNA.ORG_PN=AVC_TS_HD_50_AC3_ISO"
	for name, sink := range map[string]string{"stamped first": stamped + "," + iso, "ISO first": iso + "," + stamped} {
		_, sinks := parseSinkProtocolInfo(sink)
		if got, want := sinks[mediav1.Container_CONTAINER_MPEGTS], (sinkEntry{mime: "video/mp2t", features: "DLNA.ORG_PN=AVC_TS_HD_50_AC3_ISO"}); got != want {
			t.Errorf("%s: MPEG-TS entry %+v, want the ISO row's %+v", name, got, want)
		}
	}
}

func TestOnlyCastorsOwnContainerWithoutAProfileImpliesTheDefault(t *testing.T) {
	for name, sink := range map[string]string{
		"a profile naming another codec":   "http-get:*:video/vnd.dlna.mpeg-tts:DLNA.ORG_PN=MPEG_TS_HD_KO",
		"192-byte timestamped MPEG-TS":     "http-get:*:video/vnd.dlna.mpeg-tts:*",
		"a container castor does not make": "http-get:*:video/x-msvideo:*",
	} {
		if got, _ := parseSinkProtocolInfo(sink); len(got.Formats) != 0 {
			t.Errorf("%s yielded %v, want nothing castor makes", name, got.Formats)
		}
	}
}

func TestRepeatedSinkProfilesDoNotDuplicateCapabilities(t *testing.T) {
	const entry = "http-get:*:video/mp2t:DLNA.ORG_PN=AVC_TS_HD_50_AC3_ISO"
	caps, sinks := parseSinkProtocolInfo(entry + "," + entry + "," + entry)
	if len(caps.Formats) != 1 {
		t.Fatalf("repeated sink entry produced %d formats", len(caps.Formats))
	}
	if sinks[mediav1.Container_CONTAINER_MPEGTS].features != "DLNA.ORG_PN=AVC_TS_HD_50_AC3_ISO" {
		t.Fatalf("duplicate entry changed sink metadata: %+v", sinks)
	}
}

func TestAContainerIsSpokenForByTheEntryNamingACodec(t *testing.T) {
	caps, sinks := parseSinkProtocolInfo("http-get:*:video/mpeg:*,http-get:*:video/mp2t:DLNA.ORG_PN=MPEG_TS_SD_EU,http-get:*:video/mp2t:DLNA.ORG_PN=AVC_TS_HD_50_AC3_ISO")
	if got := sinks[mediav1.Container_CONTAINER_MPEGTS].features; got != "DLNA.ORG_PN=AVC_TS_HD_50_AC3_ISO" {
		t.Errorf("MPEG-TS entry = %q, want the one naming a codec", got)
	}
	if len(caps.Formats) != 1 || caps.Formats[0].GetProgressive().GetContainer() != mediav1.ProgressiveSupport_CONTAINER_MPEGTS {
		t.Fatalf("expected MPEG-TS envelope: %v", caps)
	}

}

func TestSeparateAudioDoesNotWidenAVProfile(t *testing.T) {
	caps, _ := parseSinkProtocolInfo("http-get:*:video/mp2t:DLNA.ORG_PN=AVC_TS_HD_AC3_ISO,http-get:*:audio/mp4:DLNA.ORG_PN=AAC_ISO")
	if len(caps.Formats) != 1 || caps.Formats[0].GetAv().GetAudio().GetCodec() != mediav1.AudioCodec_AUDIO_CODEC_AC3 {
		t.Fatalf("widened capability: %v", caps)
	}
	if caps.Deinterlaces || len(caps.Formats[0].Captions) > 0 {
		t.Fatal("unadvertised receiver features assumed")
	}
}

func TestMultipleProfilesDoNotAdvertiseWrongMetadata(t *testing.T) {
	caps, sinks := parseSinkProtocolInfo("http-get:*:video/mp2t:DLNA.ORG_PN=AVC_TS_HD_AC3_ISO,http-get:*:video/mp2t:DLNA.ORG_PN=AVC_TS_HD_AAC_ISO")
	if len(caps.Formats) != 2 || sinks[mediav1.Container_CONTAINER_MPEGTS].features != "*" {
		t.Fatalf("caps=%v sinks=%v", caps, sinks)
	}
}

func TestStaticWebVTTDoesNotImplyProgressiveSubtitles(t *testing.T) {
	caps, _ := parseSinkProtocolInfo("http-get:*:application/x-mpegURL:*,http-get:*:text/vtt:*,http-get:*:video/mp4:DLNA.ORG_PN=AVC_MP4_MP_HD_AAC")
	if slices.ContainsFunc(caps.Formats, func(f *mediav1.FormatSupport) bool { return f.GetHls() != nil }) {
		t.Fatal("DLNA protocolInfo does not establish HLS subtitle rendition support")
	}
}

// A smart speaker such as the Gigaset L800HX lists sound alone; its cast is the sound of the video, in a container castor makes.
func TestASpeakerSinkIsReadAsSoundAlone(t *testing.T) {
	caps, sinks := parseSinkProtocolInfo("http-get:*:audio/mpeg:*,http-get:*:audio/wav:*,http-get:*:audio/x-aac:DLNA.ORG_PN=AAC_ADTS,http-get:*:audio/mp4:*")
	var got []string
	for _, f := range caps.GetFormats() {
		if f.GetAudio() == nil {
			t.Fatalf("%v carries a picture, want sound alone", f)
		}
		got = append(got, f.GetProgressive().GetContainer().String()+"/"+f.GetAudio().GetCodec().String())
	}
	if want := []string{"CONTAINER_ADTS/AUDIO_CODEC_AAC", "CONTAINER_WAV/AUDIO_CODEC_PCM_S16LE"}; !slices.Equal(got, want) {
		t.Fatalf("formats = %v, want %v", got, want)
	}
	if !audioOnly(caps) {
		t.Error("a speaker's capabilities are not reported as sound only")
	}
	if entry := sinks[mediav1.Container_CONTAINER_ADTS]; entry.mime != "audio/x-aac" || entry.features != "DLNA.ORG_PN=AAC_ADTS" {
		t.Errorf("ADTS is announced as %+v, want the speaker's own spelling", entry)
	}
	streamed(caps, sinks)
	if served := caps.GetFormats()[0].GetProgressive().GetServedHeaders()["Content-Type"]; served != "audio/x-aac" {
		t.Errorf("ADTS is served as %q, want the type the speaker named", served)
	}

	video, _ := parseSinkProtocolInfo("http-get:*:video/mp2t:*,http-get:*:audio/aac:*")
	if len(video.GetFormats()) != 1 || video.GetFormats()[0].GetAudio() != nil {
		t.Errorf("a television's sink = %v, want only its video format", video.GetFormats())
	}
}

func TestASpeakerIsHandedAnAudioItem(t *testing.T) {
	_, sinks := parseSinkProtocolInfo("http-get:*:audio/vnd.dlna.adts:*")
	play := device.Playback{URL: &url.URL{Scheme: "http", Host: "192.0.2.1:8080", Path: "/stream"}, Play: devicetest.Source(mediav1.Container_CONTAINER_ADTS)}
	metadata, err := buildDIDLMetadata(sinks[mediav1.Container_CONTAINER_ADTS], play, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(metadata, "object.item.audioItem.musicTrack") || !strings.Contains(metadata, "http-get:*:audio/vnd.dlna.adts:") {
		t.Errorf("a speaker is handed %s, want an audio item of its own type", metadata)
	}
}

func TestASinkOfSoundAloneIsToldApartFromATelevision(t *testing.T) {
	for sink, want := range map[string]bool{
		"http-get:*:audio/mpeg:*,http-get:*:audio/x-ms-wma:*": true,
		"http-get:*:video/mp2t:*,http-get:*:audio/mpeg:*":     false,
		"": false,
	} {
		if got := listsSoundOnly(sink); got != want {
			t.Errorf("listsSoundOnly(%q) = %t, want %t", sink, got, want)
		}
	}
}

func TestSamsungAddsSRTWithoutReplacingAdvertisedCaptions(t *testing.T) {
	caps, _ := fallbackCaps()
	format := caps.Formats[0]
	format.Captions = []mediav1.CaptionFormat{mediav1.CaptionFormat_CAPTION_FORMAT_VTT}
	addSamsungCaptions(caps)
	addSamsungCaptions(caps)
	if !slices.Equal(format.Captions, []mediav1.CaptionFormat{
		mediav1.CaptionFormat_CAPTION_FORMAT_VTT,
		mediav1.CaptionFormat_CAPTION_FORMAT_SRT,
	}) {
		t.Fatalf("advertised captions changed or duplicated: %v", format.Captions)
	}
}
