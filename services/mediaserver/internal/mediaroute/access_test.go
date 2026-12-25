package mediaroute

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// A renderer's refusal is read from what it asked for and what it was answered, which no output logged on its own.
func TestEveryRequestOfADeviceIsLoggedWithWhatItWasAnswered(t *testing.T) {
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	d := NewPublisher(&url.URL{Scheme: "http", Host: "media.test"})
	pub, err := d.Publish(t.Context(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		w.Header().Set("transferMode.dlna.org", "Streaming")
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte("payload"))
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer pub.Close()
	get := httptest.NewRequest(http.MethodGet, pub.URL("stream.ts").String(), nil)
	get.Header.Set("User-Agent", "Neptune/1.1.3")
	get.Header.Set("TimeSeekRange.dlna.org", "npt=0:02:12.000-")
	get.Header.Set("getcontentFeatures.dlna.org", "1")
	d.ServeHTTP(httptest.NewRecorder(), get)
	unknown := httptest.NewRequest(http.MethodHead, "http://media.test/media/not-a-cast/stream.ts", nil)
	d.ServeHTTP(httptest.NewRecorder(), unknown)

	out := logged.String()
	for _, want := range []string{
		`msg="media answered" method=GET file=/stream.ts`, `user_agent=Neptune/1.1.3`, `time_seek="npt=0:02:12.000-"`,
		`status=200`, `headers.Content-Type=video/mp2t`, `headers.transferMode.dlna.org=Streaming`,
		`asked.getcontentFeatures.dlna.org=1`,
		`msg="media request ended" method=GET file=/stream.ts`, `bytes=7`,
		`msg="a device asked for media no cast publishes" method=HEAD file=stream.ts`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
	if id := strings.Split(strings.TrimPrefix(pub.URL("").Path, "/media/"), "/")[0]; strings.Contains(out, id) {
		t.Errorf("log names the publication's capability id %q:\n%s", id, out)
	}
	if strings.Contains(out, "not-a-cast") {
		t.Errorf("log names an unknown capability id:\n%s", out)
	}
}
