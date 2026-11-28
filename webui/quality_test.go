package webui

import (
	"testing"

	"github.com/ezeql/heos-ui/position"
)

func TestDescribeQuality(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		track         position.Track
		tidal         bool
		badge, detail string
	}{
		{"TIDAL at CD quality", position.Track{Format: "FLAC", Bits: 16, Rate: 44100}, true, "HIGH", "FLAC · 16-bit · 44.1 kHz"},
		{"TIDAL above CD quality", position.Track{Format: "flac", Bits: 24, Rate: 96000}, true, "MAX", "FLAC · 24-bit · 96 kHz"},
		{"TIDAL lossy", position.Track{Format: "AAC", Rate: 44100}, true, "LOW", "AAC · 44.1 kHz"},
		{"another service, hi-res", position.Track{Format: "FLAC", Bits: 24, Rate: 192000}, false, "Hi-Res", "FLAC · 24-bit · 192 kHz"},
		{"another service, lossy", position.Track{Format: "MP3", Rate: 48000}, false, "", "MP3 · 48 kHz"},
		{"numbers without a codec", position.Track{Bits: 16, Rate: 44100}, true, "", "16-bit · 44.1 kHz"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := describeQuality(tt.track, tt.tidal)
			if got["badge"] != tt.badge || got["detail"] != tt.detail {
				t.Errorf("got %v, want badge %q, detail %q", got, tt.badge, tt.detail)
			}
		})
	}
	if got := describeQuality(position.Track{Title: "Url Stream"}, false); got != nil {
		t.Errorf("a renderer that says nothing: got %v, want nil", got)
	}
}
