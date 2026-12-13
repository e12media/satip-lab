package simulator_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/e12media/satip-lab/internal/config"
)

func TestHandoverMixedTransportDecoding(t *testing.T) {
	mediaDir := os.Getenv("SATIP_LAB_HANDOVER_MEDIA_DIR")
	if mediaDir == "" {
		t.Skip("set SATIP_LAB_HANDOVER_MEDIA_DIR to the SatStream handover media directory")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"das-erste-hd", "zdf-hd", "arte-hd", "3sat-hd", "phoenix-hd"} {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		data, err := exec.CommandContext(ctx, ffprobe, "-v", "error", "-select_streams", "v:0",
			"-count_frames", "-show_entries", "stream=nb_read_frames,r_frame_rate",
			"-of", "default=noprint_wrappers=1", filepath.Join(mediaDir, id+".ts")).CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("inspect %s: %v\n%s", id, err, data)
		}
		if !strings.Contains(string(data), "nb_read_frames=300\n") || !strings.Contains(string(data), "r_frame_rate=25/1\n") {
			t.Fatalf("%s must be the 300-frame, 25 fps handover clip to exercise three wraps:\n%s", id, data)
		}
	}
	cfg, sim := startTestSimulatorWithConfig(t, func(cfg *config.Config) {
		cfg.Profile = "tvheadend"
		cfg.TunerCount = 4
		cfg.TransportStreamPath = ""
		cfg.MediaDir = mediaDir
	})
	t.Cleanup(func() { stopTestSimulator(sim) })

	client := &http.Client{Timeout: 2 * time.Second}
	response, err := client.Get(cfg.M3UURL())
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("playlist: %s", response.Status)
	}
	playlist, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}

	var streams []string
	for line := range strings.SplitSeq(string(playlist), "\n") {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "rtsp://") {
			streams = append(streams, line)
		}
	}
	transports := []string{"udp", "tcp", "udp", "tcp", "udp"}
	if len(streams) != len(transports) {
		t.Fatalf("playlist contains %d streams, want %d", len(streams), len(transports))
	}

	// Each clip contains 300 frames at 25 fps. Decode past the third wrap.
	// The supplied AAC has encoder padding, so the wire test covers A/V
	// alignment using a sample-aligned audio clock.
	const wantFrames = 925
	t.Run("decoders", func(t *testing.T) {
		for i, stream := range streams {
			t.Run(strconv.Itoa(i+1)+"-"+transports[i], func(t *testing.T) {
				t.Parallel()
				ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, ffmpeg,
					"-nostdin", "-hide_banner", "-v", "warning", "-xerror",
					"-rtsp_transport", transports[i], "-threads", "2", "-i", stream,
					"-t", "37", "-map", "0:v:0", "-an", "-fps_mode", "passthrough",
					"-progress", "pipe:1", "-f", "null", "-")
				var output, warnings strings.Builder
				cmd.Stdout, cmd.Stderr = &output, &warnings
				if err := cmd.Run(); err != nil {
					t.Fatalf("FFmpeg: %v\n%s", errors.Join(err, ctx.Err()), warnings.String())
				}
				for _, message := range []string{"non-monoton", "out of order", "invalid audio pts", "continuity check failed", "bad cseq", "packet corrupt"} {
					if strings.Contains(strings.ToLower(warnings.String()), message) {
						t.Errorf("FFmpeg reported %q:\n%s", message, warnings.String())
					}
				}
				var frames int
				for line := range strings.SplitSeq(output.String(), "\n") {
					if value, ok := strings.CutPrefix(line, "frame="); ok {
						var err error
						frames, err = strconv.Atoi(strings.TrimSpace(value))
						if err != nil {
							t.Fatal(err)
						}
					}
				}
				if frames != wantFrames {
					t.Fatalf("decoded %d video frames, want %d", frames, wantFrames)
				}
			})
		}
	})

	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(25 * time.Millisecond) {
		status := fetchStatus(t, cfg.HTTPPort)
		idle := len(status.Tuners) == 4
		for _, tuner := range status.Tuners {
			idle = idle && tuner.State == "idle"
		}
		if idle && len(status.Sessions) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("decoders left active sessions or allocated tuners: %+v", status)
		}
	}
}
