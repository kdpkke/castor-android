package execute

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stupside/castor/services/mediaserver/internal/cast/playback"
	"github.com/stupside/castor/services/mediaserver/internal/cast/recovery"
	"github.com/stupside/castor/services/mediaserver/internal/media"
	"github.com/stupside/castor/services/mediaserver/internal/source"
)

// movedDevice is a device that plays on whatever it is handed, and fetches the start of each stream. Like a renderer
// polled for its transport state, it says the stream it played ended once it is handed another; it says it plays
// inTheMoved into each stream handed after the first, and nothing of the first.
type movedDevice struct {
	caps   media.Capabilities
	mu     sync.Mutex
	handed []playback.Request
	// fetched is the first bytes of each stream handed, as the device took them.
	fetched [][]byte
	more    chan struct{}
	// ended is closed once the stream handed last ends.
	ended chan struct{}
	// asked counts the times the device was asked where it plays since it was last handed a stream.
	asked int
	// stopped is a device castor stopped, which says nothing of where it plays until it is handed a stream.
	stopped bool
}

const inTheMoved = 3 * time.Second

func (d *movedDevice) Play(ctx context.Context, p playback.Request) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.URL.String(), nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	head := make([]byte, 16<<10)
	n, _ := io.ReadFull(resp.Body, head)
	d.mu.Lock()
	d.handed, d.fetched, d.asked, d.stopped = append(d.handed, p), append(d.fetched, head[:n]), 0, false
	if d.ended != nil {
		close(d.ended)
	}
	d.ended = make(chan struct{})
	d.mu.Unlock()
	d.more <- struct{}{}
	return nil
}

func (d *movedDevice) AwaitEnd(ctx context.Context) error {
	d.mu.Lock()
	ended := d.ended
	d.mu.Unlock()
	select {
	case <-ended:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func (d *movedDevice) Position(context.Context) (time.Duration, bool, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.asked++
	if len(d.handed) < 2 || d.stopped {
		return 0, false, false
	}
	return inTheMoved, false, true
}

// stop is castor stopping the device, as for a pause it has not got: like a renderer polled for its transport state,
// it says the stream it played ended.
func (d *movedDevice) stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ended != nil {
		close(d.ended)
		d.ended = nil
	}
	d.stopped = true
}

func (d *movedDevice) Pause(context.Context) error      { return nil }
func (d *movedDevice) Resume(context.Context) error     { return nil }
func (d *movedDevice) Capabilities() media.Capabilities { return d.caps }

// movableCast is a cast of 150s, its picture in codec, played to a device, whose attempt offers a mover; a native cast
// preserves the source.
type movableCast struct {
	dev    *movedDevice
	mover  recovery.Mover
	opened *atomic.Int32
	ran    chan struct{}
	out    recovery.Outcome
	cancel context.CancelFunc
}

func castMovable(t *testing.T, caps media.Capabilities, native bool, codec ...string) *movableCast {
	t.Helper()
	ffmpegPath, ffprobePath := requireFFmpegTools(t)
	long := generateFixture(t, ffmpegPath, "long.mp4", 150, append(append([]string{"-c:v"}, codec...), "-c:a", "aac", "-ac", "2"))
	c := &movableCast{dev: &movedDevice{caps: caps, more: make(chan struct{}, 4)}, opened: new(atomic.Int32), ran: make(chan struct{})}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.opened.Add(1)
		http.ServeFile(w, r, long)
	}))
	t.Cleanup(server.Close)
	origin := fixtureOrigin{server: server, path: "/video.mp4", contentType: media.MP4}
	stream := resolved(t, ffprobePath, origin.stream())
	cast := realCast(c.dev, ffmpegPath, ffprobePath)
	cast.PreserveSource = native
	program := programFromStream(t, stream)
	movers := make(chan recovery.Mover, 1)
	ctx, cancel := context.WithTimeout(t.Context(), castTimeout)
	c.cancel = cancel
	go func() {
		c.out = cast.Run(ctx, recovery.Attempt{
			Try: 1, Program: program, Origin: source.Origin{Duration: 150 * time.Second},
			Fetch: sourceFetchPlan(t, program, testReadDeadline), Movers: movers,
		})
		close(c.ran)
	}()
	t.Cleanup(func() { cancel(); <-c.ran })
	select {
	case c.mover = <-movers:
	case <-time.After(10 * time.Second):
		t.Fatal("the attempt offered no mover")
	}
	return c
}

// handed waits for the device to be handed its n-th stream.
func (c *movableCast) handed(t *testing.T, n int) playback.Request {
	t.Helper()
	select {
	case <-c.dev.more:
	case <-c.ran:
		t.Fatalf("the cast ended before the device was handed stream %d: %v", n, c.out.Err)
	case <-time.After(20 * time.Second):
		t.Fatalf("the device was handed no stream %d in 20s", n)
	}
	c.dev.mu.Lock()
	defer c.dev.mu.Unlock()
	if len(c.dev.handed) != n || len(c.dev.fetched[n-1]) == 0 {
		t.Fatalf("the device was handed %d streams, the last %d bytes long; want stream %d, which it fetched", len(c.dev.handed), len(c.dev.fetched[len(c.dev.fetched)-1]), n)
	}
	return c.dev.handed[n-1]
}

// The Gigaset's seeks of ten seconds that each took six: every seek started another attempt, which read the source
// again from there and waited on that read. Within what the read of a speaker's cast holds, the attempt that plays
// makes the stream again from there itself, and hands the speaker that stream at once: the source is not read again.
func TestASpeakerMovedWithinWhatItsReadHoldsIsHandedTheStreamFromThere(t *testing.T) {
	c := castMovable(t, speaker, true, "mpeg4")
	first := c.handed(t, 1)
	if c.mover(149*time.Second, false, func() { t.Error("a move the read does not hold left the stream") }) {
		t.Fatal("a move to where the read has not got was taken")
	}

	// The read's first burst soon holds the first 40s.
	left := 0
	deadline := time.Now().Add(20 * time.Second)
	for !c.mover(40*time.Second, false, func() { left++ }) {
		if time.Now().After(deadline) {
			t.Fatal("a move to 40s, within what the read soon holds, was never taken")
		}
		time.Sleep(200 * time.Millisecond)
	}
	read := c.opened.Load()
	moved := c.handed(t, 2)
	if left != 1 {
		t.Errorf("the stream was left %d times for one move, want once", left)
	}
	if moved.Begins < 39*time.Second || moved.Begins > 40*time.Second {
		t.Errorf("the speaker was handed a stream beginning at %s, want the frame at or just before 40s", moved.Begins)
	}
	if moved.URL.Path != first.URL.Path || moved.URL.Query().Get("moved") != "1" {
		t.Errorf("the moved stream is at %s, want the first's path %s told apart by its query", moved.URL, first.URL.Path)
	}
	served, ok := moved.Stream.(playback.Served)
	if !ok || first.Stream.Length() != 150*time.Second || served.Length() != first.Stream.Length()-moved.Begins {
		t.Errorf("the moved stream is %#v, want a served one that runs from where it begins to the media's end", moved.Stream)
	}
	c.dev.mu.Lock()
	again := bytes.Equal(c.dev.fetched[0], c.dev.fetched[1])
	c.dev.mu.Unlock()
	if again {
		t.Error("the moved stream starts with the bytes the first did, want it served from where the viewer moved the cast")
	}

	// Seeks taken while a move is under way wait for it, the last of them replacing those before. The move to 40s, which
	// handed its stream, has ended by now.
	time.Sleep(500 * time.Millisecond)
	for _, at := range []time.Duration{50 * time.Second, 20 * time.Second, 30 * time.Second} {
		if !c.mover(at, false, func() {}) {
			t.Fatalf("a move to %s, within what the read holds, was not taken", at)
		}
	}
	if begins := c.handed(t, 3).Begins; begins < 49*time.Second || begins > 50*time.Second {
		t.Errorf("the move under way handed a stream beginning at %s, want 50s", begins)
	}
	last := c.handed(t, 4).Begins
	if last < 29*time.Second || last > 30*time.Second {
		t.Errorf("the seeks taken meanwhile handed a stream beginning at %s, want the last, 30s", last)
	}
	time.Sleep(time.Second)
	c.dev.mu.Lock()
	streams := len(c.dev.handed)
	c.dev.mu.Unlock()
	if streams != 4 {
		t.Errorf("the speaker was handed %d streams, want 4: the seek to 20s was replaced before it was made", streams)
	}
	if now := c.opened.Load(); now != read {
		t.Errorf("the origin was opened %d more times after the move, want the source not read again", now-read)
	}
	select {
	case <-c.ran:
		t.Fatalf("the cast ended after the move: %v", c.out.Err)
	default:
	}

	// Where the attempt got to is where the speaker plays in the moved stream, from where that stream begins: a cast
	// carried on from it resumes there, not at the start of the media nor twice as far in.
	deadline = time.Now().Add(15 * time.Second)
	for {
		c.dev.mu.Lock()
		asked := c.dev.asked
		c.dev.mu.Unlock()
		if asked > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the speaker was never asked where it plays the moved stream")
		}
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(500 * time.Millisecond)
	c.cancel()
	<-c.ran
	reached, placed := c.out.Evidence.Vitals.Reached()
	if want := last + inTheMoved; !placed || reached < want || reached > want+time.Second {
		t.Errorf("the attempt reached %s (placed %t), want %s: where the speaker plays in the stream that begins at %s", reached, placed, want, last)
	}
}

// The Gigaset's pause, which it has not got: castor stopped it, and the resume started another attempt that read the
// source again from where the viewer paused, which a slow source took half a minute to answer. Within what the read of
// a speaker's cast holds, the attempt that plays keeps its read while the viewer holds the cast, hears nothing of the
// speaker castor stopped, and hands it the stream from there once the viewer resumes.
func TestASpeakerPausedWithinWhatItsReadHoldsResumesFromThatRead(t *testing.T) {
	c := castMovable(t, speaker, true, "mpeg4")
	c.handed(t, 1)
	left := 0
	deadline := time.Now().Add(20 * time.Second)
	for !c.mover(40*time.Second, true, func() { left++ }) {
		if time.Now().After(deadline) {
			t.Fatal("a pause at 40s, within what the read soon holds, was never taken")
		}
		time.Sleep(200 * time.Millisecond)
	}
	read := c.opened.Load()
	c.dev.stop()
	time.Sleep(2 * time.Second)
	c.dev.mu.Lock()
	streams := len(c.dev.handed)
	c.dev.mu.Unlock()
	if streams != 1 || left != 1 {
		t.Fatalf("the paused speaker was handed %d streams and left its stream %d times; want it left once and handed nothing", streams, left)
	}
	select {
	case <-c.ran:
		t.Fatalf("the attempt ended while the viewer held the cast: %v", c.out.Err)
	default:
	}

	if !c.mover(40*time.Second, false, func() { left++ }) {
		t.Fatal("the resume at 40s, within what the read holds, was not taken")
	}
	if begins := c.handed(t, 2).Begins; begins < 39*time.Second || begins > 40*time.Second {
		t.Errorf("the resumed speaker was handed a stream beginning at %s, want the frame at or just before 40s", begins)
	}
	if now := c.opened.Load(); now != read {
		t.Errorf("the origin was opened %d more times for the resume, want the source not read again", now-read)
	}
	time.Sleep(time.Second)
	select {
	case <-c.ran:
		t.Fatalf("the cast ended after the resume: %v", c.out.Err)
	default:
	}
}

// A cast with a picture is not made again by the attempt that plays: only a speaker's stream is, as one encoder makes
// it over the read's buffer.
func TestACastWithAPictureIsNotMovedWithinWhatItsReadHolds(t *testing.T) {
	// A renderer that fetches MP4 alone is served a stream one encoder makes over the read, as a speaker is.
	mp4 := media.Capabilities{Formats: []media.FormatSupport{{Transport: media.TransportMP4, Video: media.VideoSupport{Codec: media.CodecH264}, Audio: media.AudioSupport{Codec: media.CodecAAC, MaxChannels: 2}}}}
	c := castMovable(t, mp4, false, "libx264", "-preset", "ultrafast")
	c.handed(t, 1)
	time.Sleep(3 * time.Second)
	for range 5 {
		if c.mover(40*time.Second, false, func() { t.Error("a move refused left the stream") }) {
			t.Fatal("a cast with a picture was moved within what its read holds")
		}
		time.Sleep(200 * time.Millisecond)
	}
}
