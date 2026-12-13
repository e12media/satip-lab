package simulator_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

	// Each clip contains 300 frames at 25 fps. Decode both tracks past the
	// third wrap. A frame limit avoids FFmpeg-version differences in how a
	// wall-clock output limit rounds the initial A/V offset.
	const wantFrames = 925
	const minimumAudioSeconds = 36.9
	audioFrame := regexp.MustCompile(`pts_time:\s*([0-9.e+-]+).*rate:\s*(\d+).*nb_samples:\s*(\d+)`)
	t.Run("decoders", func(t *testing.T) {
		for i, stream := range streams {
			t.Run(strconv.Itoa(i+1)+"-"+transports[i], func(t *testing.T) {
				t.Parallel()
				ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, ffmpeg,
					"-nostdin", "-hide_banner", "-v", "info", "-xerror",
					"-rtsp_transport", transports[i], "-threads", "2", "-i", stream,
					"-frames:v", strconv.Itoa(wantFrames), "-map", "0:v:0", "-map", "0:a:0", "-fps_mode", "passthrough",
					"-af", "ashowinfo",
					"-progress", "pipe:1", "-f", "null", "-")
				var output, warnings strings.Builder
				cmd.Stdout, cmd.Stderr = &output, &warnings
				if err := cmd.Run(); err != nil {
					log := warnings.String()
					t.Fatalf("FFmpeg: %v\n%s", errors.Join(err, ctx.Err()), log[max(0, len(log)-5000):])
				}
				for _, message := range []string{"non-monoton", "non monoton", "out of order", "invalid audio pts", "continuity check failed", "bad cseq", "packet corrupt"} {
					if strings.Contains(strings.ToLower(warnings.String()), message) {
						for line := range strings.SplitSeq(warnings.String(), "\n") {
							if strings.Contains(strings.ToLower(line), message) {
								t.Errorf("FFmpeg: %s", line)
								break
							}
						}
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
				var audioDuration, audioEnd float64
				for line := range strings.SplitSeq(warnings.String(), "\n") {
					if !strings.Contains(line, "ashowinfo") {
						continue
					}
					match := audioFrame.FindStringSubmatch(line)
					if match == nil {
						continue
					}
					pts, ptsErr := strconv.ParseFloat(match[1], 64)
					rate, rateErr := strconv.Atoi(match[2])
					samples, countErr := strconv.Atoi(match[3])
					if ptsErr != nil || rateErr != nil || countErr != nil || rate <= 0 || samples <= 0 {
						t.Fatalf("invalid FFmpeg audio frame: %s", line)
					}
					duration := float64(samples) / float64(rate)
					audioDuration += duration
					audioEnd = max(audioEnd, pts+duration)
				}
				if audioDuration < minimumAudioSeconds || audioEnd < minimumAudioSeconds {
					t.Fatalf("decoded %.3fs of audio through PTS %.3fs; want at least %.1fs", audioDuration, audioEnd, minimumAudioSeconds)
				}
				t.Logf("decoded %d video frames and %.3fs of audio across three wraps", frames, audioDuration)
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
