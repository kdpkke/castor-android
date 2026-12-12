// Package mediaroute is where devices fetch the handlers a cast publishes.
package mediaroute

import (
	"log/slog"
	"net/http"
)

// ServeHTTP routes device requests to their published media or captions handler.
func (s *Publisher) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Publisher) serveDelivery(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("delivery")
	s.mu.Lock()
	p := s.open[id]
	s.mu.Unlock()
	if p == nil {
		// The id is a capability, so only the file asked for is logged: a device still fetching a cast that ended, or another's.
		slog.InfoContext(r.Context(), "a device asked for media no cast publishes", "method", r.Method,
			"file", r.PathValue("path"), "from", r.RemoteAddr, "user_agent", r.UserAgent())
		http.NotFound(w, r)
		return
	}
	http.StripPrefix("/media/"+id, p).ServeHTTP(w, r)
}
