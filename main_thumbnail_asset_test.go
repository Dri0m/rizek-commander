package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMainAssetServerInstallsNarrowThumbnailMiddleware(t *testing.T) {
	app := NewApp()
	t.Cleanup(func() { _ = app.browser.Close() })
	options := newAssetServerOptions(app)
	if options.Assets == nil || options.Middleware == nil {
		t.Fatalf("thumbnail asset middleware is not wired: %#v", options)
	}
	nextCalls := 0
	handler := options.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		nextCalls++
		w.WriteHeader(http.StatusNoContent)
	}))
	unrelated := httptest.NewRecorder()
	handler.ServeHTTP(unrelated, httptest.NewRequest(http.MethodGet, "/index.html", nil))
	if unrelated.Code != http.StatusNoContent || nextCalls != 1 {
		t.Fatalf("unrelated assets were not delegated: code=%d calls=%d", unrelated.Code, nextCalls)
	}
	malformed := httptest.NewRecorder()
	handler.ServeHTTP(malformed, httptest.NewRequest(http.MethodGet, "/__rizek/thumbnails/v1/not-a-digest.jpg?v=no", nil))
	if malformed.Code != http.StatusNotFound || nextCalls != 1 {
		t.Fatalf("thumbnail namespace escaped middleware: code=%d calls=%d", malformed.Code, nextCalls)
	}
}
