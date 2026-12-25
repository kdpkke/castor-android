package dlna

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	mediav1 "github.com/stupside/castor/gen/castor/media/v1"

	"github.com/stupside/castor/services/apiserver/internal/device"
	"github.com/stupside/castor/services/apiserver/internal/device/devicetest"
)

// abandonable gives up on a scripted answer once its request does, as a real connection would.
func abandonable(s *session) {
	client := &s.transport.SOAPClient.HTTPClient
	answers := client.Transport
	client.Transport = actionTransport(func(r *http.Request) (*http.Response, error) {
		type answer struct {
			response *http.Response
			err      error
		}
		answered := make(chan answer, 1)
		go func() {
			response, err := answers.RoundTrip(r)
			answered <- answer{response, err}
		}()
		select {
		case a := <-answered:
			return a.response, a.err
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	})
}

// Android extension: a renderer that keeps Play unanswered, as LG webOS 5 does behind a prompt until OK is pressed.
func TestAPlayHeldByAPromptIsWaitedOut(t *testing.T) {
	const target = "http://192.0.2.1/stream"
	for _, tt := range []struct {
		name string
		// answers is when the renderer answers Play, plays when it reports the stream it holds playing.
		answers, plays time.Duration
		holds, status  string
		want           bool
		took           time.Duration
	}{
		{name: "answered once the viewer confirms", answers: 25 * time.Second, plays: time.Hour, holds: target, status: "OK", want: true, took: 25 * time.Second},
		{name: "plays the stream without ever answering", answers: time.Hour, plays: 20500 * time.Millisecond, holds: target, status: "OK", want: true, took: 21 * time.Second},
		{name: "an older stream plays behind the prompt", answers: time.Hour, holds: target + "-old", status: "OK"},
		{name: "plays the stream with an error", answers: time.Hour, holds: target, status: "ERROR_OCCURRED"},
		{name: "never confirmed", answers: time.Hour, plays: time.Hour, holds: target, status: "OK"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				started := time.Now()
				var plays atomic.Int32
				s := renderer(func(action string) string {
					switch action {
					case "Play":
						plays.Add(1)
						time.Sleep(tt.answers)
					case "GetTransportInfo":
						state := "STOPPED"
						if time.Since(started) >= tt.plays {
							state = "PLAYING"
						}
						return "<CurrentTransportState>" + state + "</CurrentTransportState><CurrentTransportStatus>" + tt.status + "</CurrentTransportStatus>"
					case "GetMediaInfo":
						return "<CurrentURI>" + tt.holds + "</CurrentURI>"
					}
					return ""
				})
				abandonable(s)
				s.patience = heldPlayPatience
				_, s.sinks = parseSinkProtocolInfo("http-get:*:video/mp2t:*")
				u, _ := url.Parse(target)
				err := s.Play(t.Context(), device.Playback{URL: u, Play: devicetest.Source(mediav1.Container_CONTAINER_MPEGTS)})
				took := time.Since(started)
				if (err == nil) != tt.want {
					t.Fatalf("Play() = %v after %v, want success %v", err, took, tt.want)
				}
				if n := plays.Load(); n != 1 {
					t.Errorf("sent Play %d times, want once", n)
				}
				if tt.want && took != tt.took || took > heldPlayPatience+2*actionTimeout {
					t.Errorf("Play took %v, want %v", took, tt.took)
				}
				// The renderer's own answer outlives the request castor gave up on.
				time.Sleep(time.Hour)
			})
		})
	}
}

func TestADirectOriginMustPlayBeforeItsHandoverSucceeds(t *testing.T) {
	const origin = "http://192.0.2.1/video.mp4"
	for _, tt := range []struct {
		name, state, status, holds string
		unanswered, want           bool
	}{
		{name: "playing", state: "PLAYING", status: "OK", holds: origin, want: true},
		{name: "playing with Play unanswered", state: "PLAYING", status: "OK", holds: origin, unanswered: true, want: true},
		{name: "origin refused", state: "STOPPED", status: "ERROR_OCCURRED", holds: origin},
		{name: "still buffering", state: "TRANSITIONING", status: "OK", holds: origin},
		{name: "another file plays", state: "PLAYING", status: "OK", holds: origin + "-old"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := renderer(func(action string) string {
					switch action {
					case "Play":
						if tt.unanswered {
							time.Sleep(time.Hour)
						}
					case "GetTransportInfo":
						return "<CurrentTransportState>" + tt.state + "</CurrentTransportState><CurrentTransportStatus>" + tt.status + "</CurrentTransportStatus>"
					case "GetMediaInfo":
						return "<CurrentURI>" + tt.holds + "</CurrentURI>"
					}
					return ""
				})
				abandonable(s)
				s.patience = heldPlayPatience
				_, s.sinks = parseSinkProtocolInfo("http-get:*:video/mp4:*")
				u, _ := url.Parse(origin)
				play := devicetest.Source(mediav1.Container_CONTAINER_MP4)
				play.GetSource().Direct = true
				if err := s.Play(t.Context(), device.Playback{URL: u, Play: play}); (err == nil) != tt.want {
					t.Fatalf("Play() = %v, want success %v", err, tt.want)
				}
				time.Sleep(2 * time.Hour)
			})
		})
	}
}

func TestAConnectedRendererIsGivenTimeToAnswerItsPrompt(t *testing.T) {
	tv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `<?xml version="1.0"?><root xmlns="urn:schemas-upnp-org:device-1-0"><device>
<deviceType>urn:schemas-upnp-org:device:MediaRenderer:1</deviceType><friendlyName>TV</friendlyName><serviceList><service>
<serviceType>urn:schemas-upnp-org:service:AVTransport:1</serviceType><serviceId>urn:upnp-org:serviceId:AVTransport</serviceId>
<SCPDURL>/scpd</SCPDURL><controlURL>/control</controlURL><eventSubURL>/event</eventSubURL></service></serviceList></device></root>`)
	}))
	defer tv.Close()
	dev, err := Family{}.Connect(t.Context(), device.Info{Address: tv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if got := dev.(*session).patience; got != heldPlayPatience {
		t.Errorf("a connected renderer is given %v to answer Play, want %v", got, heldPlayPatience)
	}
}
