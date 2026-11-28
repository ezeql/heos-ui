package webui

// Which HEOS device the UI talks through. Any device of a system drives every
// speaker in it; what differs is the device's own HEOS sign-in, which is why
// the page lets you pick one when there is more than one.

import (
	"context"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/ezeql/goheos"

	"github.com/ezeql/heos-ui/discovery"
)

// Dial connects to the HEOS device at host the way the UI needs it: kept
// connected through drops.
func Dial(ctx context.Context, host string) (*goheos.Client, error) {
	return goheos.Connect(ctx, host, goheos.WithAutoReconnect(time.Second, 0))
}

func (s *Server) client() *goheos.Client { return s.heos.Load() }

// via is the id of the player the UI is connected through, or nil when the
// host is not one of them.
func (s *Server) via(players []playerView) any {
	host := s.client().Host()
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	for _, p := range players {
		if p.IP == host {
			return p.ID
		}
	}
	return nil
}

// connectHandler moves the UI to another device of the same system and
// remembers it for the next start.
func (s *Server) connectHandler(r *http.Request) (any, error) {
	host := stringField(readJSON(r), "host")
	players, _, err := s.snapshot(r.Context())
	if err != nil {
		return nil, err
	}
	// Only a speaker of this system: a request must not get the server to
	// open connections anywhere else.
	if host == "" || !slices.ContainsFunc(players, func(p playerView) bool { return p.IP == host }) {
		return nil, badRequest("%q is not a speaker of this HEOS system", host)
	}
	next, err := Dial(r.Context(), host)
	if err != nil {
		return nil, badRequest("could not connect to %s: %s", host, err.Error())
	}
	if previous := s.heos.Swap(next); previous != nil {
		_ = previous.Disconnect()
	}
	if err := discovery.Remember(host); err != nil {
		s.logger.Warn("could not remember the speaker", "host", host, "error", err)
	}
	return map[string]any{"host": host}, nil
}
