package mediaroute

import (
	"context"
	"crypto/rand"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/stupside/castor/services/mediaserver/internal/cast/output"
)

// Publisher serves the media handlers registered by active deliveries.
type Publisher struct {
	route *url.URL
	mux   *http.ServeMux
	mu    sync.Mutex
	open  map[string]*publication
}

// NewPublisher binds published handlers to the device-reachable media route.
func NewPublisher(reach *url.URL) *Publisher {
	base := *reach
	if base.Path == "" {
		base.Path = "/"
	}
	s := &Publisher{route: base.JoinPath("media"), mux: http.NewServeMux(), open: map[string]*publication{}}
	s.mux.HandleFunc("/media/{delivery}/{path...}", s.serveDelivery)
	return s
}

// Publish registers h without opening another listener.
func (s *Publisher) Publish(ctx context.Context, h http.Handler) (output.Publication, error) {
	id := rand.Text()
	life, cancel := context.WithCancel(context.WithoutCancel(ctx))
	p := &publication{base: s.route.JoinPath(id, "/"), handler: h, life: life, cancel: cancel}
	p.remove = func() {
		s.mu.Lock()
		delete(s.open, id)
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.open[id] = p
	s.mu.Unlock()
	return p, nil
}

type publication struct {
	base    *url.URL
	handler http.Handler
	life    context.Context
	cancel  context.CancelFunc
	remove  func()
	once    sync.Once
	active  sync.WaitGroup
	mu      sync.Mutex
}

func (p *publication) URL(path string) *url.URL { return p.base.JoinPath(path) }

func (p *publication) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A web receiver fetches by script from another origin, so whatever a device is served it may read.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	p.mu.Lock()
	if p.life.Err() != nil {
		p.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	p.active.Add(1)
	p.mu.Unlock()
	defer p.active.Done()
	ctx, cancel := context.WithCancel(p.life)
	defer cancel()
	stop := context.AfterFunc(r.Context(), cancel)
	defer stop()
	// Context cancellation wakes readers; a deadline also wakes a blocked socket
	// writer. Join the callback before net/http takes back the ResponseWriter.
	interrupted := make(chan struct{})
	interrupt := context.AfterFunc(ctx, func() {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now())
		close(interrupted)
	})
	defer func() {
		if !interrupt() {
			<-interrupted
		}
	}()
	exchanged := &exchange{ResponseWriter: w, ctx: p.life, request: r, began: time.Now()}
	p.handler.ServeHTTP(exchanged, r.WithContext(ctx))
	exchanged.ended()
}

// exchange records what a device asked for and was answered, for the log a compatibility report reads: which
// requests a renderer makes, with which headers, and what castor answered them, whichever output served them.
type exchange struct {
	http.ResponseWriter
	ctx     context.Context
	request *http.Request
	began   time.Time
	status  int
	headed  time.Duration
	bytes   int64
}

// answeredHeaders are the response headers a renderer decides on; any other is the same for every device.
var answeredHeaders = []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges",
	"transferMode.dlna.org", "contentFeatures.dlna.org", "TimeSeekRange.dlna.org", "X-AvailableSeekRange", "MediaInfo.sec", "CaptionInfo.sec", "Connection"}

// askedHeaders are what a DLNA renderer asks the server to say of a stream, beside its bytes.
var askedHeaders = []string{"getcontentFeatures.dlna.org", "getMediaInfo.sec", "getCaptionInfo.sec", "transferMode.dlna.org"}

func (e *exchange) WriteHeader(code int) {
	if e.status == 0 && code >= http.StatusOK {
		e.status, e.headed = code, time.Since(e.began)
		answered := make([]any, 0, 2*len(answeredHeaders))
		for _, name := range answeredHeaders {
			if v := e.Header().Get(name); v != "" {
				answered = append(answered, name, v)
			}
		}
		r := e.request
		asked := make([]any, 0, 2*len(askedHeaders))
		for _, name := range askedHeaders {
			if v := r.Header.Get(name); v != "" {
				asked = append(asked, name, v)
			}
		}
		slog.InfoContext(e.ctx, "media answered", "method", r.Method, "file", r.URL.Path, "from", r.RemoteAddr,
			"user_agent", r.UserAgent(), "range", r.Header.Get("Range"), "time_seek", r.Header.Get("TimeSeekRange.dlna.org"),
			"status", code, "after", e.headed.Round(time.Millisecond), slog.Group("asked", asked...), slog.Group("headers", answered...))
	}
	e.ResponseWriter.WriteHeader(code)
}

func (e *exchange) Write(b []byte) (int, error) {
	if e.status == 0 {
		e.WriteHeader(http.StatusOK)
	}
	n, err := e.ResponseWriter.Write(b)
	e.bytes += int64(n)
	return n, err
}

// Unwrap lets http.ResponseController reach the connection to flush and set deadlines.
func (e *exchange) Unwrap() http.ResponseWriter { return e.ResponseWriter }

func (e *exchange) ended() {
	if e.status == 0 {
		e.WriteHeader(http.StatusOK)
	}
	slog.DebugContext(e.ctx, "media request ended", "method", e.request.Method, "file", e.request.URL.Path,
		"from", e.request.RemoteAddr, "status", e.status, "bytes", e.bytes, "lasted", time.Since(e.began).Round(time.Millisecond))
}

func (p *publication) Close() error {
	p.once.Do(func() {
		p.mu.Lock()
		p.cancel()
		p.mu.Unlock()
		p.remove()
		p.active.Wait()
	})
	return nil
}
