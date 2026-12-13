package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/e12media/satip-lab/internal/vendorprofile"
)

const SatIPSearchTarget = "urn:ses-com:device:SatIPServer:1"
const SchemaVersion = "2.5"

type Scenario int

const (
	ScenarioNormal Scenario = iota
	ScenarioTunerBusy
)

type Config struct {
	MediaEIT            bool
	MuxMediaDir         string
	TSMuxRate           int
	EITEventSeconds     int
	ReceiverMode        string
	Transport           string
	ControlPort         int
	BindAddress         string
	PublicHost          string
	HTTPPort            int
	RTSPPort            int
	PublicHTTPPort      int
	PublicRTSPPort      int
	TunerCount          int
	SSDPort             int
	CatalogPath         string
	TopologyPath        string
	TransportStreamPath string
	MediaDir            string
	DVBLogos            string
	SampleProfile       string
	Profile             string
	VendorProfile       string
	EPGClock            string
	Scenario            Scenario
}

type SchemaDocument struct {
	Version   string           `json:"version"`
	Variables []SchemaVariable `json:"variables"`
}

type SchemaVariable struct {
	Name        string   `json:"name"`
	Default     string   `json:"default"`
	Type        string   `json:"type"`
	Description string   `json:"description"`
	Enum        []string `json:"enum,omitempty"`
}

func Schema() SchemaDocument {
	return SchemaDocument{
		Version: SchemaVersion,
		Variables: []SchemaVariable{
			{Name: "SATIP_LAB_BIND", Default: "0.0.0.0", Type: "string", Description: "Listen address for HTTP, RTSP, and SSDP sockets."},
			{Name: "SATIP_LAB_PUBLIC_HOST", Default: "127.0.0.1", Type: "string", Description: "Host advertised in SSDP LOCATION and generated SAT>IP URLs."},
			{Name: "SATIP_LAB_HTTP_PORT", Default: "8875", Type: "integer", Description: "HTTP listen port for desc.xml, M3U, status, and lab API."},
			{Name: "SATIP_LAB_RTSP_PORT", Default: "554", Type: "integer", Description: "RTSP listen port."},
			{Name: "SATIP_LAB_PUBLIC_HTTP_PORT", Default: "0", Type: "integer", Description: "Advertised HTTP port; 0 uses SATIP_LAB_HTTP_PORT."},
			{Name: "SATIP_LAB_PUBLIC_RTSP_PORT", Default: "0", Type: "integer", Description: "Advertised RTSP port in M3U URLs; 0 uses SATIP_LAB_RTSP_PORT."},
			{Name: "SATIP_LAB_TUNERS", Default: "2", Type: "integer", Description: "Synthetic SAT>IP tuner count."},
			{Name: "SATIP_LAB_SSDP_PORT", Default: "1900", Type: "integer", Description: "SSDP UDP port; 0 disables SSDP."},
			{Name: "SATIP_LAB_CATALOG", Default: "", Type: "string", Description: "Optional YAML channel catalog path; empty uses the built-in five-service DACH catalog."},
			{Name: "SATIP_LAB_TOPOLOGY", Default: "", Type: "string", Description: "Optional YAML topology fixture path for deterministic multi-device client tests."},
			{Name: "SATIP_LAB_TS_PATH", Default: "", Type: "string", Description: "Optional MPEG-TS file to loop for all services; empty uses generated TS."},
			{Name: "SATIP_LAB_MEDIA_DIR", Default: "", Type: "string", Description: "Optional directory of per-service MPEG-TS loops named <service-id>.ts; missing files fall back to generated TS."},
			{Name: "SATIP_LAB_MEDIA_EIT", Default: "false", Type: "boolean", Description: "Insert generated EIT into compatible per-service file loops."},
			{Name: "SATIP_LAB_MUX_MEDIA_DIR", Default: "", Type: "string", Description: "Directory of shared MPEG-TS loops named <mux-id>.ts. Matching muxes take precedence over per-service media."},
			{Name: "SATIP_LAB_TS_MUXRATE", Default: "0", Type: "integer", Description: "Opt-in MPEG-TS output rate in bits per second (1000000 to 20000000). Zero preserves lab pacing."},
			{Name: "SATIP_LAB_EIT_EVENT_SECONDS", Default: "0", Type: "integer", Description: "Opt-in live EIT p/f slot length in seconds (1 to 3600). A fixed EPG clock provides the schedule origin."},
			{Name: "SATIP_LAB_RECEIVER_MODE", Default: "lab", Type: "string", Enum: []string{"lab", "strict", "bare"}, Description: "strict serves advertised paths only and filters media PIDs. bare also omits M3U."},
			{Name: "SATIP_LAB_TRANSPORT", Default: "both", Type: "string", Enum: []string{"both", "udp", "tcp"}, Description: "Allowed RTP transports. Unsupported SETUP returns 461."},
			{Name: "SATIP_LAB_CONTROL_PORT", Default: "0", Type: "integer", Description: "Optional loopback HTTP port for the lab API in strict and bare modes."},
			{Name: "SATIP_LAB_DVB_LOGOS", Default: "", Type: "string", Description: "SDT icons: empty disables, generated creates test patterns, or set a PNG directory."},
			{Name: "SATIP_LAB_SAMPLE_PROFILE", Default: "synthetic", Type: "string", Description: "Built-in service sample profile used when SATIP_LAB_TS_PATH is empty.", Enum: []string{"synthetic", "h264_aac_short", "h264_silent"}},
			{Name: "SATIP_LAB_PROFILE", Default: vendorprofile.NameGeneric, Type: "string", Description: "Compatibility profile for SSDP, device XML path/metadata, M3U, and RTSP behavior.", Enum: vendorprofile.Names()},
			{Name: "SATIP_LAB_VENDOR_PROFILE", Default: vendorprofile.NameSpec, Type: "string", Description: "RTSP behavior profile selector alias. SATIP_LAB_PROFILE is preferred.", Enum: vendorprofile.Names()},
			{Name: "SATIP_LAB_EPG_CLOCK", Default: "fixed:2026-03-29T01:30:00+01:00", Type: "string", Description: "EPG lab clock: fixed:<rfc3339> for deterministic XMLTV output or real for wall-clock demos."},
			{Name: "SATIP_LAB_SCENARIO", Default: "normal", Type: "string", Description: "Startup RTSP scenario.", Enum: []string{"normal", "tuner_busy"}},
		},
	}
}

func FromEnvironment() Config {
	return Config{
		MediaEIT:            envOr("SATIP_LAB_MEDIA_EIT", "false") == "true",
		MuxMediaDir:         envOr("SATIP_LAB_MUX_MEDIA_DIR", ""),
		TSMuxRate:           envInt("SATIP_LAB_TS_MUXRATE", 0),
		EITEventSeconds:     envInt("SATIP_LAB_EIT_EVENT_SECONDS", 0),
		ReceiverMode:        envOr("SATIP_LAB_RECEIVER_MODE", "lab"),
		Transport:           envOr("SATIP_LAB_TRANSPORT", "both"),
		ControlPort:         envInt("SATIP_LAB_CONTROL_PORT", 0),
		BindAddress:         envOr("SATIP_LAB_BIND", "0.0.0.0"),
		PublicHost:          envOr("SATIP_LAB_PUBLIC_HOST", "127.0.0.1"),
		HTTPPort:            envInt("SATIP_LAB_HTTP_PORT", 8875),
		RTSPPort:            envInt("SATIP_LAB_RTSP_PORT", 554),
		PublicHTTPPort:      envInt("SATIP_LAB_PUBLIC_HTTP_PORT", 0),
		PublicRTSPPort:      envInt("SATIP_LAB_PUBLIC_RTSP_PORT", 0),
		TunerCount:          envInt("SATIP_LAB_TUNERS", 2),
		SSDPort:             envInt("SATIP_LAB_SSDP_PORT", 1900),
		CatalogPath:         envOr("SATIP_LAB_CATALOG", ""),
		TopologyPath:        envOr("SATIP_LAB_TOPOLOGY", ""),
		TransportStreamPath: envOr("SATIP_LAB_TS_PATH", ""),
		DVBLogos:            envOr("SATIP_LAB_DVB_LOGOS", ""),
		MediaDir:            envOr("SATIP_LAB_MEDIA_DIR", ""),
		SampleProfile:       envOr("SATIP_LAB_SAMPLE_PROFILE", "synthetic"),
		Profile:             envProfile(),
		VendorProfile:       envOr("SATIP_LAB_VENDOR_PROFILE", vendorprofile.NameSpec),
		EPGClock:            envOr("SATIP_LAB_EPG_CLOCK", "fixed:2026-03-29T01:30:00+01:00"),
		Scenario:            parseScenario(os.Getenv("SATIP_LAB_SCENARIO")),
	}
}

func (c Config) Strict() bool { return c.ReceiverMode == "strict" || c.ReceiverMode == "bare" }

func (c Config) ValidateReceiver() error {
	switch c.ReceiverMode {
	case "", "lab", "strict", "bare":
	default:
		return fmt.Errorf("unknown receiver mode %q", c.ReceiverMode)
	}
	switch c.Transport {
	case "", "both", "tcp", "udp":
	default:
		return fmt.Errorf("unknown RTP transport %q", c.Transport)
	}
	if c.ControlPort < 0 || c.ControlPort > 65535 || c.ControlPort != 0 && (!c.Strict() || c.ControlPort == c.HTTPPort || c.ControlPort == c.RTSPPort) {
		return fmt.Errorf("use a distinct control port in strict or bare mode")
	}
	if c.TSMuxRate != 0 && (c.TSMuxRate < 1_000_000 || c.TSMuxRate > 20_000_000) {
		return fmt.Errorf("ts muxrate must be zero or 1000000 to 20000000 bits/s")
	}
	if c.EITEventSeconds < 0 || c.EITEventSeconds > 3600 {
		return fmt.Errorf("EIT event seconds must be zero or 1 to 3600")
	}
	return nil
}

func (c Config) HTTPBaseURL() string {
	return fmt.Sprintf("http://%s:%d", c.PublicHost, c.EffectivePublicHTTPPort())
}

func (c Config) DeviceDescriptionURL() string {
	return c.HTTPBaseURL() + c.CompatibilityProfile().Device.DescriptionPath
}

func (c Config) PresentationURL() string {
	return "/"
}

func (c Config) M3UURL() string {
	if c.ReceiverMode == "bare" {
		return ""
	}
	return c.HTTPBaseURL() + c.CompatibilityProfile().Device.XSatipM3U
}

func (c Config) EffectivePublicHTTPPort() int {
	if c.PublicHTTPPort > 0 {
		return c.PublicHTTPPort
	}
	return c.HTTPPort
}

func (c Config) EffectivePublicRTSPPort() int {
	if c.PublicRTSPPort > 0 {
		return c.PublicRTSPPort
	}
	return c.RTSPPort
}

func (c Config) ScenarioName() string {
	if c.Scenario == ScenarioTunerBusy {
		return "tuner_busy"
	}
	return "normal"
}

func (c Config) CompatibilityProfile() vendorprofile.Profile {
	if strings.TrimSpace(c.Profile) != "" {
		return vendorprofile.ForName(c.Profile)
	}
	if strings.TrimSpace(c.VendorProfile) != "" {
		return vendorprofile.ForName(c.VendorProfile)
	}
	return vendorprofile.ForName(vendorprofile.NameGeneric)
}

func parseScenario(raw string) Scenario {
	if strings.EqualFold(raw, "tuner_busy") {
		return ScenarioTunerBusy
	}
	return ScenarioNormal
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envProfile() string {
	if v := os.Getenv("SATIP_LAB_PROFILE"); v != "" {
		return v
	}
	if v := os.Getenv("SATIP_LAB_VENDOR_PROFILE"); v != "" {
		return v
	}
	return vendorprofile.NameGeneric
}

func envInt(key string, fallback int) int {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}
