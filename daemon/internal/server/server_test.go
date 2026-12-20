package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestStatusAndUI(t *testing.T) {
	ui := fstest.MapFS{"index.html": {Data: []byte("<h1>PiCouch</h1>")}}
	h := New("1.2.3", ui).Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	var got map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil || got["version"] != "1.2.3" {
		t.Fatalf("status = %v (%v)", got, err)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "<h1>PiCouch</h1>" {
		t.Fatalf("index: %d %q", rec.Code, rec.Body.String())
	}
}
