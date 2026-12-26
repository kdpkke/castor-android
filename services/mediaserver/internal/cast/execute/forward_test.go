package execute

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stupside/castor/services/mediaserver/internal/cast/compose"
	"github.com/stupside/castor/services/mediaserver/internal/cast/playback"
	"github.com/stupside/castor/services/mediaserver/internal/cast/recovery"
	"github.com/stupside/castor/services/mediaserver/internal/media"
	"github.com/stupside/castor/services/mediaserver/internal/source"
)

// handedDevice is a fakeDevice that keeps what it was handed.
type handedDevice struct {
	*fakeDevice
	handed playback.Request
}

func (d *handedDevice) Play(ctx context.Context, p playback.Request) error {
	d.handed = p
	return d.fakeDevice.Play(ctx, p)
}

// lateReader is a renderer that only starts reading once Play has returned, as a TV does for the whole film.
type lateReader struct {
	*handedDevice
	read []byte
}

func (d *lateReader) Play(ctx context.Context, p playback.Request) error {
	d.handed = p
	return nil
}

func (d *lateReader) AwaitEnd(ctx context.Context) error {
	resp, err := http.Get(d.handed.URL.String())
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	d.read, err = io.ReadAll(resp.Body)
	return err
}

func TestAForwardedFileStaysPublishedWhileTheRendererPlaysIt(t *testing.T) {
	ffmpegPath, ffprobePath := requireFFmpegTools(t)
	path := generateFixture(t, ffmpegPath, "movie.mkv", 1,
		[]string{"-map", "0:v", "-map", "1:a", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "ac3", "-f", "matroska"})
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, path) }))
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/movie")
	renderer := media.Capabilities{NativePlaybackTrial: true, Formats: []media.FormatSupport{
		{Transport: media.TransportMKV, Video: media.VideoSupport{Codec: media.CodecH264}, Audio: media.AudioSupport{Codec: media.CodecAAC, MaxChannels: 2}},
	}}
	dev := &lateReader{handedDevice: &handedDevice{fakeDevice: &fakeDevice{caps: renderer}}}
	cast := realCast(dev, ffmpegPath, ffprobePath)
	cast.PreserveSource = true
	probe := &media.ProbeInfo{ContentType: media.MKV, VideoPresent: true, VideoCodec: media.CodecH264, VideoBitDepth: 8, VideoHeight: 240,
		AudioPresent: true, AudioCodec: media.CodecAC3, AudioChannels: 2, AudioSampleRate: 44100}
	ctx, cancel := context.WithTimeout(t.Context(), castTimeout)
	defer cancel()
	if err := castOnce(ctx, t, cast, &source.Stream{URL: u, ContentType: media.MKV, Probe: probe}); err != nil {
		t.Fatalf("cast: %v", err)
	}
	if !bytes.Equal(dev.read, file) {
		t.Fatalf("the renderer read %d bytes after Play returned, want the %d-byte file: the forward must outlive the handover", len(dev.read), len(file))
	}
}

func TestRequestedEmbeddedSubtitlesUseTheOriginalOrRemuxForDLNA(t *testing.T) {
	ffmpegPath, ffprobePath := requireFFmpegTools(t)
	italian, english := filepath.Join(t.TempDir(), "it.srt"), filepath.Join(t.TempDir(), "en.srt")
	for _, caption := range []string{italian, english} {
		if err := os.WriteFile(caption, []byte("1\n00:00:00,000 --> 00:00:01,000\nSubtitle\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	makeMovie := func(extension, codec string) string {
		return generateFixture(t, ffmpegPath, "movie."+extension, 2, []string{
			"-i", italian, "-i", english, "-map", "0:v", "-map", "1:a", "-map", "2:s", "-map", "3:s",
			"-metadata:s:s:0", "language=ita", "-metadata:s:s:1", "language=eng", "-c:s", codec,
			"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac",
		})
	}
	mkv, mp4 := makeMovie("mkv", "srt"), makeMovie("mp4", "mov_text")
	for _, tt := range []struct {
		name, file, contentType, want string
		mkv, requested, original      bool
		forceServe, unmoved           bool
		start                         time.Duration
	}{
		{name: "original Matroska", file: mkv, contentType: media.MKV, want: media.MKV, mkv: true, requested: true, original: true},
		{name: "original Matroska taken up further in", file: mkv, contentType: media.MKV, want: media.MKV, mkv: true, requested: true, original: true, start: time.Second},
		{name: "remux original file when serving is required", file: mkv, contentType: media.MKV, want: media.MKV, mkv: true, requested: true, forceServe: true},
		{name: "a device that would not move within the original", file: mkv, contentType: media.MKV, want: media.MPEGTS, mkv: true, requested: true, forceServe: true, unmoved: true, start: time.Second},
		{name: "remux selected language", file: mp4, contentType: media.MP4, want: media.MKV, mkv: true, requested: true},
		{name: "no Matroska support", file: mkv, contentType: media.MKV, want: media.MPEGTS, requested: true},
		{name: "no subtitle requested", file: mkv, contentType: media.MKV, want: media.MPEGTS, mkv: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tt.contentType)
				http.ServeFile(w, r, tt.file)
			}))
			defer srv.Close()
			caps := media.Capabilities{Formats: []media.FormatSupport{
				{Transport: media.TransportMPEGTS, Video: media.VideoSupport{Codec: media.CodecH264}, Audio: media.AudioSupport{Codec: media.CodecAAC}},
			}}
			if tt.mkv {
				format := caps.Formats[0]
				format.Transport = media.TransportMKV
				caps.Formats = append(caps.Formats, format)
			}
			dev := &handedDevice{fakeDevice: &fakeDevice{caps: caps, drain: true}}
			cast := realCast(dev, ffmpegPath, ffprobePath)
			if tt.requested {
				cast.Captions = &Captions{Languages: []string{"en"}}
			}
			u, _ := url.Parse(srv.URL + "/movie")
			ctx, cancel := context.WithTimeout(t.Context(), castTimeout)
			defer cancel()
			program := programFromStream(t, &source.Stream{URL: u, ContentType: tt.contentType})
			program.Start = tt.start
			attempt := recovery.Attempt{Try: 1, Program: program, Fetch: sourceFetchPlan(t, program, testReadDeadline)}
			if tt.forceServe {
				attempt.Delivery, attempt.Unmoved = compose.DeliveryServe, tt.unmoved
			}
			if err := cast.Run(ctx, attempt).Err; err != nil {
				t.Fatal(err)
			}
			switch handed := dev.handed.Stream.(type) {
			case playback.Source:
				file, err := os.ReadFile(tt.file)
				if err != nil {
					t.Fatal(err)
				}
				if !tt.original || handed.ContentType != tt.want || !bytes.Equal(dev.served, file) || handed.ResumeAt != tt.start || dev.handed.Begins != 0 {
					t.Fatalf("unexpected original delivery: %+v (%d bytes)", handed, len(dev.served))
				}
			case playback.Served:
				if tt.original || handed.ContentType != tt.want {
					t.Fatalf("unexpected served delivery: %+v", handed)
				}
				if tt.want != media.MKV {
					return
				}
				path := filepath.Join(t.TempDir(), "received.mkv")
				if err := os.WriteFile(path, dev.served, 0o600); err != nil {
					t.Fatal(err)
				}
				out, err := exec.CommandContext(ctx, ffprobePath, "-v", "error", "-select_streams", "s",
					"-show_entries", "stream=codec_name:stream_tags=language:stream_disposition=default", "-of", "json", path).CombinedOutput()
				if err != nil {
					t.Fatalf("probe received Matroska: %v: %s", err, out)
				}
				var info struct {
					Streams []struct {
						CodecName   string `json:"codec_name"`
						Tags        struct{ Language string }
						Disposition struct{ Default int }
					}
				}
				if err := json.Unmarshal(out, &info); err != nil {
					t.Fatal(err)
				}
				if len(info.Streams) != 1 || info.Streams[0].CodecName != "subrip" ||
					info.Streams[0].Tags.Language != "eng" || info.Streams[0].Disposition.Default != 1 {
					t.Fatalf("received subtitle tracks: %s", out)
				}
			default:
				t.Fatalf("unexpected playback: %#v", dev.handed)
			}
		})
	}
}

func TestNativeForwardsTheSourceFileToARendererThatNamesItsContainer(t *testing.T) {
	ffmpegPath, ffprobePath := requireFFmpegTools(t)
	caption := filepath.Join(t.TempDir(), "it.srt")
	if err := os.WriteFile(caption, []byte("1\n00:00:00,000 --> 00:00:01,000\nUna prova\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := generateFixture(t, ffmpegPath, "movie.mkv", 1, []string{
		"-i", caption, "-map", "0:v", "-map", "1:a", "-map", "2:s", "-metadata:s:s:0", "language=ita",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "ac3", "-ac", "6", "-c:s", "srt", "-f", "matroska",
	})
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var referer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		referer = r.Header.Get("Referer")
		http.ServeFile(w, r, path)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/movie")

	// Surround AC3 is outside the renderer's family defaults: only a Native trial lets it judge the file.
	renderer := media.Capabilities{NativePlaybackTrial: true, Formats: []media.FormatSupport{
		{Transport: media.TransportMPEGTS, Video: media.VideoSupport{Codec: media.CodecH264}, Audio: media.AudioSupport{Codec: media.CodecAAC, MaxChannels: 2}},
		{Transport: media.TransportMKV, Video: media.VideoSupport{Codec: media.CodecH264}, Audio: media.AudioSupport{Codec: media.CodecAAC, MaxChannels: 2}},
	}}
	for _, preserve := range []bool{true, false} {
		t.Run(map[bool]string{true: "native", false: "optimized"}[preserve], func(t *testing.T) {
			referer = ""
			dev := &handedDevice{fakeDevice: &fakeDevice{caps: renderer, drain: true}}
			cast := realCast(dev, ffmpegPath, ffprobePath)
			cast.PreserveSource = preserve
			var delivered []media.Delivery
			cast.Delivering = func(d media.Delivery) { delivered = append(delivered, d) }
			probe := &media.ProbeInfo{
				ContentType:  media.MKV,
				VideoPresent: true, VideoCodec: media.CodecH264, VideoProfile: media.ProfileHigh, VideoBitDepth: 8, VideoHeight: 240,
				AudioPresent: true, AudioCodec: media.CodecAC3, AudioChannels: 6, AudioSampleRate: 44100,
			}
			probe.VideoDolbyVision = &media.DolbyVision{Profile: 8, Level: 6, Compatibility: 1}
			stream := &source.Stream{URL: u, ContentType: media.MKV, Headers: http.Header{"Referer": {"https://player.example/"}}, Probe: probe}
			ctx, cancel := context.WithTimeout(t.Context(), castTimeout)
			defer cancel()
			if err := castOnce(ctx, t, cast, stream); err != nil {
				t.Fatalf("cast: %v", err)
			}
			src, forwarded := dev.handed.Stream.(playback.Source)
			want := media.Delivery{Fidelity: media.FidelityOriginalFile, DolbyVision: true}
			if !preserve {
				want.Fidelity = media.FidelityConverted
			}
			if len(delivered) != 1 || delivered[0] != want {
				t.Fatalf("the cast reported delivering %+v, want once %+v", delivered, want)
			}
			if !preserve {
				if forwarded || bytes.Equal(dev.served, file) {
					t.Fatal("outside Native, tracks the renderer never named must be converted, not forwarded")
				}
				return
			}
			if !forwarded || src.ContentType != media.MKV {
				t.Fatalf("handed %#v, want the source itself as Matroska", dev.handed.Stream)
			}
			if !bytes.Equal(dev.served, file) {
				t.Fatalf("the renderer read %d bytes that differ from the %d-byte source file", len(dev.served), len(file))
			}
			if referer != "https://player.example/" {
				t.Errorf("the origin saw Referer %q: castor must fetch with the source's own headers", referer)
			}
		})
	}
}

func TestAnOriginalWithItsIndexLastReachesOnlyTheDeviceThatNeedsItFirstRearranged(t *testing.T) {
	// ftyp, mdat, moov, as a muxer without faststart lays an MP4 out; no box needs more than its header here.
	file := []byte("\x00\x00\x00\x08ftyp\x00\x00\x00\x0cmdatdata\x00\x00\x00\x08moov")
	rearranged := []byte("\x00\x00\x00\x08ftyp\x00\x00\x00\x08moov\x00\x00\x00\x0cmdatdata")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "movie", time.Time{}, bytes.NewReader(file))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL + "/movie")
	for indexFirst, want := range map[bool][]byte{true: rearranged, false: file} {
		renderer := media.Capabilities{NativePlaybackTrial: true, Formats: []media.FormatSupport{{
			Transport: media.TransportMP4, IndexFirst: indexFirst,
			Video: media.VideoSupport{Codec: media.CodecH264}, Audio: media.AudioSupport{Codec: media.CodecAAC, MaxChannels: 2},
		}}}
		dev := &lateReader{handedDevice: &handedDevice{fakeDevice: &fakeDevice{caps: renderer}}}
		cast := realCast(dev, "", "")
		cast.PreserveSource = true
		probe := &media.ProbeInfo{ContentType: media.MP4, VideoPresent: true, VideoCodec: media.CodecH264, VideoBitDepth: 8, VideoHeight: 240,
			AudioPresent: true, AudioCodec: media.CodecAAC, AudioChannels: 2, AudioSampleRate: 44100}
		ctx, cancel := context.WithTimeout(t.Context(), castTimeout)
		err := castOnce(ctx, t, cast, &source.Stream{URL: u, ContentType: media.MP4, Probe: probe})
		cancel()
		if err != nil {
			t.Fatalf("index first %v: %v", indexFirst, err)
		}
		if !bytes.Equal(dev.read, want) {
			t.Errorf("index first %v: the renderer read %q, want %q", indexFirst, dev.read, want)
		}
	}
}
