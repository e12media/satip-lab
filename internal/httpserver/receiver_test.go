package httpserver

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/e12media/satip-lab/internal/config"
)

func TestReceiverOnlyRoutes(t *testing.T) {
	for _, mode := range []string{"strict", "bare"} {
		cfg := config.Config{ReceiverMode: mode, Transport: "udp", Profile: "tvheadend", PublicHost: "127.0.0.1", HTTPPort: 8875, ControlPort: 8975}
		s := New(cfg, nil)
		handler := s.Handler()
		for _, url := range []string{"/", "/api/agent/context", "/api/clock", "/api/scenario", "/desc.xml", "/channels.m3u", "/epg/xmltv.xml", "/satip_server/desc.xml", "/channellist.m3u"} {
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, httptest.NewRequest("GET", url, nil))
			want := 404
			if url == "/satip_server/desc.xml" {
				want = 200
				if strings.Contains(rr.Body.String(), "X_SATIPM3U") != (mode == "strict") {
					t.Fatalf("bad device XML in %s", mode)
				}
			}
			if url == "/channellist.m3u" && mode == "strict" {
				want = 200
			}
			if rr.Code != want {
				t.Fatalf("%s %s: %d", mode, url, rr.Code)
			}
		}
		ctx := buildAgentContext(cfg, s.lab)
		if !ctx.Features["pid_filtering"] || ctx.Features["rtsp_interleaved_tcp"] || ctx.URLs.Clock != "http://127.0.0.1:8975/api/clock" || (ctx.URLs.M3U == "") != (mode == "bare") {
			t.Fatal(ctx.URLs)
		}
	}
}
