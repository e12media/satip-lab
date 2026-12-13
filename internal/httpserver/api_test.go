package httpserver_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/e12media/satip-lab/internal/config"
	"github.com/e12media/satip-lab/internal/httpserver"
	"github.com/e12media/satip-lab/internal/lab"
	"github.com/e12media/satip-lab/internal/topology"
	"github.com/e12media/satip-lab/internal/ts"
)

func TestAPICatalogMuxesAndServices(t *testing.T) {
	labManager := lab.NewManager(lab.DefaultCatalog(), 2)
	server := httpserver.New(config.Config{}, labManager)
	handler := server.Handler()

	for _, tc := range []struct {
		path    string
		minSize int
	}{
		{path: "/api/catalog", minSize: 1},
		{path: "/api/muxes", minSize: 4},
		{path: "/api/services", minSize: 5},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("%s status: got %d body=%s", tc.path, rec.Code, rec.Body.String())
		}
		var decoded any
		if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
			t.Fatalf("%s invalid json: %v", tc.path, err)
		}
		if tc.path != "/api/catalog" {
			items, ok := decoded.([]any)
			if !ok || len(items) < tc.minSize {
				t.Fatalf("%s expected at least %d items, got %#v", tc.path, tc.minSize, decoded)
			}
		}
	}
}

func TestAPITunersExposeFrontendTelemetry(t *testing.T) {
	labManager := lab.NewManager(lab.DefaultCatalog(), 1)
	if err := labManager.SetScenario(lab.ScenarioSignalDegraded); err != nil {
		t.Fatal(err)
	}
	if _, err := labManager.Setup("sess-1", "src=1&freq=11494&pol=h&msys=dvbs2&sr=22000&pids=0,17,5100,5101,5102", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	handler := httpserver.New(config.Config{}, labManager).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/tuners", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/tuners status: got %d body=%s", rec.Code, rec.Body.String())
	}
	var got []struct {
		ID       int `json:"id"`
		Frontend struct {
			State          string  `json:"state"`
			SignalStrength int     `json:"signal_strength"`
			SNRDB          float64 `json:"snr_db"`
			BER            float64 `json:"ber"`
			PER            float64 `json:"per"`
			LockMS         int     `json:"lock_ms"`
			LastLockChange string  `json:"last_lock_change"`
		} `json:"frontend"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Frontend.State != lab.FrontendDegraded {
		t.Fatalf("tuners: %+v", got)
	}
	if got[0].Frontend.SignalStrength != 42 || got[0].Frontend.SNRDB != 6.5 || got[0].Frontend.BER != 0.00025 || got[0].Frontend.PER != 0.02 || got[0].Frontend.LockMS != 250 {
		t.Fatalf("frontend telemetry: %+v", got[0].Frontend)
	}
	if got[0].Frontend.LastLockChange == "" {
		t.Fatalf("frontend last lock change should be populated: %+v", got[0].Frontend)
	}
}

func TestAPIStatusIncludesHardwareSurface(t *testing.T) {
	labManager := lab.NewManager(lab.DefaultCatalog(), 2)
	if _, err := labManager.Setup("sess-1", "src=1&freq=11494&pol=h&msys=dvbs2&sr=22000&pids=0,17,5100,5101,5102", "192.0.2.10"); err != nil {
		t.Fatal(err)
	}
	if _, err := labManager.Play("sess-1"); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		PublicHost:    "satip.test",
		HTTPPort:      8875,
		RTSPPort:      554,
		TunerCount:    2,
		VendorProfile: "tvheadend",
	}
	handler := httpserver.New(cfg, labManager).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/status status: got %d body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Tuners   []lab.Tuner   `json:"tuners"`
		Sessions []lab.Session `json:"sessions"`
		Events   []lab.Event   `json:"events"`
		Hardware struct {
			LabOnly   bool   `json:"lab_only"`
			StartedAt string `json:"started_at"`
			UptimeMS  int64  `json:"uptime_ms"`
			Identity  struct {
				FriendlyName string `json:"friendly_name"`
				Manufacturer string `json:"manufacturer"`
				Model        string `json:"model"`
				Profile      string `json:"profile"`
				Firmware     string `json:"firmware"`
			} `json:"identity"`
			Streams struct {
				Active  int `json:"active"`
				Playing int `json:"playing"`
				Setup   int `json:"setup"`
				Paused  int `json:"paused"`
			} `json:"streams"`
			Tuners struct {
				Total int `json:"total"`
				InUse int `json:"in_use"`
				Idle  int `json:"idle"`
			} `json:"tuners"`
			Network struct {
				HTTPPort       int `json:"http_port"`
				RTSPPort       int `json:"rtsp_port"`
				RTSPSessions   int `json:"rtsp_sessions"`
				RTPStreams     int `json:"rtp_streams"`
				FrontendLocks  int `json:"frontend_locks"`
				RecentEvents   int `json:"recent_events"`
				AdvertisedSSDP int `json:"ssdp_port"`
			} `json:"network"`
		} `json:"hardware"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Tuners) != 2 || len(got.Sessions) != 1 || len(got.Events) == 0 {
		t.Fatalf("backward compatible status fields missing: %+v", got)
	}
	if !got.Hardware.LabOnly || got.Hardware.StartedAt == "" || got.Hardware.UptimeMS < 0 {
		t.Fatalf("hardware uptime fields: %+v", got.Hardware)
	}
	if got.Hardware.Identity.Profile != "tvheadend" || got.Hardware.Identity.FriendlyName != "TVHeadend SAT>IP" || got.Hardware.Identity.Manufacturer != "TVHeadend" || got.Hardware.Identity.Model == "" || got.Hardware.Identity.Firmware == "" {
		t.Fatalf("hardware identity: %+v", got.Hardware.Identity)
	}
	if got.Hardware.Streams.Active != 1 || got.Hardware.Streams.Playing != 1 || got.Hardware.Streams.Setup != 0 || got.Hardware.Streams.Paused != 0 {
		t.Fatalf("hardware streams: %+v", got.Hardware.Streams)
	}
	if got.Hardware.Tuners.Total != 2 || got.Hardware.Tuners.InUse != 1 || got.Hardware.Tuners.Idle != 1 {
		t.Fatalf("hardware tuners: %+v", got.Hardware.Tuners)
	}
	if got.Hardware.Network.HTTPPort != 8875 || got.Hardware.Network.RTSPPort != 554 || got.Hardware.Network.RTSPSessions != 1 || got.Hardware.Network.RTPStreams != 1 || got.Hardware.Network.FrontendLocks != 0 || got.Hardware.Network.RecentEvents == 0 {
		t.Fatalf("hardware network counters: %+v", got.Hardware.Network)
	}
}

func TestAPIStatusHardwareLifecycleUpdatesAfterTeardown(t *testing.T) {
	labManager := lab.NewManager(lab.DefaultCatalog(), 1)
	if _, err := labManager.Setup("sess-1", "src=1&freq=11494&pol=h&msys=dvbs2&sr=22000&pids=0,17,5100,5101,5102", "192.0.2.10"); err != nil {
		t.Fatal(err)
	}
	if _, err := labManager.Play("sess-1"); err != nil {
		t.Fatal(err)
	}
	labManager.Teardown("sess-1")
	handler := httpserver.New(config.Config{TunerCount: 1}, labManager).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	var got struct {
		Hardware struct {
			Streams struct {
				Active  int `json:"active"`
				Playing int `json:"playing"`
			} `json:"streams"`
			Tuners struct {
				InUse int `json:"in_use"`
				Idle  int `json:"idle"`
			} `json:"tuners"`
		} `json:"hardware"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Hardware.Streams.Active != 0 || got.Hardware.Streams.Playing != 0 || got.Hardware.Tuners.InUse != 0 || got.Hardware.Tuners.Idle != 1 {
		t.Fatalf("hardware lifecycle after teardown: %+v", got.Hardware)
	}
}

func TestAPISessionsExposePlaybackObservabilityFields(t *testing.T) {
	labManager := lab.NewManager(lab.DefaultCatalog(), 1)
	if _, err := labManager.Setup("sess-1", "src=1&freq=11494&pol=h&msys=dvbs2&sr=22000&pids=0,17,5100,5101,5102", "192.0.2.10"); err != nil {
		t.Fatal(err)
	}
	if err := labManager.SetRTPTransportDetails("sess-1", "udp", "192.0.2.10:5004", 5004, 7000, nil, nil); err != nil {
		t.Fatal(err)
	}
	play, err := labManager.Play("sess-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := labManager.RecordRTPSentAt("sess-1", 1328, play.Session.UpdatedAt.Add(10*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	handler := httpserver.New(config.Config{}, labManager).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/sessions", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/sessions status: got %d body=%s", rec.Code, rec.Body.String())
	}
	var got []struct {
		RTSPSetupAcceptedAt string `json:"rtsp_setup_accepted_at"`
		RTSPPlayAcceptedAt  string `json:"rtsp_play_accepted_at"`
		FirstRTPSentAt      string `json:"first_rtp_sent_at"`
		LastRTPSentAt       string `json:"last_rtp_sent_at"`
		RTPPacketCount      int    `json:"rtp_packet_count"`
		RTPByteCount        int    `json:"rtp_byte_count"`
		RTPTransport        string `json:"rtp_transport"`
		RTPDestination      string `json:"rtp_destination"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("sessions: %+v", got)
	}
	if got[0].RTSPSetupAcceptedAt == "" || got[0].RTSPPlayAcceptedAt == "" || got[0].FirstRTPSentAt == "" || got[0].LastRTPSentAt == "" {
		t.Fatalf("playback timestamps: %+v", got[0])
	}
	if got[0].RTPPacketCount != 1 || got[0].RTPByteCount != 1328 || got[0].RTPTransport != "udp" || got[0].RTPDestination != "192.0.2.10:5004" {
		t.Fatalf("playback counters: %+v", got[0])
	}
}

func TestAPIPlaybackDiagnosticsEmpty(t *testing.T) {
	handler := httpserver.New(config.Config{}, lab.NewManager(lab.DefaultCatalog(), 1)).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/playback/diagnostics", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/playback/diagnostics status: got %d body=%s", rec.Code, rec.Body.String())
	}
	var got []any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("expected empty diagnostics, got %+v", got)
	}
}

func TestAPIPlaybackDiagnosticsSummarizesActiveSession(t *testing.T) {
	labManager := lab.NewManager(lab.DefaultCatalog(), 1)
	if err := labManager.SetScenario(lab.ScenarioContinuityErrors); err != nil {
		t.Fatal(err)
	}
	if _, err := labManager.Setup("sess-1", "src=1&freq=11494&pol=h&msys=dvbs2&sr=22000&pids=0,17,5100,5101,5102", "192.0.2.10"); err != nil {
		t.Fatal(err)
	}
	if err := labManager.SetRTPTransportDetails("sess-1", "udp", "192.0.2.10:5004", 5004, 7000, nil, nil); err != nil {
		t.Fatal(err)
	}
	play, err := labManager.Play("sess-1")
	if err != nil {
		t.Fatal(err)
	}
	firstRTP := play.Session.UpdatedAt.Add(100 * time.Millisecond)
	if err := labManager.RecordRTPSentAt("sess-1", 1328, firstRTP); err != nil {
		t.Fatal(err)
	}
	if err := labManager.RecordRTPSentAt("sess-1", 1328, firstRTP.Add(900*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	handler := httpserver.New(config.Config{}, labManager).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/playback/diagnostics", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/playback/diagnostics status: got %d body=%s", rec.Code, rec.Body.String())
	}
	var got []struct {
		SessionID              string   `json:"session_id"`
		ServiceID              string   `json:"service_id"`
		Scenario               string   `json:"scenario"`
		RTPTransport           string   `json:"rtp_transport"`
		RTPDestination         string   `json:"rtp_destination"`
		RTPPort                int      `json:"rtp_port"`
		RTCPPort               int      `json:"rtcp_port"`
		FirstRTPSentAt         string   `json:"first_rtp_sent_at"`
		PacketRate             float64  `json:"packet_rate"`
		ContinuityErrors       bool     `json:"continuity_errors"`
		ContinuityErrorCount   *int     `json:"continuity_error_count"`
		MalformedPSI           bool     `json:"malformed_psi"`
		DelayedPSI             bool     `json:"delayed_psi"`
		DelayedKeyframe        bool     `json:"delayed_keyframe"`
		IntentionalImpairments []string `json:"intentional_impairments"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("diagnostics: %+v", got)
	}
	diag := got[0]
	if diag.SessionID != "sess-1" || diag.ServiceID != "das-erste-hd" || diag.Scenario != lab.ScenarioContinuityErrors {
		t.Fatalf("session identity: %+v", diag)
	}
	if diag.RTPTransport != "udp" || diag.RTPDestination != "192.0.2.10:5004" || diag.RTPPort != 5004 || diag.RTCPPort != 7000 {
		t.Fatalf("rtp destination: %+v", diag)
	}
	if diag.FirstRTPSentAt == "" || diag.PacketRate < 1.0 || diag.PacketRate > 1.2 {
		t.Fatalf("rtp timing: %+v", diag)
	}
	if !diag.ContinuityErrors || diag.ContinuityErrorCount != nil || diag.MalformedPSI || diag.DelayedPSI || diag.DelayedKeyframe {
		t.Fatalf("impairment flags: %+v", diag)
	}
	if !sameStrings(diag.IntentionalImpairments, []string{"continuity_counter_errors"}) {
		t.Fatalf("intentional impairments: %+v", diag.IntentionalImpairments)
	}
}

func TestAPIPlaybackDiagnosticsReportsInterleavedZeroChannel(t *testing.T) {
	labManager := lab.NewManager(lab.DefaultCatalog(), 1)
	if _, err := labManager.Setup("sess-1", "src=1&freq=11494&pol=h&msys=dvbs2&sr=22000&pids=0,17,5100,5101,5102", "192.0.2.10"); err != nil {
		t.Fatal(err)
	}
	rtpChannel := 0
	rtcpChannel := 1
	if err := labManager.SetRTPTransportDetails("sess-1", "interleaved_tcp", "interleaved=0-1", 0, 0, &rtpChannel, &rtcpChannel); err != nil {
		t.Fatal(err)
	}
	handler := httpserver.New(config.Config{}, labManager).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/playback/diagnostics", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	var got []struct {
		RTPTransport string `json:"rtp_transport"`
		RTPChannel   *int   `json:"rtp_channel"`
		RTCPChannel  *int   `json:"rtcp_channel"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].RTPTransport != "interleaved_tcp" || got[0].RTPChannel == nil || *got[0].RTPChannel != 0 || got[0].RTCPChannel == nil || *got[0].RTCPChannel != 1 {
		t.Fatalf("interleaved diagnostics: body=%s decoded=%+v", rec.Body.String(), got)
	}
}

func TestStatusPageRendersHardwareSurface(t *testing.T) {
	labManager := lab.NewManager(lab.DefaultCatalog(), 1)
	if _, err := labManager.Setup("sess-1", "src=1&freq=11494&pol=h&msys=dvbs2&sr=22000&pids=0,17,5100,5101,5102", "192.0.2.10"); err != nil {
		t.Fatal(err)
	}
	if _, err := labManager.Play("sess-1"); err != nil {
		t.Fatal(err)
	}
	handler := httpserver.New(config.Config{VendorProfile: "tvheadend", TunerCount: 1}, labManager).Handler()

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status: got %d body=%s", rec.Code, body)
	}
	for _, want := range []string{"Hardware status", "TVHeadend SAT&gt;IP", "Active streams", "Frontend state", "tuning", "/api/status"} {
		if !strings.Contains(body, want) {
			t.Fatalf("status page missing %q:\n%s", want, body)
		}
	}
}

func TestReadOnlyAPIEndpointsRejectNonGET(t *testing.T) {
	handler := httpserver.New(config.Config{}, lab.NewManager(lab.DefaultCatalog(), 1)).Handler()

	for _, path := range []string{
		"/api/agent/context",
		"/api/config/schema",
		"/api/clock",
		"/api/schema",
		"/api/status",
		"/api/topology",
		"/api/catalog",
		"/api/muxes",
		"/api/services",
		"/api/tuners",
		"/api/sessions",
		"/api/playback/diagnostics",
		"/api/events",
		"/epg/xmltv.xml",
	} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("POST %s status: got %d", path, rec.Code)
		}
	}
}

func TestAPIAgentContextReturnsCodingAgentBootstrap(t *testing.T) {
	cfg := config.Config{
		PublicHost:     "satip.test",
		HTTPPort:       8875,
		RTSPPort:       554,
		PublicHTTPPort: 18875,
		PublicRTSPPort: 1554,
		TunerCount:     2,
		EPGClock:       "fixed:2026-03-29T01:30:00+01:00",
	}
	handler := httpserver.New(cfg, lab.NewManager(lab.DefaultCatalog(), 2)).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/agent/context", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/agent/context status: got %d body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Version string `json:"version"`
		URLs    struct {
			HTTPBaseURL string `json:"http_base_url"`
			RTSPBaseURL string `json:"rtsp_base_url"`
			M3U         string `json:"m3u"`
			XMLTV       string `json:"xmltv"`
			Clock       string `json:"clock"`
			Schema      string `json:"schema"`
			Topology    string `json:"topology"`
			Playback    string `json:"playback_diagnostics"`
		} `json:"urls"`
		TestEnv map[string]string `json:"test_env"`
		Catalog struct {
			ServiceCount int    `json:"service_count"`
			MuxCount     int    `json:"mux_count"`
			Source       string `json:"source"`
			CatalogPath  string `json:"catalog_path"`
			FixturePath  string `json:"fixture_path"`
			SampleRTSP   string `json:"sample_rtsp_url"`
		} `json:"catalog"`
		Features map[string]bool `json:"features"`
		Runtime  struct {
			Tuners        int    `json:"tuners"`
			Scenario      string `json:"scenario"`
			Profile       string `json:"profile"`
			ReadinessPath string `json:"readiness_path"`
		} `json:"runtime"`
		Compatibility struct {
			ActiveProfile     string   `json:"active_profile"`
			AvailableProfiles []string `json:"available_profiles"`
			CorpusPath        string   `json:"corpus_path"`
		} `json:"compatibility"`
		Scenarios []struct {
			Name                  string `json:"name"`
			SupportsTarget        bool   `json:"supports_target"`
			ClientExpectationHint string `json:"client_expectation_hint"`
		} `json:"scenarios"`
		Docs []struct {
			Name string `json:"name"`
			Path string `json:"path"`
		} `json:"docs"`
		RecommendedChecks []string `json:"recommended_checks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Version != "1.0" {
		t.Fatalf("version: got %q", got.Version)
	}
	if got.URLs.HTTPBaseURL != "http://satip.test:18875" || got.URLs.RTSPBaseURL != "rtsp://satip.test:1554/" {
		t.Fatalf("urls: %+v", got.URLs)
	}
	if got.URLs.XMLTV != "http://satip.test:18875/epg/xmltv.xml" || got.URLs.Clock != "http://satip.test:18875/api/clock" {
		t.Fatalf("epg urls: %+v", got.URLs)
	}
	if got.URLs.Topology != "http://satip.test:18875/api/topology" {
		t.Fatalf("topology url: %+v", got.URLs)
	}
	if got.URLs.Playback != "http://satip.test:18875/api/playback/diagnostics" {
		t.Fatalf("playback diagnostics url: %+v", got.URLs)
	}
	if got.TestEnv["SATIP_TEST_HTTP_URL"] != "http://satip.test:18875" || got.TestEnv["SATIP_TEST_RTSP_URL"] != "rtsp://satip.test:1554/" {
		t.Fatalf("test env: %+v", got.TestEnv)
	}
	if got.Catalog.ServiceCount != 5 || got.Catalog.MuxCount < 4 || !strings.Contains(got.Catalog.SampleRTSP, "rtsp://satip.test:1554/") {
		t.Fatalf("catalog: %+v", got.Catalog)
	}
	if got.Catalog.Source != "built_in" || got.Catalog.CatalogPath != "" || got.Catalog.FixturePath != "fixtures/astra-19.2e-dach.yaml" {
		t.Fatalf("catalog source: %+v", got.Catalog)
	}
	for _, feature := range []string{"custom_catalogs", "compatibility_evidence", "compatibility_profiles", "dvb_si_basics", "xmltv_epg", "eit_present_following", "frontend_lifecycle", "multi_server_topology", "monotonic_media_timing", "per_service_media", "playback_diagnostics", "playback_observability", "rtcp_app_status", "rtsp_interleaved_tcp", "rtsp_rtp_smoke", "runtime_scenarios", "scenario_timelines"} {
		if !got.Features[feature] {
			t.Fatalf("missing feature %q in %+v", feature, got.Features)
		}
	}
	if !got.Features["hardware_status"] {
		t.Fatalf("missing hardware status feature in %+v", got.Features)
	}
	if !got.Features["frontend_telemetry"] {
		t.Fatalf("missing frontend telemetry feature in %+v", got.Features)
	}
	if got.Runtime.Tuners != 2 || got.Runtime.Scenario != lab.ScenarioNormal || got.Runtime.Profile != "generic-satip-1.2" || got.Runtime.ReadinessPath != "/api/agent/context" {
		t.Fatalf("runtime: %+v", got.Runtime)
	}
	if got.Compatibility.ActiveProfile != "generic-satip-1.2" || len(got.Compatibility.AvailableProfiles) < 3 || got.Compatibility.CorpusPath != "docs/compatibility/servers.md" {
		t.Fatalf("compatibility: %+v", got.Compatibility)
	}
	if len(got.Scenarios) < 10 || got.Scenarios[0].Name != lab.ScenarioNormal {
		t.Fatalf("scenarios: %+v", got.Scenarios)
	}
	for _, scenario := range got.Scenarios {
		if scenario.Name == lab.ScenarioRTPStop && !strings.Contains(scenario.ClientExpectationHint, "3 RTP packets") {
			t.Fatalf("rtp_stop expectation hint: %+v", scenario)
		}
		if scenario.Name == lab.ScenarioTunerWedged && !strings.Contains(scenario.ClientExpectationHint, "tuner wedged") {
			t.Fatalf("tuner_wedged expectation hint: %+v", scenario)
		}
		if scenario.Name == lab.ScenarioColdBoot && !strings.Contains(scenario.ClientExpectationHint, "750 ms") {
			t.Fatalf("cold_boot expectation hint: %+v", scenario)
		}
		if scenario.Name == lab.ScenarioRTPBlackhole && !strings.Contains(scenario.ClientExpectationHint, "session remains alive") {
			t.Fatalf("rtp_blackhole expectation hint: %+v", scenario)
		}
		if scenario.Name == lab.ScenarioDelayedPSI && !strings.Contains(scenario.ClientExpectationHint, "PAT/PMT") {
			t.Fatalf("delayed_psi expectation hint: %+v", scenario)
		}
		if scenario.Name == lab.ScenarioRTPLoss && !strings.Contains(scenario.ClientExpectationHint, "every third") {
			t.Fatalf("rtp_loss expectation hint: %+v", scenario)
		}
		if scenario.Name == lab.ScenarioSignalDegraded && (!strings.Contains(scenario.ClientExpectationHint, "frontend.state=degraded") || !strings.Contains(scenario.ClientExpectationHint, "RTCP APP")) {
			t.Fatalf("signal_degraded expectation hint: %+v", scenario)
		}
		if scenario.Name == lab.ScenarioSignalRecovery && !strings.Contains(scenario.ClientExpectationHint, "frontend.state=recovering") {
			t.Fatalf("signal_recovery expectation hint: %+v", scenario)
		}
	}
	if len(got.Docs) == 0 || got.Docs[0].Path != "docs/agents/README.md" {
		t.Fatalf("docs: %+v", got.Docs)
	}
	if !agentDocsContain(got.Docs, "docs/compatibility/cross-implementation.md") {
		t.Fatalf("docs should include cross-implementation validation guide: %+v", got.Docs)
	}
	for _, hint := range []string{"codex/", "container", "Open a PR", "PR review", "Re-run relevant tests", "Publish containers and merge only", "frame spacing and A/V alignment"} {
		if !containsStringWith(got.RecommendedChecks, hint) {
			t.Fatalf("recommended checks should include %q workflow hint: %+v", hint, got.RecommendedChecks)
		}
	}
}

func TestAPIAgentContextUsesDecodableZDFSample(t *testing.T) {
	cfg := config.Config{
		PublicHost: "satip.test", HTTPPort: 8875, RTSPPort: 554, TunerCount: 2,
		SampleProfile: ts.SampleProfileH264AACShort,
	}
	handler := httpserver.New(cfg, lab.NewManager(lab.DefaultCatalog(), 2)).Handler()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/agent/context", nil))

	var got struct {
		Catalog struct {
			SampleService string `json:"sample_service"`
			SampleRTSP    string `json:"sample_rtsp_url"`
		} `json:"catalog"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Catalog.SampleService != "ZDF HD" || !strings.Contains(got.Catalog.SampleRTSP, "freq=11362") {
		t.Fatalf("sample catalog: %+v", got.Catalog)
	}
}

func TestAPISchemaIncludesFrontendTelemetryFields(t *testing.T) {
	handler := httpserver.New(config.Config{}, lab.NewManager(lab.DefaultCatalog(), 1)).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/schema", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/schema status: got %d body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Version string `json:"version"`
		Models  []struct {
			Name   string   `json:"name"`
			Fields []string `json:"fields"`
		} `json:"models"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Version != httpserver.APISchemaVersion {
		t.Fatalf("schema version: got %q", got.Version)
	}
	if !modelHasFields(got.Models, "tuner", "frontend") {
		t.Fatalf("schema tuner model missing frontend: %+v", got.Models)
	}
	if !modelHasFields(got.Models, "frontend", "state", "signal_strength", "snr_db", "ber", "per", "lock_ms", "last_lock_change") {
		t.Fatalf("schema frontend model missing telemetry fields: %+v", got.Models)
	}
}

func TestAPISchemaIncludesHardwareStatusFields(t *testing.T) {
	handler := httpserver.New(config.Config{}, lab.NewManager(lab.DefaultCatalog(), 1)).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/schema", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	var got struct {
		Version string `json:"version"`
		Models  []struct {
			Name   string   `json:"name"`
			Fields []string `json:"fields"`
		} `json:"models"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Version != httpserver.APISchemaVersion {
		t.Fatalf("schema version: got %q", got.Version)
	}
	if !modelHasFields(got.Models, "status", "hardware") {
		t.Fatalf("schema status model missing hardware: %+v", got.Models)
	}
	if !modelHasFields(got.Models, "hardware_status", "lab_only", "started_at", "uptime_ms", "identity", "streams", "tuners", "network") {
		t.Fatalf("schema hardware status missing fields: %+v", got.Models)
	}
}

func TestAPIClockReturnsDeterministicLabClock(t *testing.T) {
	handler := httpserver.New(config.Config{EPGClock: "fixed:2026-03-29T01:30:00+01:00"}, lab.NewManager(lab.DefaultCatalog(), 1)).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/clock", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/clock status: got %d body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Mode string `json:"mode"`
		Now  string `json:"now"`
		TZ   string `json:"tz"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Mode != "fixed" || got.Now != "2026-03-29T01:30:00+01:00" || got.TZ != "Europe/Berlin" {
		t.Fatalf("clock: %+v", got)
	}
}

func TestAPIScenarioCanBeReadAndChanged(t *testing.T) {
	labManager := lab.NewManager(lab.DefaultCatalog(), 2)
	server := httpserver.New(config.Config{}, labManager)
	handler := server.Handler()

	getReq := httptest.NewRequest(http.MethodGet, "/api/scenario", nil)
	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/scenario status: got %d body=%s", getRec.Code, getRec.Body.String())
	}
	var initial struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &initial); err != nil {
		t.Fatal(err)
	}
	if initial.Name != lab.ScenarioNormal {
		t.Fatalf("initial scenario: got %q", initial.Name)
	}

	postReq := httptest.NewRequest(http.MethodPost, "/api/scenario", bytes.NewBufferString(`{"name":"no_signal","service_id":"zdf-hd"}`))
	postRec := httptest.NewRecorder()
	handler.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusOK {
		t.Fatalf("POST /api/scenario status: got %d body=%s", postRec.Code, postRec.Body.String())
	}
	var updated struct {
		Name      string `json:"name"`
		ServiceID string `json:"service_id"`
	}
	if err := json.Unmarshal(postRec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Name != lab.ScenarioNoSignal {
		t.Fatalf("updated scenario: got %q", updated.Name)
	}
	if updated.ServiceID != "zdf-hd" {
		t.Fatalf("updated scenario service target: got %q", updated.ServiceID)
	}
}

func TestAPIScenarioAcceptsEPGGapDuration(t *testing.T) {
	labManager := lab.NewManager(lab.DefaultCatalog(), 2)
	server := httpserver.New(config.Config{}, labManager)
	handler := server.Handler()

	postReq := httptest.NewRequest(http.MethodPost, "/api/scenario", bytes.NewBufferString(`{"name":"epg_gap","service_id":"arte-hd","duration_min":90}`))
	postRec := httptest.NewRecorder()
	handler.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusOK {
		t.Fatalf("POST /api/scenario status: got %d body=%s", postRec.Code, postRec.Body.String())
	}
	var updated struct {
		Name        string `json:"name"`
		ServiceID   string `json:"service_id"`
		DurationMin int    `json:"duration_min"`
	}
	if err := json.Unmarshal(postRec.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Name != lab.ScenarioEPGGap || updated.ServiceID != "arte-hd" || updated.DurationMin != 90 {
		t.Fatalf("updated scenario: %+v", updated)
	}
}

func TestAPIScenarioAcceptsTimeline(t *testing.T) {
	labManager := lab.NewManager(lab.DefaultCatalog(), 2)
	server := httpserver.New(config.Config{}, labManager)
	handler := server.Handler()

	body := `{"timeline":[{"at_ms":0,"name":"normal"},{"at_ms":1,"name":"signal_degraded","mux_id":"src1-11362h-22000-dvbs2"}]}`
	postReq := httptest.NewRequest(http.MethodPost, "/api/scenario", bytes.NewBufferString(body))
	postRec := httptest.NewRecorder()
	handler.ServeHTTP(postRec, postReq)

	if postRec.Code != http.StatusOK {
		t.Fatalf("POST /api/scenario timeline status: got %d body=%s", postRec.Code, postRec.Body.String())
	}
	var posted struct {
		Name     string `json:"name"`
		Timeline *struct {
			Active bool `json:"active"`
			Steps  []struct {
				AtMS  int    `json:"at_ms"`
				Name  string `json:"name"`
				MuxID string `json:"mux_id"`
			} `json:"steps"`
		} `json:"timeline"`
	}
	if err := json.Unmarshal(postRec.Body.Bytes(), &posted); err != nil {
		t.Fatal(err)
	}
	if posted.Timeline == nil || !posted.Timeline.Active || len(posted.Timeline.Steps) != 2 {
		t.Fatalf("posted timeline: %+v", posted)
	}

	time.Sleep(2 * time.Millisecond)
	getReq := httptest.NewRequest(http.MethodGet, "/api/scenario", nil)
	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, getReq)

	var got struct {
		Name     string `json:"name"`
		MuxID    string `json:"mux_id"`
		Timeline *struct {
			StepIndex int `json:"step_index"`
			ElapsedMS int `json:"elapsed_ms"`
		} `json:"timeline"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != lab.ScenarioSignalDegraded || got.MuxID != "src1-11362h-22000-dvbs2" || got.Timeline == nil || got.Timeline.StepIndex != 1 {
		t.Fatalf("timeline scenario after elapsed time: %+v", got)
	}
}

func TestAPIScenarioRejectsInvalidTimeline(t *testing.T) {
	labManager := lab.NewManager(lab.DefaultCatalog(), 2)
	handler := httpserver.New(config.Config{}, labManager).Handler()

	req := httptest.NewRequest(http.MethodPost, "/api/scenario", bytes.NewBufferString(`{"timeline":[{"at_ms":10,"name":"normal"}]}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid timeline status: got %d body=%s", rec.Code, rec.Body.String())
	}
	if got := labManager.Scenario().Name; got != lab.ScenarioNormal {
		t.Fatalf("invalid timeline should not change scenario, got %q", got)
	}
}

func TestAPIScenarioRejectsUnknownName(t *testing.T) {
	labManager := lab.NewManager(lab.DefaultCatalog(), 2)
	server := httpserver.New(config.Config{}, labManager)
	handler := server.Handler()

	req := httptest.NewRequest(http.MethodPost, "/api/scenario", bytes.NewBufferString(`{"name":"bad_moon"}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status: got %d body=%s", rec.Code, rec.Body.String())
	}
	if got := labManager.Scenario().Name; got != lab.ScenarioNormal {
		t.Fatalf("scenario should remain normal after rejection, got %q", got)
	}
}

func TestAPIConfigSchema(t *testing.T) {
	handler := httpserver.New(config.Config{}, lab.NewManager(lab.DefaultCatalog(), 1)).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/config/schema", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/config/schema status: got %d body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Version   string `json:"version"`
		Variables []struct {
			Name string `json:"name"`
		} `json:"variables"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Version != config.SchemaVersion || len(got.Variables) == 0 || got.Variables[0].Name != "SATIP_LAB_BIND" {
		t.Fatalf("unexpected config schema: %+v", got)
	}
}

func TestAPISchema(t *testing.T) {
	handler := httpserver.New(config.Config{}, lab.NewManager(lab.DefaultCatalog(), 1)).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/schema", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/schema status: got %d body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Version   string `json:"version"`
		Endpoints []struct {
			Path    string   `json:"path"`
			Methods []string `json:"methods"`
		} `json:"endpoints"`
		Models []struct {
			Name   string   `json:"name"`
			Fields []string `json:"fields"`
		} `json:"models"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Version != httpserver.APISchemaVersion {
		t.Fatalf("schema version: got %q", got.Version)
	}
	wantEndpoints := map[string][]string{
		"/api/agent/context":        {"GET"},
		"/api/config/schema":        {"GET"},
		"/api/clock":                {"GET"},
		"/api/schema":               {"GET"},
		"/api/status":               {"GET"},
		"/api/topology":             {"GET"},
		"/api/catalog":              {"GET"},
		"/api/muxes":                {"GET"},
		"/api/services":             {"GET"},
		"/api/tuners":               {"GET"},
		"/api/sessions":             {"GET"},
		"/api/playback/diagnostics": {"GET"},
		"/api/events":               {"GET"},
		"/api/scenario":             {"GET", "POST"},
		"/api/reset":                {"POST"},
		"/epg/xmltv.xml":            {"GET"},
	}
	if len(got.Endpoints) != len(wantEndpoints) {
		t.Fatalf("endpoint count: got %d want %d", len(got.Endpoints), len(wantEndpoints))
	}
	for _, endpoint := range got.Endpoints {
		wantMethods, ok := wantEndpoints[endpoint.Path]
		if !ok {
			t.Fatalf("unexpected endpoint: %+v", endpoint)
		}
		if !sameStrings(endpoint.Methods, wantMethods) {
			t.Fatalf("%s methods: got %#v want %#v", endpoint.Path, endpoint.Methods, wantMethods)
		}
	}
	wantModels := map[string][]string{
		"agent_context":          {"version", "urls", "test_env", "catalog", "features", "runtime", "compatibility", "scenarios", "docs", "recommended_checks"},
		"catalog":                {"muxes", "services"},
		"status":                 {"tuners", "sessions", "events", "hardware"},
		"hardware_status":        {"lab_only", "started_at", "uptime_ms", "identity", "streams", "tuners", "network"},
		"hardware_identity":      {"friendly_name", "manufacturer", "model", "model_number", "profile", "firmware"},
		"hardware_streams":       {"active", "playing", "setup", "paused"},
		"hardware_tuners":        {"total", "in_use", "idle"},
		"hardware_network":       {"http_port", "rtsp_port", "ssdp_port", "rtsp_sessions", "rtp_streams", "frontend_locks", "recent_events"},
		"topology":               {"devices"},
		"topology_device":        {"id", "friendly_name", "profile", "public_host", "http_port", "rtsp_port", "tuners", "location", "stale_location", "description_path"},
		"tuner":                  {"id", "state", "mux_id", "sessions", "frontend"},
		"frontend":               {"state", "signal_strength", "snr_db", "ber", "per", "lock_ms", "last_lock_change"},
		"session":                {"id", "state", "tuner_id", "service_id", "service", "mux_id", "pids", "pids_all", "client", "created_at", "updated_at", "rtsp_setup_accepted_at", "rtsp_play_accepted_at", "first_rtp_sent_at", "last_rtp_sent_at", "rtp_packet_count", "rtp_byte_count", "rtp_transport", "rtp_destination"},
		"playback_diagnostic":    {"session_id", "service_id", "scenario", "rtp_transport", "rtp_destination", "rtp_port", "rtcp_port", "rtp_channel", "rtcp_channel", "first_rtp_sent_at", "rtp_packet_count", "rtp_byte_count", "packet_rate", "continuity_errors", "continuity_error_count", "malformed_psi", "delayed_psi", "delayed_keyframe", "intentional_impairments"},
		"event":                  {"at", "type", "session_id", "tuner_id", "service_id", "mux_id", "message"},
		"clock":                  {"mode", "now", "tz"},
		"scenario":               {"name", "description", "service_id", "mux_id", "duration_min", "timeline"},
		"scenario_timeline":      {"active", "step_index", "elapsed_ms", "steps"},
		"scenario_timeline_step": {"at_ms", "name", "service_id", "mux_id", "duration_min"},
		"mux":                    {"id", "src", "freq", "pol", "sr", "msys"},
		"service":                {"id", "number", "name", "group", "tvg_id", "mux_id", "service_id", "pmt_pid", "video_pid", "audio_pid"},
	}
	if len(got.Models) != len(wantModels) {
		t.Fatalf("model count: got %d want %d", len(got.Models), len(wantModels))
	}
	for _, model := range got.Models {
		wantFields, ok := wantModels[model.Name]
		if !ok {
			t.Fatalf("unexpected model: %+v", model)
		}
		if !sameStrings(model.Fields, wantFields) {
			t.Fatalf("%s fields: got %#v want %#v", model.Name, model.Fields, wantFields)
		}
	}
}

func TestXMLTVEndpointReturnsDeterministicEPG(t *testing.T) {
	handler := httpserver.New(config.Config{EPGClock: "fixed:2026-03-29T01:30:00+01:00"}, lab.NewManager(lab.DefaultCatalog(), 1)).Handler()

	req := httptest.NewRequest(http.MethodGet, "/epg/xmltv.xml", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /epg/xmltv.xml status: got %d body=%s", rec.Code, body)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/xml; charset=utf-8" {
		t.Fatalf("content type: got %q", got)
	}
	if got := rec.Header().Get("Last-Modified"); got == "" {
		t.Fatal("missing Last-Modified header")
	}
	for _, want := range []string{
		`<channel id="daserste.de">`,
		`<display-name>Das Erste HD</display-name>`,
		`start="20260329013000 +0100"`,
		`channel="zdf.de"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in XMLTV body:\n%s", want, body)
		}
	}
}

func TestXMLTVEndpointAppliesEPGStaleLastModified(t *testing.T) {
	labManager := lab.NewManager(lab.DefaultCatalog(), 1)
	if err := labManager.SetScenario(lab.ScenarioEPGStale); err != nil {
		t.Fatal(err)
	}
	handler := httpserver.New(config.Config{EPGClock: "fixed:2026-03-29T01:30:00+01:00"}, labManager).Handler()

	req := httptest.NewRequest(http.MethodGet, "/epg/xmltv.xml", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /epg/xmltv.xml status: got %d body=%s", rec.Code, rec.Body.String())
	}
	want := "Fri, 27 Mar 2026 00:30:00 GMT"
	if got := rec.Header().Get("Last-Modified"); got != want {
		t.Fatalf("Last-Modified: got %q want %q", got, want)
	}
}

func TestBadM3UScenarioReturnsMalformedChannelList(t *testing.T) {
	labManager := lab.NewManager(lab.DefaultCatalog(), 2)
	if err := labManager.SetScenario(lab.ScenarioBadM3U); err != nil {
		t.Fatal(err)
	}
	server := httpserver.New(config.Config{PublicHost: "127.0.0.1", RTSPPort: 554}, labManager)
	req := httptest.NewRequest(http.MethodGet, "/channels.m3u", nil)
	rec := httptest.NewRecorder()

	server.Handler().ServeHTTP(rec, req)

	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d body=%s", rec.Code, body)
	}
	if !strings.Contains(body, "satip-lab:bad_m3u") {
		t.Fatalf("missing bad_m3u marker: %q", body)
	}
	if strings.Contains(body, "rtsp://") {
		t.Fatalf("bad_m3u should not expose usable RTSP URLs: %q", body)
	}
}

func TestAPITopologyReturnsDefaultSingleServerDevice(t *testing.T) {
	handler := httpserver.New(config.Config{
		PublicHost:     "satip.test",
		PublicHTTPPort: 18875,
		PublicRTSPPort: 1554,
		TunerCount:     3,
		Profile:        "minisatip",
	}, lab.NewManager(lab.DefaultCatalog(), 3)).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/topology", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/topology status: got %d body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Devices []struct {
			ID              string `json:"id"`
			FriendlyName    string `json:"friendly_name"`
			Profile         string `json:"profile"`
			PublicHost      string `json:"public_host"`
			HTTPPort        int    `json:"http_port"`
			RTSPPort        int    `json:"rtsp_port"`
			Tuners          int    `json:"tuners"`
			Location        string `json:"location"`
			DescriptionPath string `json:"description_path"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Devices) != 1 {
		t.Fatalf("devices: got %d", len(got.Devices))
	}
	device := got.Devices[0]
	if device.ID != "default" || device.Profile != "minisatip" || device.PublicHost != "satip.test" || device.HTTPPort != 18875 || device.RTSPPort != 1554 || device.Tuners != 3 {
		t.Fatalf("default topology device: %+v", device)
	}
	if device.Location != "http://satip.test:18875/desc.xml" || device.DescriptionPath != "/desc.xml" {
		t.Fatalf("default topology location/path: %+v", device)
	}
}

func TestAPITopologyReturnsConfiguredDevices(t *testing.T) {
	topologyPath := writeTempFile(t, "topology.yaml", `
devices:
  - id: lab-a
    friendly_name: SATIP Twin
    profile: generic-satip-1.2
    public_host: 127.0.0.1
    http_port: 18875
    rtsp_port: 1554
    tuners: 2
  - id: lab-b
    friendly_name: SATIP Twin
    profile: tvheadend
    public_host: 127.0.0.1
    http_port: 18876
    rtsp_port: 1555
    tuners: 4
    location: http://192.0.2.44:8875/stale-desc.xml
    stale_location: true
`)
	topologyDoc, err := topology.LoadFile(topologyPath)
	if err != nil {
		t.Fatal(err)
	}
	handler := httpserver.NewWithTopology(config.Config{}, lab.NewManager(lab.DefaultCatalog(), 2), topologyDoc).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/topology", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/topology status: got %d body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Devices []struct {
			ID              string `json:"id"`
			FriendlyName    string `json:"friendly_name"`
			Profile         string `json:"profile"`
			HTTPPort        int    `json:"http_port"`
			RTSPPort        int    `json:"rtsp_port"`
			Tuners          int    `json:"tuners"`
			Location        string `json:"location"`
			StaleLocation   bool   `json:"stale_location"`
			DescriptionPath string `json:"description_path"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Devices) != 2 {
		t.Fatalf("devices: got %d", len(got.Devices))
	}
	if got.Devices[0].ID != "lab-a" || got.Devices[0].Tuners != 2 || got.Devices[0].Location != "http://127.0.0.1:18875/desc.xml" {
		t.Fatalf("device A: %+v", got.Devices[0])
	}
	if got.Devices[1].FriendlyName != "SATIP Twin" || !got.Devices[1].StaleLocation || got.Devices[1].DescriptionPath != "/satip_server/desc.xml" {
		t.Fatalf("device B: %+v", got.Devices[1])
	}
}

func sameStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func writeTempFile(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func containsStringWith(items []string, want string) bool {
	for _, item := range items {
		if strings.Contains(item, want) {
			return true
		}
	}
	return false
}

func agentDocsContain(docs []struct {
	Name string `json:"name"`
	Path string `json:"path"`
}, path string) bool {
	for _, doc := range docs {
		if doc.Path == path {
			return true
		}
	}
	return false
}

func modelHasFields(models []struct {
	Name   string   `json:"name"`
	Fields []string `json:"fields"`
}, name string, fields ...string) bool {
	for _, model := range models {
		if model.Name != name {
			continue
		}
		for _, field := range fields {
			if !containsExact(model.Fields, field) {
				return false
			}
		}
		return true
	}
	return false
}

func containsExact(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
