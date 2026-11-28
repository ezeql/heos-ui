package webui

// How the playing track is encoded, badged the way the TIDAL app does it.
// HEOS reports no quality anywhere: not in now-playing, search or the queue.
// The speaker's UPnP renderer does, in the DIDL-Lite of the current track.

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ezeql/goheos"

	"github.com/ezeql/heos-ui/position"
)

// lossless are the codecs that keep every bit, as the speaker names them.
var lossless = []string{"FLAC", "ALAC", "WAV", "AIFF", "PCM", "LPCM", "DSD"}

// rendererFor is the player whose renderer knows what shown is playing: the
// leader of its group, since the members only follow it.
func rendererFor(shown playerView, players []playerView, groups []groupView) playerView {
	for _, g := range groups {
		if g.Leader == shown.ID || slices.Contains(g.Members, shown.ID) {
			if leader, ok := findPlayer(players, g.Leader); ok {
				return leader
			}
		}
	}
	return shown
}

// quality describes the track the renderer plays, asking it once per track.
// A renderer that has not caught up with a new track yet, or that says
// nothing about it, is asked again a few seconds later.
func (s *Server) quality(ctx context.Context, renderer playerView, media goheos.NowPlayingMedia) map[string]string {
	if renderer.IP == "" || media.Song == "" {
		return nil
	}
	key := renderer.IP + "|" + media.MediaID + "|" + media.Song
	s.mu.Lock()
	cachedKey, cached, at := s.qualityKey, s.qualityValue, s.qualityAt
	s.mu.Unlock()
	if key == cachedKey && (cached != nil || time.Since(at) < 5*time.Second) {
		return cached
	}

	var value map[string]string
	// The title has to match, or a track change could keep the previous
	// track's quality for the new one.
	if track, ok := position.NowPlaying(ctx, renderer.IP, time.Second); ok && track.Title == media.Song {
		value = describeQuality(track, media.SourceID == goheos.MusicSourceTidal)
	}
	s.mu.Lock()
	s.qualityKey, s.qualityValue, s.qualityAt = key, value, time.Now()
	s.mu.Unlock()
	return value
}

// describeQuality is a badge and the details behind it ("FLAC · 16-bit ·
// 44.1 kHz"), or nil when the speaker said nothing. TIDAL's tiers: MAX is
// lossless above CD quality, HIGH is lossless at CD quality, LOW is lossy.
func describeQuality(track position.Track, tidal bool) map[string]string {
	format := strings.ToUpper(track.Format)
	var parts []string
	if format != "" {
		parts = append(parts, format)
	}
	if track.Bits > 0 {
		parts = append(parts, fmt.Sprintf("%d-bit", track.Bits))
	}
	if track.Rate > 0 {
		parts = append(parts, strconv.FormatFloat(float64(track.Rate)/1000, 'f', -1, 64)+" kHz")
	}
	if len(parts) == 0 {
		return nil
	}

	isLossless := slices.Contains(lossless, format)
	hiRes := track.Bits > 16 || track.Rate > 48000
	badge := ""
	switch {
	case format == "":
		// Without the codec, the numbers alone say nothing about loss.
	case tidal && isLossless && hiRes:
		badge = "MAX"
	case tidal && isLossless:
		badge = "HIGH"
	case tidal:
		badge = "LOW"
	case isLossless && hiRes:
		badge = "Hi-Res"
	case isLossless:
		badge = "Lossless"
	}
	return map[string]string{"badge": badge, "detail": strings.Join(parts, " · ")}
}
