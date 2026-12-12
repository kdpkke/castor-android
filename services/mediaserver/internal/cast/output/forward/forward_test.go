package forward

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTheDeviceSeeksWhatTheOriginServes(t *testing.T) {
	file := bytes.Repeat([]byte("castor"), 1000)
	var asked http.Header
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			asked = r.Header.Clone()
		}
		switch r.URL.Path {
		case "/movie":
			w.Header().Set("Content-Type", "application/octet-stream")
			http.ServeContent(w, r, "movie", time.Time{}, bytes.NewReader(file))
		case "/broken":
			http.Error(w, "upstream down", http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	defer origin.Close()
	at := func(path string) *url.URL { u, _ := url.Parse(origin.URL + path); return u }
	served := map[string]string{"Accept-Ranges": "none", "transferMode.dlna.org": "Streaming"}
	headers := http.Header{"Referer": {"https://player.example/"}}
	device := httptest.NewServer(Handler(origin.Client(), at("/movie"), headers, "video/x-matroska", served))
	defer device.Close()

	req, _ := http.NewRequest(http.MethodGet, device.URL, nil)
	req.Header.Set("Range", "bytes=6-11")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(body) != "castor" {
		t.Fatalf("status %d body %q, want 206 with the origin's bytes 6-11", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Content-Range"); got != "bytes 6-11/6000" {
		t.Errorf("Content-Range = %q, want the origin's", got)
	}
	if resp.Header.Get("Accept-Ranges") != "bytes" || resp.Header.Get("transferMode.dlna.org") != "Streaming" {
		t.Errorf("the origin's range support must replace the served default, beside the device's own headers: %v", resp.Header)
	}
	if resp.Header.Get("Content-Type") != "video/x-matroska" {
		t.Errorf("Content-Type = %q, want the container the device was told", resp.Header.Get("Content-Type"))
	}
	if asked.Get("Referer") != "https://player.example/" || asked.Get("Range") != "bytes=6-11" {
		t.Errorf("the origin must get the source's headers and the device's range, got %v", asked)
	}

	head, err := http.Head(device.URL)
	if err != nil {
		t.Fatal(err)
	}
	head.Body.Close()
	if head.StatusCode != http.StatusOK || head.ContentLength != int64(len(file)) {
		t.Errorf("HEAD status %d length %d, want the whole file's", head.StatusCode, head.ContentLength)
	}

	for path, want := range map[string]int{"/missing": http.StatusNotFound, "/broken": http.StatusBadGateway} {
		failing := httptest.NewServer(Handler(origin.Client(), at(path), nil, "video/mp4", nil))
		resp, err := http.Get(failing.URL)
		failing.Close()
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("origin path %s answered %d to the device, want %d", path, resp.StatusCode, want)
		}
	}
}

// ranged asks the device's server for one range and returns what it answered.
func ranged(t *testing.T, at, span string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, at, nil)
	req.Header.Set("Range", "bytes="+span)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func TestASourceThatMovedIsReadWhereItMovedToUntilThatAddressFails(t *testing.T) {
	file := bytes.Repeat([]byte("castor"), 1000)
	var expired atomic.Bool
	var cookies atomic.Int32
	moved := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" {
			cookies.Add(1)
		}
		if r.URL.Path == "/signed" && expired.Load() {
			http.Error(w, "expired", http.StatusForbidden)
			return
		}
		http.ServeContent(w, r, "movie", time.Time{}, bytes.NewReader(file))
	}))
	defer moved.Close()
	// Another host than the source's, as a CDN is: the source's credentials are not handed to it.
	elsewhere := strings.Replace(moved.URL, "127.0.0.1", "localhost", 1)
	var redirects atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirects.Add(1)
		to := "/signed"
		if expired.Load() {
			to = "/renewed"
		}
		http.Redirect(w, r, elsewhere+to, http.StatusFound)
	}))
	defer source.Close()
	at, _ := url.Parse(source.URL + "/movie")
	headers := http.Header{"Cookie": {"session=secret"}, "Referer": {"https://player.example/"}}
	device := httptest.NewServer(Handler(&http.Client{Transport: Transport()}, at, headers, "video/mp4", nil))
	defer device.Close()

	for _, span := range []string{"6-11", "12-17", "18-23"} {
		if status, body := ranged(t, device.URL, span); status != http.StatusPartialContent || body != "castor" {
			t.Fatalf("range %s: %d %q, want the origin's bytes", span, status, body)
		}
	}
	if n := redirects.Load(); n != 1 {
		t.Errorf("the source redirected %d times for three ranges, want once: later ranges go where it moved to", n)
	}
	expired.Store(true)
	if status, body := ranged(t, device.URL, "24-29"); status != http.StatusPartialContent || body != "castor" {
		t.Fatalf("after the address expired: %d %q, want the source asked again", status, body)
	}
	if n := redirects.Load(); n != 2 {
		t.Errorf("the source redirected %d times, want once more after the address it moved to failed", n)
	}
	if n := cookies.Load(); n != 0 {
		t.Errorf("the source's cookie reached another host %d times", n)
	}
}

type served struct{}

func TestTheRangeAfterASeekFindsAConnectionToTheOriginReady(t *testing.T) {
	var heads atomic.Int32
	// Whether each GET came on a connection that had served a request before.
	reused := make(chan bool, 8)
	origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		before := r.Context().Value(served{}).(*atomic.Int32).Add(1) > 1
		if r.Method == http.MethodHead {
			heads.Add(1)
			w.Header().Set("Content-Length", "1073741824")
			return
		}
		reused <- before
		// A long file, sent until the reader leaves, as a device does when it seeks.
		w.Header().Set("Content-Length", "1073741824")
		chunk := make([]byte, 32<<10)
		for range 1 << 15 {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	origin.Config.ConnContext = func(ctx context.Context, _ net.Conn) context.Context {
		return context.WithValue(ctx, served{}, new(atomic.Int32))
	}
	origin.Start()
	defer origin.Close()
	at, _ := url.Parse(origin.URL + "/movie")
	device := httptest.NewServer(Handler(&http.Client{Transport: Transport()}, at, nil, "video/mp4", nil))
	defer device.Close()

	resp, err := http.Get(device.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(resp.Body, make([]byte, 1024)); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); heads.Load() == 0 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	if <-reused {
		t.Fatal("the first range found a connection to the origin already")
	}
	// The device seeks: it leaves this range and asks for another.
	resp.Body.Close()
	next, err := http.Get(device.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(next.Body, make([]byte, 1024)); err != nil {
		t.Fatal(err)
	}
	next.Body.Close()
	if !<-reused {
		t.Error("the range after the seek opened a new connection to the origin, want the one kept ready")
	}
}

func TestNameKeepsTheExtensionRenderersSniff(t *testing.T) {
	if Name("video/x-matroska") != "source.mkv" || Name("video/mp4") != "source.mp4" || Name("application/octet-stream") != "source" {
		t.Fatal("unexpected forwarded source names")
	}
}

func TestRedirectAnswersHeadAndHandsTheSignedURLToTheRenderer(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead {
			t.Errorf("origin got %s from the helper, want only HEAD", r.Method)
		}
		w.Header().Set("Content-Length", "12345")
		w.Header().Set("Accept-Ranges", "bytes")
	}))
	defer origin.Close()
	source, _ := url.Parse(origin.URL + "/file?token=test&filename=a%2Bb.mp4")
	redirect := Redirect(origin.Client(), source, "video/mp4", nil)
	head := httptest.NewRecorder()
	redirect.ServeHTTP(head, httptest.NewRequest(http.MethodHead, "/source.mp4", nil))
	if head.Code != http.StatusOK || head.Header().Get("Content-Length") != "12345" || head.Header().Get("Content-Type") != "video/mp4" || head.Header().Get("Accept-Ranges") != "bytes" || head.Body.Len() != 0 {
		t.Fatalf("HEAD: status %d, headers %v, body length %d", head.Code, head.Header(), head.Body.Len())
	}
	request := httptest.NewRequest(http.MethodGet, "/source.mp4?url=ignored", nil)
	request.Header.Set("Range", "bytes=10-20")
	get := httptest.NewRecorder()
	redirect.ServeHTTP(get, request)
	if get.Code != http.StatusFound || get.Header().Get("Location") != source.String() || get.Header().Get("Cache-Control") != "no-store" || get.Body.Len() != 0 {
		t.Fatalf("GET: status %d, headers %v, body length %d", get.Code, get.Header(), get.Body.Len())
	}
}
