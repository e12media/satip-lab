package simulator_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/e12media/satip-lab/internal/channels"
	"github.com/e12media/satip-lab/internal/config"
	"github.com/e12media/satip-lab/internal/smoke"
)

func TestPlaybackRecovery(t *testing.T) {
	runFor := time.Duration(0)
	if value := os.Getenv("SATIP_LAB_TEST_ENDURANCE"); value != "" {
		var err error
		runFor, err = time.ParseDuration(value)
		if err != nil || runFor <= 0 {
			t.Fatalf("invalid SATIP_LAB_TEST_ENDURANCE duration %q", value)
		}
	}
	end := time.Now().Add(runFor)
	for cycle := 1; ; cycle++ {
		t.Run(fmt.Sprint(cycle), func(t *testing.T) {
			cfg, sim := startGeneratedStreamSimulator(t)
			t.Cleanup(func() { stopTestSimulator(sim) })
			setScenario := func(name string) {
				t.Helper()
				client := &http.Client{Timeout: 2 * time.Second}
				response, err := client.Post(cfg.HTTPBaseURL()+"/api/scenario", "application/json",
					strings.NewReader(fmt.Sprintf(`{"name":%q}`, name)))
				if err != nil {
					t.Fatal(err)
				}
				defer response.Body.Close()
				if response.StatusCode != http.StatusOK {
					t.Fatalf("set scenario %s: %s", name, response.Status)
				}
			}
			for i, name := range []string{"normal", "rtp_loss", "rtp_jitter", "rtp_blackhole", "normal"} {
				setScenario(name)
				channel := channels.DachChannels[i]
				start := time.Now()
				_, err := smoke.ProbeRTSPRTP(context.Background(), smoke.RTSPProbeOptions{
					Host: cfg.PublicHost, Port: cfg.RTSPPort, Timeout: time.Second, TuningQuery: channel.TuningQuery(),
				})
				if name == "rtp_blackhole" {
					var op *net.OpError
					if !errors.As(err, &op) || op.Op != "read" || !strings.HasPrefix(op.Net, "udp") || !op.Timeout() {
						t.Fatalf("blackhole must fail at RTP reception, got %v", err)
					}
					// The UDP probe lost its control connection before sending
					// TEARDOWN. Reset the fixture before checking recovery.
					client := &http.Client{Timeout: 2 * time.Second}
					response, err := client.Post(cfg.HTTPBaseURL()+"/api/reset", "", nil)
					if err != nil {
						t.Fatal(err)
					}
					defer response.Body.Close()
					if response.StatusCode != http.StatusOK {
						t.Fatalf("reset after blackhole: %s", response.Status)
					}
				} else if err != nil {
					t.Fatalf("%s RTP probe: %v", name, err)
				}
				t.Logf("%s probe on %s finished in %s", name, channel.Name, time.Since(start))
				assertIdleAfterProbe(t, cfg)
			}
		})
		if t.Failed() || !time.Now().Before(end) {
			break
		}
	}
}

func assertIdleAfterProbe(t *testing.T, cfg config.Config) {
	t.Helper()
	status := fetchStatus(t, cfg.HTTPPort)
	if len(status.Sessions) != 0 {
		t.Fatalf("sessions still active after probe: %+v", status.Sessions)
	}
	for _, tuner := range status.Tuners {
		if tuner.State != "idle" {
			t.Fatalf("tuner still allocated after probe: %+v", tuner)
		}
	}
}
