package execute

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stupside/castor/services/mediaserver/internal/cast/playback"
	"github.com/stupside/castor/services/mediaserver/internal/media"
	"github.com/stupside/castor/services/mediaserver/internal/probe"
	"github.com/stupside/castor/services/mediaserver/internal/source"
)

// resolved is a link as the app's resolution leaves it: measured by ffprobe as resolution opens it, the measurement
// bound to the program it read. A phone video is measured with its picture, which its program then requires and a
// speaker is still sent none of.
func resolved(t *testing.T, ffprobePath string, s *source.Stream) *source.Stream {
	t.Helper()
	info, _, err := probe.FFprobe(ffprobePath).Link(probe.Link{URL: s.URL}, time.Minute).Probe(t.Context())
	if err != nil {
		t.Fatalf("measuring %s as resolution does: %v", s.URL, err)
	}
	s.ContentType = s.MeasuredContentType(info)
	program, err := source.ProgramFor(s)
	if err != nil {
		t.Fatal(err)
	}
	observed := media.Observe(program, info)
	s.Probe, s.Observation = &info, &observed
	return s
}

// speaker is a smart speaker that lists ADTS AAC alone.
var speaker = media.Capabilities{Formats: []media.FormatSupport{{Transport: media.TransportADTS, Audio: media.AudioSupport{Codec: media.CodecAAC, MaxChannels: 2}}}}

// The Native cast that failed with [rotated]: a phone's rotated video handed to a smart speaker that lists ADTS AAC
// alone is cast as its sound, copied, which is all the speaker is served; an Optimized cast is served the same.
func TestARotatedVideoCastNativeToASpeakerPlaysItsSound(t *testing.T) {
	for _, native := range []bool{true, false} {
		t.Run(map[bool]string{true: "native", false: "optimized"}[native], func(t *testing.T) { castToASpeaker(t, native) })
	}
}

func castToASpeaker(t *testing.T, native bool) {
	ffmpegPath, ffprobePath := requireFFmpegTools(t)
	plain := generateFixture(t, ffmpegPath, "plain.mp4", 1, []string{"-c:v", "mpeg4", "-c:a", "aac", "-ac", "2"})
	rotated := filepath.Join(t.TempDir(), "rotated.mp4")
	if out, err := exec.CommandContext(t.Context(), ffmpegPath, "-hide_banner", "-loglevel", "error", "-y",
		"-display_rotation", "90", "-i", plain, "-c", "copy", rotated).CombinedOutput(); err != nil {
		t.Fatalf("rotating %s: %v\n%s", plain, err, out)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, rotated) }))
	t.Cleanup(server.Close)
	origin := fixtureOrigin{server: server, path: "/video.mp4", contentType: media.MP4}

	dev := &fakeDevice{caps: speaker, drain: true}
	cast := realCast(dev, ffmpegPath, ffprobePath)
	cast.PreserveSource = native
	ctx, cancel := context.WithTimeout(t.Context(), castTimeout)
	defer cancel()
	stream := resolved(t, ffprobePath, origin.stream())
	if stream.Probe.VideoRotation == 0 {
		t.Fatal("the rotated fixture was measured unrotated")
	}
	if err := castOnce(ctx, t, cast, stream); err != nil {
		t.Fatalf("casting a rotated video to a speaker: %v", err)
	}
	if served, ok := dev.handed.Stream.(playback.Served); !ok || served.ContentType != media.ADTS {
		t.Errorf("the speaker was handed %#v, want a served ADTS stream", dev.handed.Stream)
	}
	got := filepath.Join(t.TempDir(), "served.aac")
	if err := os.WriteFile(got, dev.served, 0o600); err != nil {
		t.Fatal(err)
	}
	probed, err := exec.CommandContext(t.Context(), ffprobePath, "-v", "error",
		"-show_entries", "stream=codec_type,codec_name", "-of", "csv=p=0", got).Output()
	if err != nil {
		t.Fatalf("ffprobe of the %d bytes served: %v", len(dev.served), err)
	}
	if streams := strings.Fields(string(probed)); len(streams) != 1 || streams[0] != "aac,audio" {
		t.Errorf("the speaker was served streams %q, want the AAC sound alone", streams)
	}
}

// signalling is a device that says when it is handed its stream.
type signalling struct {
	*fakeDevice
	once   sync.Once
	played chan struct{}
}

func (d *signalling) Play(ctx context.Context, p playback.Request) error {
	d.once.Do(func() { close(d.played) })
	return d.fakeDevice.Play(ctx, p)
}

// The speaker's cast that never sounded: its buffer, of sound alone, held no picture to count, so the cast waited on
// the read's end before handing the speaker anything. Longer than the read's first burst, the source is still being
// read when the buffer holds a cushion, and the speaker is handed its stream then.
func TestASpeakerIsHandedItsSoundOnceTheBufferHoldsACushion(t *testing.T) {
	ffmpegPath, ffprobePath := requireFFmpegTools(t)
	long := generateFixture(t, ffmpegPath, "long.mp4", 150, []string{"-c:v", "mpeg4", "-c:a", "aac", "-ac", "2"})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, long) }))
	t.Cleanup(server.Close)
	origin := fixtureOrigin{server: server, path: "/video.mp4", contentType: media.MP4}
	stream := resolved(t, ffprobePath, origin.stream())
	dev := &signalling{fakeDevice: &fakeDevice{caps: speaker}, played: make(chan struct{})}
	cast := realCast(dev, ffmpegPath, ffprobePath)
	cast.PreserveSource = true
	ctx, cancel := context.WithCancel(t.Context())
	var failed error
	ran := make(chan struct{})
	go func() { failed = castOnce(ctx, t, cast, stream); close(ran) }()
	defer func() { cancel(); <-ran }()
	select {
	case <-dev.played:
	case <-ran:
		t.Fatalf("the cast ended before the speaker was handed anything: %v", failed)
	case <-time.After(20 * time.Second):
		t.Fatal("the speaker was handed nothing in 20s while its sound was being read")
	}
}

// The speaker's cast of a link that waited 28s: the origin took 9s to answer each opening, and the read's buffer
// opened the link to measure it once more after resolution had. Measured at resolution, the link is opened again by
// the read alone, which ffmpeg does: ffprobe does not open it.
func TestASpeakerCastOfAResolvedLinkDoesNotMeasureItAgain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("counts ffprobe's openings through a shell script")
	}
	ffmpegPath, ffprobePath := requireFFmpegTools(t)
	plain := generateFixture(t, ffmpegPath, "plain.mp4", 1, []string{"-c:v", "mpeg4", "-c:a", "aac", "-ac", "2"})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, plain) }))
	t.Cleanup(server.Close)
	origin := fixtureOrigin{server: server, path: "/video.mp4", contentType: media.MP4}
	stream := resolved(t, ffprobePath, origin.stream())

	// Each opening ffprobe makes from here on is written down.
	dir := t.TempDir()
	opened, counting := filepath.Join(dir, "opened"), filepath.Join(dir, "ffprobe")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + opened + "'\nexec '" + ffprobePath + "' \"$@\"\n"
	if err := os.WriteFile(counting, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	dev := &fakeDevice{caps: speaker, drain: true}
	cast := realCast(dev, ffmpegPath, counting)
	cast.PreserveSource = true
	ctx, cancel := context.WithTimeout(t.Context(), castTimeout)
	defer cancel()
	if err := castOnce(ctx, t, cast, stream); err != nil {
		t.Fatalf("casting a resolved link to a speaker: %v", err)
	}
	if len(dev.served) == 0 {
		t.Fatal("the speaker was served nothing")
	}
	calls, err := os.ReadFile(opened)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if n := strings.Count(string(calls), server.URL); n != 0 {
		t.Errorf("ffprobe opened the link %d time(s) after resolution had measured it:\n%s", n, calls)
	}
}
