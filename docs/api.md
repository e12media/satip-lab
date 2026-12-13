# Lab API

The lab API is an in-memory test and debugging surface. It is intentionally small and JSON-only.

## `GET /api/config/schema`

Returns the versioned configuration schema. See [config-schema.md](config-schema.md).

## `GET /api/agent/context`

Returns a coding-agent bootstrap document with advertised URLs, test environment variables, catalog summary, current runtime state, supported scenarios, recommended checks, and documentation paths:

```json
{
  "version": "1.0",
  "urls": {
    "http_base_url": "http://127.0.0.1:8875",
    "rtsp_base_url": "rtsp://127.0.0.1:554/",
    "device_xml": "http://127.0.0.1:8875/desc.xml",
    "m3u": "http://127.0.0.1:8875/channels.m3u",
    "xmltv": "http://127.0.0.1:8875/epg/xmltv.xml",
    "clock": "http://127.0.0.1:8875/api/clock",
    "schema": "http://127.0.0.1:8875/api/schema",
    "config_schema": "http://127.0.0.1:8875/api/config/schema",
    "status": "http://127.0.0.1:8875/api/status",
    "topology": "http://127.0.0.1:8875/api/topology",
    "playback_diagnostics": "http://127.0.0.1:8875/api/playback/diagnostics"
  },
  "test_env": {
    "SATIP_TEST_HTTP_URL": "http://127.0.0.1:8875",
    "SATIP_TEST_RTSP_URL": "rtsp://127.0.0.1:554/"
  },
  "catalog": {
    "service_count": 5,
    "mux_count": 4,
    "source": "built_in",
    "fixture_path": "fixtures/astra-19.2e-dach.yaml"
  },
  "features": {
    "custom_catalogs": true,
    "compatibility_evidence": true,
    "compatibility_profiles": true,
    "shared_mux_media": false,
    "paced_ts_muxrate": false,
    "live_eit_slots": false,
    "receiver_sid_tuning": false,
    "sanitized_probe_import": true,
    "dvb_si_basics": true,
    "xmltv_epg": true,
    "eit_present_following": true,
    "frontend_lifecycle": true,
    "frontend_telemetry": true,
    "hardware_status": true,
    "multi_server_topology": true,
    "monotonic_media_timing": true,
    "per_service_media": true,
    "playback_diagnostics": true,
    "playback_observability": true,
    "rtcp_app_status": true,
    "rtsp_interleaved_tcp": true,
    "rtsp_rtp_smoke": true,
    "runtime_scenarios": true,
    "scenario_timelines": true
  },
  "runtime": {
    "tuners": 2,
    "scenario": "normal",
    "profile": "generic-satip-1.2",
    "readiness_path": "/api/agent/context",
    "reset_path": "/api/reset",
    "scenario_path": "/api/scenario"
  },
  "compatibility": {
    "active_profile": "generic-satip-1.2",
    "available_profiles": [
      "generic-satip-1.2",
      "spec",
      "minisatip",
      "tvheadend",
      "triax-tss400",
      "telestar-digibit-r1",
      "kathrein-exip",
      "digital-devices-octopus-net"
    ],
    "corpus_path": "docs/compatibility/servers.md"
  }
}
```

Use this endpoint as the readiness probe for agent-driven client tests.

## `GET /api/schema`

Returns the versioned lab API schema. See [api-schema.md](api-schema.md).

## `GET /api/clock`

Returns the current lab clock used for deterministic XMLTV generation:

```json
{
  "mode": "fixed",
  "now": "2026-03-29T01:30:00+01:00",
  "tz": "Europe/Berlin"
}
```

See [epg.md](epg.md) for clock semantics.

## `GET /api/topology`

Returns the deterministic topology document used for client tests. Without
`SATIP_LAB_TOPOLOGY`, the endpoint returns a single device matching the active
server configuration. When `SATIP_LAB_TOPOLOGY` points to a YAML fixture, it
returns the configured device identities, tuner pools, profile-specific
description paths, and any intentionally stale `LOCATION` values:

```json
{
  "devices": [
    {
      "id": "lab-a",
      "friendly_name": "SATIP Twin",
      "profile": "generic-satip-1.2",
      "public_host": "127.0.0.1",
      "http_port": 18875,
      "rtsp_port": 1554,
      "tuners": 2,
      "location": "http://127.0.0.1:18875/desc.xml",
      "stale_location": false,
      "description_path": "/desc.xml"
    }
  ]
}
```

Topology fixtures are a deterministic lab contract for discovery and selection
tests. In multicast-limited CI, prefer explicit endpoint configuration from
this document or run separate simulator service containers with SSDP disabled.

## `GET /epg/xmltv.xml`

Returns deterministic XMLTV for the active catalog. The endpoint sets `Content-Type: application/xml; charset=utf-8` and `Last-Modified` relative to the lab clock.

See [epg.md](epg.md) for the XMLTV contract, timestamp format, schedule density, and EPG scenarios.

## `GET /api/status`

Returns the full lab state:

```json
{
  "tuners": [
    {
      "id": 1,
      "state": "idle",
      "frontend": {
        "state": "idle",
        "signal_strength": 0,
        "snr_db": 0,
        "ber": 0,
        "per": 0,
        "lock_ms": 0
      }
    }
  ],
  "sessions": [],
  "events": [],
  "hardware": {
    "lab_only": true,
    "started_at": "2026-06-09T18:00:00Z",
    "uptime_ms": 1234,
    "identity": {
      "friendly_name": "satip-lab",
      "manufacturer": "e12media",
      "model": "SAT>IP Lab Server",
      "profile": "generic-satip-1.2",
      "firmware": "satip-lab simulated"
    },
    "streams": {
      "active": 0,
      "playing": 0,
      "setup": 0,
      "paused": 0
    },
    "tuners": {
      "total": 1,
      "in_use": 0,
      "idle": 1
    },
    "network": {
      "http_port": 8875,
      "rtsp_port": 554,
      "ssdp_port": 1900,
      "rtsp_sessions": 0,
      "rtp_streams": 0,
      "frontend_locks": 0,
      "recent_events": 0
    }
  }
}
```

The `hardware` object is lab-owned and deterministic. It is intended for
debugging and client tests that expect hardware-like status visibility; it is
not a vendor management API and does not claim real RF measurements.

## `GET /api/catalog`

Returns the active catalog with `muxes` and `services`.

## `GET /api/muxes`

Returns mux/transponder-like lab entries:

```json
[
  {
    "id": "src1-11494h-22000-dvbs2",
    "src": 1,
    "freq": 11494,
    "pol": "h",
    "sr": 22000,
    "msys": "dvbs2"
  }
]
```

## `GET /api/services`

Returns services/channels:

```json
[
  {
    "id": "das-erste-hd",
    "number": 1,
    "name": "Das Erste HD",
    "group": "DE",
    "tvg_id": "daserste.de",
    "mux_id": "src1-11494h-22000-dvbs2",
    "service_id": 1001,
    "pmt_pid": 5100,
    "video_pid": 5101,
    "audio_pid": 5102
  }
]
```

## `GET /api/tuners`

Returns tuner state. A tuned tuner includes its mux, session ids, and
deterministic frontend telemetry. Normal `SETUP` allocates a tuner in
`state=tuning`; after the deterministic `lock_ms=250` window, status reports
`state=locked`. Timeline recovery from `lock_loss` reports `state=recovering`
for the same deterministic lock window before returning to locked.

```json
[
  {
    "id": 1,
    "state": "tuned",
    "mux_id": "src1-11494h-22000-dvbs2",
    "sessions": ["00000001"],
    "frontend": {
      "state": "locked",
      "signal_strength": 88,
      "snr_db": 13.5,
      "ber": 0,
      "per": 0,
      "lock_ms": 250,
      "last_lock_change": "2026-06-09T12:00:00Z"
    }
  }
]
```

Frontend `state` is one of `idle`, `tuning`, `locked`, `degraded`, `lost`, or `recovering`.
The values are synthetic and deterministic, intended for client status and
retry tests rather than real RF measurement.

## `GET /api/sessions`

Returns active RTSP lab sessions. Session objects include RTP packet and byte
counters, and add timing/transport fields as their corresponding lifecycle
events occur: RTSP `SETUP`, RTSP `PLAY`, and successful RTP sends.

## `GET /api/playback/diagnostics`

Returns one diagnostics object per active RTSP session. The summary is derived
from session observability and the active runtime scenario, and includes service
id, scenario, RTP destination and ports or interleaved channels, first RTP sent
timestamp, packet/byte counters, observed packet rate after first RTP,
continuity-error state, and intentional impairment flags such as
`malformed_psi`, `delayed_psi`, and `continuity_counter_errors`. Exact
continuity-error counts are omitted unless the active telemetry can report them.

## `GET /api/events`

Returns recent lab events such as `session_setup`, `play_started`,
`rtp_first_packet_sent`, bounded `rtp_packet_progress`, `session_closed`,
`tuner_busy`, and `reset`.

## `GET /api/scenario`

Returns the active runtime scenario:

```json
{
  "name": "normal",
  "description": "Normal SAT>IP simulator behavior."
}
```

## `POST /api/scenario`

Changes the active runtime scenario:

```json
{
  "name": "epg_gap",
  "service_id": "arte-hd",
  "duration_min": 60
}
```

Alternatively, post a deterministic timeline. Steps use elapsed milliseconds
from the time the request is accepted. The first step must start at `0`.

```json
{
  "timeline": [
    {"at_ms": 0, "name": "normal"},
    {"at_ms": 1000, "name": "signal_degraded", "mux_id": "src1-11362h-22000-dvbs2"},
    {"at_ms": 2500, "name": "lock_loss", "mux_id": "src1-11362h-22000-dvbs2"}
  ]
}
```

`GET /api/scenario` returns the active step plus timeline status while a
timeline is active:

```json
{
  "name": "signal_degraded",
  "description": "Expose degraded deterministic RF frontend telemetry while allowing RTSP setup and playback.",
  "mux_id": "src1-11362h-22000-dvbs2",
  "timeline": {
    "active": true,
    "step_index": 1,
    "elapsed_ms": 1500,
    "steps": [
      {"at_ms": 0, "name": "normal"},
      {"at_ms": 1000, "name": "signal_degraded", "mux_id": "src1-11362h-22000-dvbs2"},
      {"at_ms": 2500, "name": "lock_loss", "mux_id": "src1-11362h-22000-dvbs2"}
    ]
  }
}
```

Posting a normal scenario object clears any active timeline. Invalid timeline
steps return `400 Bad Request` and leave the current scenario unchanged.

Supported values:

| Name | Behavior |
| --- | --- |
| `normal` | Normal SAT>IP simulator behavior. |
| `no_signal` | Valid RTSP `SETUP` requests return `503 Service Unavailable` with `Reason: no signal`; no tuner or session is allocated. |
| `bad_m3u` | `/channels.m3u` returns deliberately malformed playlist content with a stable `satip-lab:bad_m3u` marker and no usable RTSP URLs. |
| `tuner_busy` | Valid RTSP `SETUP` requests return `503 Service Unavailable` with `Reason: tuner busy`; no tuner or session is allocated. |
| `tuner_wedged` | Valid RTSP `SETUP` requests return `503 Service Unavailable` with `Reason: tuner wedged`; no tuner or session is allocated until `POST /api/reset` clears the wedged fault. |
| `cold_boot` | RTSP responses are delayed by a deterministic 750 ms to mimic cold-boot startup latency. |
| `rtp_stop` | RTSP `SETUP` and `PLAY` succeed, then RTP stops after a short deterministic packet burst without an explicit `TEARDOWN`. |
| `rtp_blackhole` | RTSP `SETUP` and `PLAY` succeed, the RTSP session remains alive, and all RTP packets are dropped. |
| `slow_rtsp` | RTSP responses are delayed by a deterministic 250 ms. |
| `malformed_psi` | RTP keeps valid packet framing while generated PAT/PMT table headers are deliberately corrupted. |
| `rtp_loss` | RTP drops every third packet after `PLAY`. |
| `rtp_jitter` | RTP adds deterministic 40 ms timing jitter to every third packet. |
| `delayed_psi` | RTSP `SETUP` and `PLAY` succeed, then the initial RTP packets carrying startup PAT/PMT evidence are delayed before normal RTP resumes. |
| `cc_errors` | RTP keeps packet framing while MPEG-TS continuity counters are deliberately corrupted. |
| `epg_gap` | `/epg/xmltv.xml` omits a deterministic programme window for a targeted service or mux. |
| `epg_mismatch` | `/epg/xmltv.xml` changes the ZDF HD XMLTV channel id to `zdf-mismatch.invalid`. |
| `epg_stale` | `/epg/xmltv.xml` returns normal XMLTV content with `Last-Modified` set 48 hours before the lab clock. |
| `signal_degraded` | RTSP setup/play still succeed, while targeted `/api/tuners` frontend telemetry reports `state=degraded`, reduced signal/SNR, and non-zero BER/PER. |
| `lock_loss` | RTSP setup/play still succeed, while targeted `/api/tuners` frontend telemetry reports `state=lost`, zero signal/SNR, and high BER/PER. When a timeline returns from `lock_loss` to `normal`, the targeted frontend reports `state=recovering` for the deterministic lock window. |
| `signal_recovery` | RTSP setup/play still succeed, while targeted `/api/tuners` frontend telemetry reports `state=recovering` before returning to locked after the deterministic lock window. |
| `slow_lock` | RTSP setup/play still succeed, while targeted `/api/tuners` frontend telemetry reports `state=tuning` and `lock_ms=1200`. |

Unknown scenario names return `400 Bad Request` and leave the active scenario unchanged.
Optional `service_id` and `mux_id` fields scope tune-aware RTSP/RTP scenarios,
RF frontend telemetry scenarios, and `epg_gap`, to one service, one mux, or the
intersection of both. Untargeted scenarios remain global. Unknown service or mux
IDs return `400 Bad Request` and leave the active scenario unchanged.

HTTP-only `bad_m3u`, XMLTV-wide `epg_mismatch` and `epg_stale`, pre-tune `tuner_busy`, `tuner_wedged`, `cold_boot`, `slow_rtsp`, and `normal` behavior are global because there is no resolved service or mux context when those effects are applied. Supplying `service_id` or `mux_id` with a global scenario returns `400 Bad Request`.

`epg_gap` also accepts `duration_min`; if omitted, the gap is 60 minutes from the lab clock.

Agent context scenario entries also include `client_expectation_hint` when the
scenario has a deterministic client-observable symptom. RTP hints document
packet stop counts, loss cadence, jitter delay, continuity-counter corruption,
and malformed PSI expectations. Frontend telemetry hints document expected
`/api/tuners` values so client evidence can be generated without reading
simulator source.

## `POST /api/reset`

Clears sessions and tuner state, then records a `reset` event.

This endpoint clears the lab model, active RTSP sessions, and active RTP senders owned by the simulator process. It does **not** change the active runtime scenario; use `POST /api/scenario` for that. The `tuner_wedged` fault is the exception: reset clears that wedged hardware state and restores `normal`.

### Optional control listener

In [strict or bare mode](supported-profile.md#receiver-modes), use the loopback control port for all lab endpoints. In agent context, `urls.http_base_url` and `urls.device_xml` identify the receiver. `urls.m3u` is empty in bare mode. Lab API URLs, XMLTV and `test_env.SATIP_TEST_HTTP_URL` point to the harness. Feature flags include `strict_receiver`, `receiver_m3u`, `receiver_xmltv`, `rtp_udp`, `rtsp_interleaved_tcp`, `pid_filtering` and `media_eit`. The latter reports configuration only.
