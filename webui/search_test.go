package webui

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The page sends back a source and media id it got from a search; anything
// else must not reach the speaker as an add_to_queue on some other source.
func TestSearchRejectsWhatItDidNotFind(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, method, path, body string
	}{
		{"an empty search", http.MethodGet, "/api/search?q=+", ""},
		{"a source that is not searched", http.MethodPost, "/api/search/play", `{"source":1024,"mid":"1"}`},
		{"no media id", http.MethodPost, "/api/search/play", `{"source":10}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			request := httptest.NewRequest(tt.method, "http://127.0.0.1:8080"+tt.path, strings.NewReader(tt.body))
			request.RemoteAddr = "127.0.0.1:50000"
			recorder := httptest.NewRecorder()
			// No HEOS client: reaching the speaker at all would panic.
			New(nil, testLibrary(t), nil).Handler().ServeHTTP(recorder, request)
			if recorder.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400 (%s)", recorder.Code, recorder.Body)
			}
		})
	}
}

// What a search found outlives the process, is the same search whatever the
// case or spacing, and gives way once stale or when the cache is full.
func TestSearchCache(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "searches.json")
	hits := []hit{{Source: 10, Service: "TIDAL", MID: "1550546", Title: "One More Time", Artist: "Daft Punk"}}
	(&searchCache{path: path}).put(searchKey(10, "daft punk"), hits)

	restarted := &searchCache{path: path}
	got, ok := restarted.get(searchKey(10, "  Daft   PUNK "))
	if !ok || len(got) != 1 || got[0].MID != "1550546" {
		t.Fatalf("after a restart: %v, %v", got, ok)
	}
	if _, ok := restarted.get(searchKey(9, "daft punk")); ok {
		t.Error("another service's search answered from the cache")
	}

	restarted.entries[searchKey(10, "old")] = searchEntry{At: time.Now().Add(-searchTTL - time.Hour), Hits: hits}
	if _, ok := restarted.get(searchKey(10, "old")); ok {
		t.Error("a stale search answered from the cache")
	}

	for i := range searchMax + 5 {
		restarted.put(searchKey(10, strconv.Itoa(i)), hits)
	}
	if n := len(reread(path)); n != searchMax {
		t.Errorf("%d searches kept, want %d", n, searchMax)
	}
	if _, ok := restarted.get(searchKey(10, strconv.Itoa(searchMax+4))); !ok {
		t.Error("the newest search was dropped")
	}
}

func reread(path string) map[string]searchEntry {
	c := &searchCache{path: path}
	c.load()
	return c.entries
}
