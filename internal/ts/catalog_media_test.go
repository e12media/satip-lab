package ts

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/e12media/satip-lab/internal/channels"
)

func TestCatalogMediaTiming(t *testing.T) {
	dir := os.Getenv("SATIP_LAB_TEST_CATALOG_MEDIA_DIR")
	if dir == "" {
		t.Skip("set SATIP_LAB_TEST_CATALOG_MEDIA_DIR to the generated catalog media directory")
	}
	catalog, err := channels.LoadCatalogFile("../../fixtures/astra-19.2e-dach.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, service := range catalog {
		t.Run(service.ID, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(dir, service.ID+".ts"))
			if err != nil {
				t.Fatal(err)
			}
			// One chunk per 10 ms. Allow one video frame for muxer padding.
			if ticks := (len(data) + chunkSize - 1) / chunkSize; ticks < 1196 || ticks > 1204 {
				t.Errorf("file takes %d RTP ticks, want 1200 ± 4", ticks)
			}
			if duration, regular := timestampCycleTiming(data); !regular || duration != 12*90000 {
				t.Errorf("cycle = %d, regular video = %t, want 12 seconds of regular video", duration, regular)
			}
			first := make(map[uint16]int64)
			visitTransportTimestamps(data, func(pid uint16, kind byte, pts int64, _ []byte, _ bool) {
				if _, seen := first[pid]; !seen && kind == 'P' {
					first[pid] = pts
				}
			})
			video, hasVideo := first[uint16(service.Pids[3])]
			audio, hasAudio := first[uint16(service.Pids[4])]
			if !hasVideo || !hasAudio || audio != video {
				t.Errorf("expected matching first PTS on catalog video and audio PIDs, got %v", first)
			}
		})
	}
}
