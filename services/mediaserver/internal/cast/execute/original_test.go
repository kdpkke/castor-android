package execute

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stupside/castor/services/mediaserver/internal/media"
)

// Android extension: original.go.
func TestAForwardedFileReturnsSamsungCaptionInfoOnlyWhenRequested(t *testing.T) {
	target, err := url.Parse("http://192.0.2.1:8080/en.srt")
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodHead, http.MethodGet} {
		for _, published := range []bool{false, true} {
			for _, requested := range []bool{false, true} {
				var captions []media.Caption
				if published {
					captions = []media.Caption{{Format: media.CaptionSRT, URL: target}}
				}
				req := httptest.NewRequest(method, "/video", nil)
				if requested {
					req.Header.Set("getCaptionInfo.sec", "1")
				}
				rec := httptest.NewRecorder()
				next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusPartialContent)
				})
				withCaptionInfo(t.Context(), next, captions).ServeHTTP(rec, req)
				want := ""
				if published && requested {
					want = target.String()
				}
				if got := rec.Header().Get("CaptionInfo.sec"); got != want || rec.Code != http.StatusPartialContent {
					t.Errorf("%s published=%t requested=%t: header=%q status=%d, want %q and 206", method, published, requested, got, rec.Code, want)
				}
			}
		}
	}
}
