package dlna

import (
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/huin/goupnp"
	"github.com/huin/goupnp/soap"
)

// pickyRenderer refuses to seek while paused, as LG's does, and records what it was asked.
func pickyRenderer(actions *[]string, file bool) *session {
	state := "PAUSED_PLAYBACK"
	client := soap.NewSOAPClient(url.URL{Scheme: "http", Host: "192.0.2.10", Path: "/control"})
	client.HTTPClient.Transport = actionTransport(func(r *http.Request) (*http.Response, error) {
		var action string
		for name, values := range r.Header {
			if strings.EqualFold(name, "SOAPAction") && len(values) > 0 {
				action = strings.Split(strings.Trim(values[0], `"`), "#")[1]
			}
		}
		*actions = append(*actions, action)
		var answer string
		switch action {
		case "Seek":
			if state == "PAUSED_PLAYBACK" {
				body := `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><faultcode>s:Client</faultcode><faultstring>UPnPError</faultstring><detail><UPnPError xmlns="urn:schemas-upnp-org:control-1-0"><errorCode>501</errorCode><errorDescription>Action Failed</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`
				return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}, nil
			}
		case "Play":
			state = "PLAYING"
		case "Pause":
			state = "PAUSED_PLAYBACK"
		case "GetTransportInfo":
			answer = "<CurrentTransportState>" + state + "</CurrentTransportState><CurrentTransportStatus>OK</CurrentTransportStatus>"
		}
		body := `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:` + action + `Response xmlns:u="urn:schemas-upnp-org:service:AVTransport:1">` + answer + `</u:` + action + `Response></s:Body></s:Envelope>`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	s := &session{transport: goupnp.ServiceClient{SOAPClient: client, Service: &goupnp.Service{ServiceType: "urn:schemas-upnp-org:service:AVTransport:1"}}}
	s.played.Store(&handed{seekable: true, file: file})
	return s
}

func TestAPausedFileIsSoughtWhileItPlaysAndHeldAgain(t *testing.T) {
	var actions []string
	s := pickyRenderer(&actions, true)
	if err := s.Seek(t.Context(), 80*time.Second); err != nil {
		t.Fatalf("Seek() = %v; actions %v", err, actions)
	}
	if want := []string{"Seek", "GetTransportInfo", "Play", "GetTransportInfo", "Seek", "Pause"}; !slices.Equal(actions, want) {
		t.Fatalf("actions %v, want %v", actions, want)
	}
}

// busyRenderer refuses with 701 as many seeks as refusals, in the state it says it is in, and records what it was asked.
func busyRenderer(actions *[]string, refusals int, states ...string) *session {
	client := soap.NewSOAPClient(url.URL{Scheme: "http", Host: "192.0.2.10", Path: "/control"})
	client.HTTPClient.Transport = actionTransport(func(r *http.Request) (*http.Response, error) {
		var action string
		for name, values := range r.Header {
			if strings.EqualFold(name, "SOAPAction") && len(values) > 0 {
				action = strings.Split(strings.Trim(values[0], `"`), "#")[1]
			}
		}
		*actions = append(*actions, action)
		var answer string
		switch action {
		case "Seek":
			if refusals > 0 {
				refusals--
				body := `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><faultcode>s:Client</faultcode><faultstring>UPnPError</faultstring><detail><UPnPError xmlns="urn:schemas-upnp-org:control-1-0"><errorCode>701</errorCode><errorDescription>Transition not available</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`
				return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}, nil
			}
		case "GetTransportInfo":
			answer = "<CurrentTransportState>" + states[0] + "</CurrentTransportState><CurrentTransportStatus>OK</CurrentTransportStatus>"
			if len(states) > 1 {
				states = states[1:]
			}
		}
		body := `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:` + action + `Response xmlns:u="urn:schemas-upnp-org:service:AVTransport:1">` + answer + `</u:` + action + `Response></s:Body></s:Envelope>`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	s := &session{transport: goupnp.ServiceClient{RootDevice: &goupnp.RootDevice{}, SOAPClient: client, Service: &goupnp.Service{ServiceType: "urn:schemas-upnp-org:service:AVTransport:1"}}}
	s.played.Store(&handed{seekable: true, file: true})
	return s
}

func TestASeekRefusedWhileTheRendererSettlesIsAskedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, tt := range []struct {
			name     string
			refusals int
			states   []string
			// least and most are how many seeks it is sent: the last retry falls as the time for them ends.
			least, most int
			within      time.Duration
			refused     bool
		}{
			{"taken once it plays again", 1, []string{"PLAYING"}, 2, 2, time.Second, false},
			{"not asked while it still moves", 1, []string{"TRANSITIONING", "TRANSITIONING", "PLAYING"}, 2, 2, 2 * time.Second, false},
			{"a held renderer too", 2, []string{"PAUSED_PLAYBACK"}, 3, 3, 2 * time.Second, false},
			{"one that loads for fifteen seconds", 1, append(slices.Repeat([]string{"TRANSITIONING"}, 30), "PLAYING"), 2, 2, 16 * time.Second, false},
			{"one that never stops loading", 1, []string{"TRANSITIONING"}, 1, 1, seekPatience, true},
			{"one that never takes it", 100, []string{"PLAYING"}, 12, 13, seekRetryFor, true},
			{"one that holds no stream", 100, []string{"STOPPED"}, 1, 1, time.Second, true},
		} {
			var actions []string
			s := busyRenderer(&actions, tt.refusals, tt.states...)
			started := time.Now()
			err := s.Seek(t.Context(), 80*time.Second)
			if refused := upnpError(err, transitionUnavailable); refused != tt.refused || err != nil && !refused {
				t.Errorf("%s: Seek() = %v, want refused %t", tt.name, err, tt.refused)
			}
			seeks := 0
			for _, action := range actions {
				if action == "Seek" {
					seeks++
				}
			}
			if seeks < tt.least || seeks > tt.most {
				t.Errorf("%s: %d seeks in %v, want %d to %d", tt.name, seeks, actions, tt.least, tt.most)
			}
			if took := time.Since(started); took > tt.within {
				t.Errorf("%s: answered after %v, want within %v", tt.name, took, tt.within)
			}
		}
	})
}

// A UE50RU7170 answers a seek once its picture is back, 8.7 s later or more. Cut off at ten, it had already been reading its
// file from there for eight.
func TestASeekTheRendererIsSlowToAnswerIsWaitedOut(t *testing.T) {
	for _, tt := range []struct {
		name string
		// answers is when it answers the seek, there when it plays from the position asked, and before what it says until then.
		answers, there time.Duration
		before         string
		took           time.Duration
		fails          bool
	}{
		{name: "answered late", answers: 18 * time.Second, there: 18 * time.Second, before: "TRANSITIONING", took: 18 * time.Second},
		{name: "never answered, though it plays from there", answers: time.Hour, there: 14500 * time.Millisecond, before: "TRANSITIONING", took: 15 * time.Second},
		{name: "never answered, and playing on where it was", answers: time.Hour, there: time.Hour, before: "PLAYING", took: seekPatience, fails: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				began := time.Now()
				var seeks atomic.Int32
				s := renderer(func(action string) string {
					moved := time.Since(began) >= tt.there
					switch action {
					case "Seek":
						seeks.Add(1)
						time.Sleep(tt.answers)
					case "GetTransportInfo":
						state := tt.before
						if moved {
							state = "PLAYING"
						}
						return "<CurrentTransportState>" + state + "</CurrentTransportState><CurrentTransportStatus>OK</CurrentTransportStatus>"
					case "GetPositionInfo":
						if moved {
							return "<RelTime>0:20:00</RelTime>"
						}
						return "<RelTime>0:01:00</RelTime>"
					}
					return ""
				})
				abandonable(s)
				s.played.Store(&handed{seekable: true, file: true})
				err := s.Seek(t.Context(), 20*time.Minute)
				if took := time.Since(began); (err != nil) != tt.fails || took != tt.took || seeks.Load() != 1 {
					t.Errorf("Seek() = %v after %v and %d requests, want it failed: %t after %v and one", err, took, seeks.Load(), tt.fails, tt.took)
				}
				time.Sleep(2 * time.Hour)
			})
		})
	}
}

func TestAPausedStreamCastorMakesIsNotPlayedToSeek(t *testing.T) {
	var actions []string
	s := pickyRenderer(&actions, false)
	if err := s.Seek(t.Context(), 80*time.Second); err == nil {
		t.Fatal("Seek() succeeded on a renderer that refused it")
	}
	if slices.Contains(actions, "Play") {
		t.Fatalf("actions %v: a stream castor makes was played to seek it", actions)
	}
}
