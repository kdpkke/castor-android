// Package forward serves a device the source's own bytes, fetched from the origin per request, so the device seeks what the origin serves.
package forward

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

// Name is the path a forwarded source is published at, with the extension renderers sniff before they read a byte.
func Name(contentType string) string {
	if ext, ok := extensions[contentType]; ok {
		return "source" + ext
	}
	return "source"
}

var extensions = map[string]string{
	"video/x-matroska": ".mkv",
	"video/mp4":        ".mp4",
	"video/webm":       ".webm",
	"video/mp2t":       ".ts",
}

// Transport bounds the wait for the origin's answer only: a forwarded body streams for as long as the device reads.
func Transport() http.RoundTripper {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 30 * time.Second
	return t
}

// Handler answers GET and HEAD at one path with what source answers for the same byte range.
// served are the device's own response headers; the origin's range support and length override them.
// A device seeks by asking for another range: a source that redirected is asked where it moved to, until that address
// fails, and a connection to it is kept ready while the device reads, so a seek pays neither the redirect nor a new
// connection's handshake.
func Handler(client *http.Client, source *url.URL, headers http.Header, contentType string, served map[string]string) http.Handler {
	return handler(client, source, headers, contentType, served, false)
}

// Redirect answers HEAD with the origin's file metadata. GET goes to the fixed origin URL, including for byte ranges.
func Redirect(client *http.Client, source *url.URL, contentType string, served map[string]string) http.Handler {
	return handler(client, source, nil, contentType, served, true)
}

func handler(client *http.Client, source *url.URL, headers http.Header, contentType string, served map[string]string, redirect bool) http.Handler {
	o := &origin{client: client, source: source, headers: headers}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		// The full forward also works with origins that refuse HEAD, by dropping a GET body.
		method := http.MethodGet
		if redirect {
			if r.Method == http.MethodGet {
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("Location", source.String())
				w.WriteHeader(http.StatusFound)
				return
			}
			method = http.MethodHead
		}
		resp, err := o.fetch(r.Context(), method, r.Header.Get("Range"), !redirect)
		if errors.Is(err, errInvalidSource) {
			http.Error(w, "invalid source", http.StatusInternalServerError)
			return
		}
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				slog.WarnContext(r.Context(), "forward could not reach the source", "error", err)
			}
			http.Error(w, "source unreachable", http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		h := w.Header()
		for k, v := range served {
			h.Set(k, v)
		}
		h.Set("Content-Type", contentType)
		h.Del("Accept-Ranges")
		for _, k := range []string{"Accept-Ranges", "Content-Length", "Content-Range", "Last-Modified", "ETag"} {
			if v := resp.Header.Get(k); v != "" {
				h.Set(k, v)
			}
		}
		status := resp.StatusCode
		if status >= 500 {
			status = http.StatusBadGateway
		}
		w.WriteHeader(status)
		if r.Method == http.MethodHead || status >= 300 {
			return
		}
		o.warm()
		if _, err := io.Copy(w, resp.Body); err != nil && r.Context().Err() == nil {
			slog.InfoContext(r.Context(), "forward ended before the range did", "error", err)
		}
	})
}

var errInvalidSource = errors.New("invalid source")

// origin is where a forwarded source is read from: the source's own address, or the one it last redirected to.
type origin struct {
	client  *http.Client
	source  *url.URL
	headers http.Header
	moved   atomic.Pointer[url.URL]
	warming atomic.Bool
}

// fetch asks the origin for a range, or the whole file when ranged is empty. Following where the source moved, an
// address that fails, as a signed one that expired, is dropped and the source asked again.
func (o *origin) fetch(ctx context.Context, method, ranged string, follow bool) (*http.Response, error) {
	if at := o.moved.Load(); follow && at != nil {
		resp, err := o.do(ctx, method, at, ranged)
		if err == nil && resp.StatusCode < http.StatusBadRequest {
			return resp, nil
		}
		if err == nil {
			resp.Body.Close()
		}
		o.moved.CompareAndSwap(at, nil)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		slog.InfoContext(ctx, "the address the source moved to failed: asking the source again", "error", err)
	}
	resp, err := o.do(ctx, method, o.source, ranged)
	if err == nil && follow && resp.StatusCode < http.StatusMultipleChoices && resp.Request != nil && resp.Request.URL.String() != o.source.String() {
		o.moved.Store(resp.Request.URL)
	}
	return resp, err
}

func (o *origin) do(ctx context.Context, method string, at *url.URL, ranged string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, at.String(), nil)
	if err != nil {
		return nil, errInvalidSource
	}
	req.Header = o.headers.Clone()
	if req.Header == nil {
		req.Header = http.Header{}
	}
	// As Go's client follows a redirect: the source's credentials go to its own domain only.
	if !sameDomain(at, o.source) {
		for _, k := range []string{"Authorization", "Www-Authenticate", "Cookie", "Cookie2"} {
			req.Header.Del(k)
		}
	}
	if ranged != "" {
		req.Header.Set("Range", ranged)
	}
	return o.client.Do(req)
}

// sameDomain is whether at is the source's host or one of its subdomains.
func sameDomain(at, source *url.URL) bool {
	host, of := strings.ToLower(at.Hostname()), strings.ToLower(source.Hostname())
	return host == of || strings.HasSuffix(host, "."+of)
}

// warm opens a connection to the origin while the device reads a range. HTTP/1.1 cannot reuse the connection of a range
// the device left, so the range it asks for after a seek finds this one ready, with no handshake to wait for.
func (o *origin) warm() {
	if !o.warming.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer o.warming.Store(false)
		at := o.moved.Load()
		if at == nil {
			at = o.source
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if resp, err := o.do(ctx, http.MethodHead, at, ""); err == nil {
			resp.Body.Close()
		}
	}()
}
