package desktop

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFileSession(t *testing.T) {
	s := fileSession{server: &http.Server{Addr: "127.0.0.1:1234"}, token: "secret", requests: make(chan fileRequest, 1)}
	request := func(method, path, origin string) int {
		r := httptest.NewRequest(method, "http://"+s.server.Addr+path, strings.NewReader(`{"Action":"trash","Name":"one.pdf","Hash":"`+strings.Repeat("a", 64)+`"}`))
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w.Code
	}
	if request("GET", "/secret", "null") != 404 || request("POST", "/secret", "https://example.org") != 404 || request("POST", "/wrong", "null") != 404 {
		t.Fatal("unexpected request accepted")
	}
	go func() { a := <-s.requests; a.reply <- "Cancelled" }()
	if request("POST", "/secret", "null") != 409 {
		t.Fatal("failed to report cancellation")
	}
}
