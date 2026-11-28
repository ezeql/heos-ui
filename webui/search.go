package webui

// Track search across the streaming services the HEOS account is signed in
// to. The speaker does the searching and the playing: a hit is a media id
// on that service, queued like the HEOS app does it, not a URL.

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ezeql/goheos"

	"github.com/ezeql/heos-ui/internal/config"
)

// trackSources are the services searched, in the order their hits are
// listed. SoundCloud answers "User not logged in" through HEOS even when the
// account shows it available, so it is not here yet.
var trackSources = []trackSource{
	{goheos.MusicSourceTidal, "TIDAL"},
}

type trackSource struct {
	id   int
	name string
}

// trackCriteria is the "Track" search criteria id, the same on every service
// that offers one.
const trackCriteria = 3

func (s *Server) search(r *http.Request) (any, error) {
	ctx := r.Context()
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		return nil, badRequest("type something to search for")
	}
	// No check of which services are signed in first: the cached source list
	// goes stale after a sign-in, and the search itself says so anyway.
	tracks := []hit{}
	failures := []string{}
	for _, source := range trackSources {
		key := searchKey(source.id, query)
		if hits, ok := s.searches.get(key); ok {
			tracks = append(tracks, hits...)
			continue
		}
		// One service failing must not hide what the others found.
		result, err := s.client().Search(ctx, source.id, query, trackCriteria, goheos.WithRange(0, 19))
		if err != nil {
			failures = append(failures, source.name+": "+searchFailure(err))
			continue
		}
		hits := []hit{}
		for _, item := range result.Items {
			if !item.Playable || item.MediaID == "" {
				continue
			}
			hits = append(hits, hit{
				Source: source.id, Service: source.name, MID: item.MediaID,
				Title: item.Name, Artist: item.Artist, Album: item.Album, Image: item.ImageURL,
			})
		}
		s.searches.put(key, hits)
		tracks = append(tracks, hits...)
	}
	return map[string]any{"tracks": tracks, "errors": failures}, nil
}

// hit is one track a search found, as the page reads it.
type hit struct {
	Source  int    `json:"source"`
	Service string `json:"service"`
	MID     string `json:"mid"`
	Title   string `json:"title"`
	Artist  string `json:"artist"`
	Album   string `json:"album"`
	Image   string `json:"image"`
}

// searchKey names a search on one service. Services ignore case and extra
// spaces, so those do not make a different search.
func searchKey(source int, query string) string {
	return strconv.Itoa(source) + ":" + strings.ToLower(strings.Join(strings.Fields(query), " "))
}

const (
	// searchTTL lets new releases show up within a week.
	searchTTL = 7 * 24 * time.Hour
	// searchMax counts every prefix typed on the way to a search, so it is
	// a few dozen searches; the file stays around a megabyte.
	searchMax = 300
)

// searchCache keeps what searches found, between runs too. Lookups are
// served from memory; one JSON file next to the config backs it, written
// atomically, and a missing or corrupt file starts empty. Failed searches
// are not kept, so signing in shows on the next try.
//
// ponytail: the whole file is rewritten on every miss; one file per entry
// if searchMax ever has to grow by much.
type searchCache struct {
	path string

	mu      sync.Mutex
	entries map[string]searchEntry
}

type searchEntry struct {
	At   time.Time `json:"at"`
	Hits []hit     `json:"hits"`
}

// load reads the file on first use; mu must be held.
func (c *searchCache) load() {
	if c.entries != nil {
		return
	}
	c.entries = map[string]searchEntry{}
	if raw, err := os.ReadFile(c.path); err == nil {
		_ = json.Unmarshal(raw, &c.entries)
	}
}

func (c *searchCache) get(key string) ([]hit, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	entry, ok := c.entries[key]
	if !ok || time.Since(entry.At) > searchTTL {
		return nil, false
	}
	return entry.Hits, true
}

func (c *searchCache) put(key string, hits []hit) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.load()
	c.entries[key] = searchEntry{At: time.Now(), Hits: hits}
	for k, entry := range c.entries {
		if time.Since(entry.At) > searchTTL {
			delete(c.entries, k)
		}
	}
	if extra := len(c.entries) - searchMax; extra > 0 {
		keys := slices.SortedFunc(maps.Keys(c.entries), func(a, b string) int {
			return c.entries[a].At.Compare(c.entries[b].At)
		})
		for _, k := range keys[:extra] {
			delete(c.entries, k)
		}
	}
	if raw, err := json.Marshal(c.entries); err == nil {
		_ = config.WriteAtomic(c.path, raw)
	}
}

// searchFailure says why a service could not be searched, in terms of what
// to do about it where there is something to do.
func searchFailure(err error) string {
	var failed *goheos.CommandFailedError
	switch {
	case errors.Is(err, goheos.ErrAuthenticationFailure):
		return "not signed in: sign in to the HEOS account below"
	case errors.As(err, &failed) && failed.ErrorID == goheos.ErrorInvalidID:
		// The speaker does not list the service at all right now.
		return "not available on this speaker right now"
	case errors.As(err, &failed):
		return failed.ErrorText
	}
	return err.Error()
}

// searchPlay plays a hit now, ahead of whatever is queued.
func (s *Server) searchPlay(r *http.Request) (any, error) {
	ctx := r.Context()
	data := readJSON(r)
	source, _ := numberField(data, "source")
	mid := stringField(data, "mid")
	known := slices.ContainsFunc(trackSources, func(t trackSource) bool { return t.id == int(source) })
	if !known || mid == "" {
		return nil, badRequest("not a search result")
	}
	resolved, _, err := s.requestTarget(ctx, data)
	if err != nil {
		return nil, err
	}
	// An empty container is what the speaker takes for a single track.
	if err := s.client().AddToQueue(ctx, resolved.playerID, int(source), "", mid, goheos.AddCriteriaPlayNow); err != nil {
		// Results can come from the cache, so a search that showed them
		// says nothing about this speaker being signed in now.
		if errors.Is(err, goheos.ErrAuthenticationFailure) {
			return nil, badRequest("the speaker this UI talks to is signed out of HEOS or TIDAL: sign in under HEOS account below")
		}
		return nil, badRequest("the speaker would not play it: %s", err.Error())
	}

	// The speaker reports this one itself; what we started before is over.
	s.stopProxy()
	s.mu.Lock()
	s.clock = nil
	s.title, s.artist, s.image, s.spec = "", "", "", ""
	s.mu.Unlock()
	return map[string]any{"target": resolved.describe()}, nil
}
