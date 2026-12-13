# Supported Simulation Profile

Version: **v1.8-lab** (Go implementation)

This document defines what `satip-lab` guarantees for clients. Anything not listed here is **not simulated**.

For a side-by-side comparison with real SAT>IP hardware behavior, see [support-matrix.md](support-matrix.md).

## Endpoints

| Endpoint | Path / port | Content |
|----------|-------------|---------|
| HTTP | `{PUBLIC_HOST}:{PUBLIC_HTTP_PORT}` | Status, XML, M3U, XMLTV |
| RTSP | `{PUBLIC_HOST}:{PUBLIC_RTSP_PORT}` | Session control |
| SSDP | UDP `1900` | M-SEARCH responses (disable with `SATIP_LAB_SSDP_PORT=0`) |
| Lab API | `/api/config/schema`, `/api/clock`, `/api/schema`, `/api/status`, `/api/topology`, `/api/catalog`, `/api/muxes`, `/api/services`, `/api/tuners`, `/api/sessions`, `/api/events`, `/api/scenario`, `/api/reset` | JSON lab state and runtime scenarios — see `docs/api.md` |

## Topology Fixtures

Set `SATIP_LAB_TOPOLOGY` to a YAML fixture when a client test needs a
deterministic view of multiple SAT>IP devices. The fixture is exposed through
`GET /api/topology` and can represent distinct device ids, duplicate friendly
names, per-device tuner counts, profile-specific description paths, advertised
HTTP/RTSP ports, and intentionally stale `LOCATION` URLs.

Example:

```yaml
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
```

The default runtime remains a single server. For end-to-end multi-device
streaming in CI, run separate simulator service containers or processes with
distinct ports and `SATIP_LAB_SSDP_PORT=0`, then feed their endpoints to the
client from `/api/topology` or the CI matrix.

## Device description

- UPnP root with `deviceType` = `urn:ses-com:device:SatIPServer:1`
- UPnP `specVersion` `1.0` and stable root `configId="1"`
- Fields: `friendlyName`, `manufacturer`, `modelName`, optional `modelNumber`, `UDN`, `presentationURL`
- SAT>IP extensions: `satip:X_SATIPCAP` advertises synthetic DVB-S2 tuner capacity as `DVBS2-{SATIP_LAB_TUNERS}`, and `satip:X_SATIPM3U` points to the active profile's M3U path.
- `SATIP_LAB_PROFILE` changes advertised identity for compatibility tests. Metadata-only profiles do not add undocumented RTSP quirks.

## Channel list (M3U)

By default, five fixed DACH-oriented services are exposed with Astra 19.2E-style tuning params:

| # | Name |
|---|------|
| 1 | Das Erste HD |
| 2 | ZDF HD |
| 3 | arte HD |
| 4 | 3sat HD |
| 5 | phoenix HD |

Each entry includes `tvg-id`, `tvg-name`, `group-title`, and an RTSP URL with `src`, `freq`, `pol`, `msys`, `sr`, `pids`.

Services are grouped into a deterministic lab catalog of muxes. Das Erste HD and arte HD share one mux; the other services use separate muxes. Tuning params are validated against this catalog during RTSP `SETUP`.

Set `SATIP_LAB_CATALOG` or `--catalog` to load a YAML service catalog instead. The bundled `fixtures/astra-19.2e-dach.yaml` fixture contains 25 DACH-oriented services and is also available in the Docker image at `/app/fixtures/astra-19.2e-dach.yaml`. See `docs/catalog.md`.

The default profile serves `/desc.xml` and `/channels.m3u`. Profiles may
advertise another descriptor or M3U path; for example
`SATIP_LAB_PROFILE=tvheadend` advertises and serves `/satip_server/desc.xml`
and `/channellist.m3u`.

## Compatibility profiles

`SATIP_LAB_PROFILE=generic-satip-1.2` is the default profile. Available profiles:

- `generic-satip-1.2`
- `spec`
- `minisatip`
- `tvheadend`
- `triax-tss400`
- `telestar-digibit-r1`
- `kathrein-exip`
- `digital-devices-octopus-net`

Profiles affect SSDP `SERVER`/`ST`/`USN`/`LOCATION`, device XML identity,
advertised M3U path, and RTSP behavior knobs. The public corpus lives under
`docs/compatibility/`. Profiles below `captured-trace` confidence keep
spec-compatible RTSP behavior and use the normal lab RTP/tuner model.

`SATIP_LAB_VENDOR_PROFILE` remains as an RTSP profile selector alias. Prefer `SATIP_LAB_PROFILE` for new configurations.

## XMLTV EPG

- `GET /epg/xmltv.xml` returns deterministic XMLTV for the active catalog.
- XMLTV `channel id` equals the M3U `tvg-id`; XMLTV `display-name` equals the M3U `tvg-name`.
- Timestamps use XMLTV `YYYYMMDDhhmmss +ZZZZ` format in `Europe/Berlin`.
- Default `SATIP_LAB_EPG_CLOCK` is `fixed:2026-03-29T01:30:00+01:00`, so the default 24-hour window crosses the Berlin DST spring-forward transition.
- `GET /api/clock` returns the active EPG clock.
- Schedule density is mixed by service for realistic client list behavior. See `docs/epg.md`.

## In-stream SI

- Generated synthetic service TS includes minimal DVB EIT present/following sections on PID `0x0012`.
- EIT p/f uses table id `0x4E`, section `0` for present and section `1` for following.
- EIT event names and timing are derived from the same deterministic `SATIP_LAB_EPG_CLOCK` schedule model as XMLTV.
- Generated synthetic service TS includes a minimal SDT actual section on PID `0x0011` with provider `satip-lab` and the tuned service name.
- Generated synthetic service TS includes a minimal NIT actual section on PID `0x0010` with network name `satip-lab DVB-S2`.
- Runtime `epg_gap` suppresses generated EIT p/f for the targeted service or mux while synthetic media packets continue.
- Runtime `epg_mismatch` remains XMLTV-only; EIT stays bound to the tuned service id.
- Runtime `epg_stale` affects HTTP `Last-Modified` only and does not change TS packets.
- SI tables are generated only for synthetic service TS. `SATIP_LAB_TS_PATH`, `SATIP_LAB_MEDIA_DIR`, and decodable sample profiles are served unchanged.

## RTSP

The default compatibility profile preserves the stable v1 RTSP behavior:
`Session` and `Transport` header casing, numeric zero-padded session ids,
`Session: <id>;timeout=60` on `SETUP`, `SETUP` allowed without prior `DESCRIBE`,
and `503 Service Unavailable` for tuner-busy behavior. See
[vendor-profiles/spec.md](vendor-profiles/spec.md).

| Method | Behavior |
|--------|-----------|
| OPTIONS | `200`, advertises `OPTIONS, DESCRIBE, SETUP, PLAY, PAUSE, TEARDOWN, GET_PARAMETER` |
| DESCRIBE | `200`, minimal `application/sdp` body for client compatibility checks |
| SETUP | `200`, `Session`, `Transport` with UDP client ports or requested TCP interleaved channels |
| PLAY | `200`, `Session`, starts RTP MPEG-TS to client RTP port or RTSP TCP interleaved channel; accepts `pids`, `addpids`, and `delpids` control updates |
| PAUSE | `200`, `Session`, stops RTP while keeping the simulated tuner/session allocated |
| TEARDOWN | `200`, `Session`, stops RTP |
| GET_PARAMETER | `200`, `Session`, validates the RTSP session as a keepalive |

- Responses terminated with `\r\n\r\n`.
- CSeq echoed from request.
- `SETUP` uses `Transport: ... destination=IP` when supplied; otherwise it sends RTP to the RTSP TCP peer address.
- `SETUP` accepts `Transport: RTP/AVP/TCP;unicast;interleaved=<rtp>-<rtcp>` and replies with matching interleaved channels. `PLAY` then emits SAT>IP-compatible `$` frames on the RTSP TCP connection.
- RTSP sessions advertise `timeout=60`; valid RTSP requests with a `Session` header refresh activity, and a background reaper expires idle sessions.
- `SETUP` allocates or shares a simulated tuner for the requested mux.
- `pids`, `addpids`, and `delpids` update the lab session PID set for client compatibility. `pids=all` is represented as `pids_all: true` in lab state. Malformed or out-of-range PID values are rejected with `400 Bad Request`; explicit `delpids=<pid>` from all-mode is rejected because exclusions are not modeled. Generated RTP remains the deterministic service payload.
- Unknown tuning/service requests return `404 Not Found`.
- Tuner exhaustion returns `503 Service Unavailable` (lab allocator).

### Scenarios

**Startup (env):**

| `SATIP_LAB_SCENARIO` | Effect |
|----------------------|--------|
| `normal` | Default; lab handles tuner allocation and `503` on exhaustion |
| `tuner_busy` | Every `SETUP` → `503 Service Unavailable` (before lab allocation) |

**Runtime (lab API):** `GET`/`POST /api/scenario`

| Runtime scenario | Effect |
|------------------|--------|
| `normal` | Default lab behavior |
| `no_signal` | Valid `SETUP` → `503` with `Reason: no signal`; no tuner allocated |
| `bad_m3u` | `/channels.m3u` returns malformed playlist content for import/parser tests |
| `tuner_busy` | Valid `SETUP` → `503` with `Reason: tuner busy`; no tuner allocated |
| `tuner_wedged` | Valid `SETUP` → `503` with `Reason: tuner wedged` until `POST /api/reset` clears the fault |
| `rtp_stop` | `PLAY` succeeds, RTP starts, then packet sending stops after a short deterministic burst |
| `rtp_blackhole` | `PLAY` succeeds and the RTSP session remains alive while all RTP packets are dropped |
| `slow_rtsp` | RTSP responses are delayed by 250 ms |
| `cold_boot` | RTSP responses are delayed by a deterministic 750 ms cold-boot style delay |
| `malformed_psi` | RTP/TS framing remains valid, but generated PAT/PMT table headers are corrupted |
| `rtp_loss` | Every third RTP packet is dropped |
| `rtp_jitter` | Every third RTP packet is delayed by 40 ms |
| `delayed_psi` | Initial RTP packets carrying startup PAT/PMT evidence are delayed before normal RTP resumes |
| `cc_errors` | MPEG-TS continuity counters are corrupted while packet framing is preserved |
| `epg_gap` | XMLTV omits a deterministic programme window for a targeted service or mux |
| `epg_mismatch` | XMLTV uses `zdf-mismatch.invalid` for ZDF HD instead of the M3U `tvg-id` |
| `epg_stale` | XMLTV `Last-Modified` is 48 hours before the lab clock |
| `signal_degraded` | RTSP setup/play still succeed while targeted tuner frontend telemetry reports degraded signal/SNR and non-zero BER/PER |
| `lock_loss` | RTSP setup/play still succeed while targeted tuner frontend telemetry reports lost lock, zero signal/SNR, and high BER/PER |
| `signal_recovery` | RTSP setup/play still succeed while targeted tuner frontend telemetry reports recovering state before returning to locked |
| `slow_lock` | RTSP setup/play still succeed while targeted tuner frontend telemetry reports tuning state and `lock_ms=1200` |

See `docs/api.md` for request/response shapes.

## RTP

- Payload type **33** (MP2T)
- Unicast UDP to `client_port` from SETUP
- TCP interleaved RTP over the RTSP connection when SETUP requests `RTP/AVP/TCP;interleaved=<rtp>-<rtcp>`.
- ~1316 byte TS chunks, ~10 ms pacing
- Runtime `rtp_stop` scenario limits RTP to a short deterministic burst after successful `PLAY`.
- Runtime `malformed_psi` scenario corrupts generated PAT/PMT table headers while keeping RTP and MPEG-TS packet boundaries intact.
- Runtime `rtp_loss`, `rtp_jitter`, and `cc_errors` scenarios apply deterministic RTP/TS impairments for repeatable client tests.
- `/api/agent/context` includes client expectation hints for deterministic RTP scenarios, including the `rtp_stop` packet count, `rtp_loss` cadence, `rtp_jitter` delay, and expected parser or recovery symptom.
- By default, each service gets distinct generated MPEG-TS packets with PAT/PMT-shaped PSI, minimal EIT p/f, minimal SDT/NIT, PES-like audio/video payloads, and service-specific markers.
- If `SATIP_LAB_SAMPLE_PROFILE=h264_aac_short`, ZDF HD uses a generated H.264/AAC MPEG-TS test pattern; all other services keep distinct synthetic TS.
- If `SATIP_LAB_SAMPLE_PROFILE=h264_silent`, ZDF HD uses the same style of H.264 test pattern with silent AAC audio for audio-selection and muted-audio behavior tests.
- If `SATIP_LAB_MEDIA_DIR` points to a directory, readable files named `<service-id>.ts` are looped for matching services. Missing service files fall back to the selected sample profile or synthetic TS.
- If `SATIP_LAB_TS_PATH` points to a readable file, that file is looped for every service instead.
- Looped MPEG-TS files use one offset for PCR, PTS, and DTS. Regular video PTS determines the loop duration when it fits all timestamp tracks. Other files use an estimate from PCR or PES timestamps. Per-PID TS continuity counters and RTP sequence numbers and timestamps carry across repeats. The `cc_errors` scenario preserves its intentional counter corruption.
- For regular video loops, the lab trims trailing ADTS AAC frames that start at or beyond the next repeat when the final audio PES fits in a single TS packet. Other audio payloads are passed through. Use sample-aligned fixtures for sample-exact audio.

## RTCP

- Active `PLAY` sessions emit compound RTCP packets with Sender Report, SDES, and SAT>IP APP `SES1` status sections.
- UDP sessions send RTCP to the negotiated RTCP client port, normally the second port from `client_port=<rtp>-<rtcp>`.
- TCP interleaved sessions send RTCP as `$` frames on the negotiated RTCP interleaved channel.
- RTCP status is emitted immediately after playback starts and then about every 200 ms by default while streaming remains active; compatibility profile metadata can tune the interval.
- The APP status string uses deterministic lab telemetry: `ver=1.2;src=<src>;tuner=<id>,<level>,<lock>,<quality>,<freq>,<pol>,<msys>,<sr>;pids=<pids>`.
- `level` comes from the synthetic frontend `signal_strength`; `lock` reflects frontend state; `quality` is a deterministic SNR-derived 0-15 value.
- Runtime `signal_degraded`, `lock_loss`, `signal_recovery`, and `slow_lock` scenarios are visible through RTCP APP status as well as `/api/tuners`.
- Incoming client RTCP receiver reports are not interpreted beyond keeping normal RTSP/RTP behavior deterministic.

## Lab model

- `SATIP_LAB_TUNERS` controls the simulated tuner count.
- Sessions on the same mux share one tuner.
- Sessions on different muxes consume separate tuners.
- `GET /api/tuners` and `GET /api/status` expose deterministic synthetic frontend telemetry for each tuner: `state`, `signal_strength`, `snr_db`, `ber`, `per`, `lock_ms`, and `last_lock_change`.
- `GET /api/status` also includes a nested lab-only `hardware` block with uptime, profile-aware identity metadata, stream counts, tuner counts, and simple network counters.
- Normal `SETUP` moves a tuner through `state=tuning` to `state=locked` after a deterministic 250 ms lock window. Same-mux sessions share the same frontend lifecycle.
- `signal_degraded`, `lock_loss`, and `slow_lock` provide deterministic RF-like status variants for client UI and retry tests. Timeline recovery from `lock_loss` reports `state=recovering` for the normal lock window before returning to locked.
- `TEARDOWN` releases the session and frees a tuner once no sessions remain on its mux.
- Lab state and active RTP senders are kept in memory and reset on process restart or `POST /api/reset`.
- `POST /api/scenario` changes the runtime lab scenario; unknown names return `400` and leave the scenario unchanged.
- `POST /api/scenario` accepts optional `service_id` and `mux_id` fields for tune-aware RTSP/RTP scenarios, RF frontend telemetry scenarios, and `epg_gap`. HTTP-only, XMLTV-wide, and pre-tune effects remain global.
- `POST /api/scenario` also accepts a deterministic `timeline` array. Timeline steps use elapsed milliseconds from the accepted request, expose active timeline state through `GET /api/scenario`, and are cleared by posting a normal scenario object.

## Not simulated

- RECORD
- Real RF signal strength, BER, SNR, or frontend hardware measurement
- Real DVB scanning or RF signal acquisition
- Real broadcast EPG feeds or full DVB EIT schedule generation
- Full DVB SI scanning, bouquet tables, regional NIT variants, or complete descriptor coverage
- Vendor SAT>IP management APIs beyond the lab-owned status page
- HTTPS
- Authentication and vendor-specific management APIs
- Non-spec vendor quirks unless backed by a documented captured trace or owned-hardware profile

## Client compatibility intent

Designed for SAT>IP client tests such as:

- SSDP discovery and device description fetch
- M3U import and RTSP URL parsing (tuning query parameters)
- XMLTV EPG import, channel mapping, Now/Next behavior, DST handling, and stale-data diagnostics
- DVB EIT present/following parser fallback against generated synthetic TS
- RTSP session setup and teardown
- Tuner pool exhaustion and same-mux sharing (via lab + RTSP)
- Frontend telemetry UI and retry handling through deterministic `/api/tuners` state
- Hardware-style status UI and management surface checks through deterministic `/api/status` fields
- RTCP APP tuner status parsing for signal-quality UI and lock-state handling
- RTP MPEG-TS playback (distinct synthetic TS per service, per-service files via `SATIP_LAB_MEDIA_DIR`, one decodable ZDF HD sample profile, or one file via `SATIP_LAB_TS_PATH`)
- Lab observability (`GET /api/status`, `/api/tuners`, `/api/events`)

**Not** a substitute for validation against real SAT>IP hardware or full servers such as minisatip.

## Inline service icons

Set `SATIP_LAB_DVB_LOGOS` or `--dvb-logos` to `generated` for deterministic, per-service test patterns or a directory of operator-provided `<service-id>.png` files. Mount the directory read-only when using Docker. The default is off. No broadcaster artwork is bundled. Missing or invalid files leave the service unchanged. Use PNGs up to 256 × 256 pixels and 880 bytes to fit even long generated service names. The complete SDT including descriptors and CRC must fit in 1024 bytes.

The Lab emits inline PNGs in the SDT actual service descriptor loop on PID 17 using [EN 300 468 §6.4.7](https://www.etsi.org/deliver/etsi_en/300400_300499/300468/01.17.01_60/en_300468v011701p.pdf#page=115), tag 0x7f, extension 0, icon ID 1. Clients must assemble multiple TS packets and numbered descriptors. No changes are made to M3U or XMLTV.

Generated transports support the full catalog. For per-service media or a bundled sample the Lab only extends a matching single-service, single-packet, single-section SDT with one service descriptor and identical repetitions. At least one repetition must have enough null packets for a complete icon. If it does, repetitions without enough space become stuffing to avoid mixing SDT versions. Timing, packet positions, video, audio and other PIDs are preserved. Incompatible sections and the global `SATIP_LAB_TS_PATH` override pass through unchanged. Use the synthetic profile for predictable coverage irrespective of media files.

## Receiver modes

The default `lab` keeps the alias paths, lab HTTP API and full service payload described above. For receiver-only tests, set `SATIP_LAB_RECEIVER_MODE=strict`. Only the profile's advertised device description and playlist are served. Unknown routes, API calls and XMLTV return 404. Mode `bare` also removes the playlist and its XML advertisement. Supply your own tuning data. Set `SATIP_LAB_CONTROL_PORT` to a separate nonzero port to keep the usual lab endpoints on 127.0.0.1 in the server's network namespace. A container's loopback listener is for probes inside that namespace.

In either receiver mode SETUP can identify a service by its PMT alone. SETUP and PLAY PID sets apply to the actual TCP or UDP TS, including file loops. Excluded packets become PID 8191 stuffing to preserve pacing. PLAY updates leave the sender running. In-flight packets may arrive during a change. `pids=all` passes the selected source unchanged. The catalog models services sharing a tuner on one mux. It does not merge separate service files into one broadcast. Use a matching multi-program `SATIP_LAB_TS_PATH` when testing multiple programs on the wire.

`SATIP_LAB_TRANSPORT` accepts `both` (default), `tcp` (interleaved) or `udp` (unicast). A disallowed SETUP returns 461 before tuner allocation. Strict and bare modes require a single supported transport and explicit UDP client ports or TCP interleaved channels. The UDP destination must be the RTSP peer. Receiver modes omit the legacy fixed server_port hint.

The [Hardware Compatibility 2.0 fixture](compatibility/hardware-2.md) adds
opt-in shared media muxes, a higher constant TS bitrate and accelerated live
EIT, and demonstrates SID tuning and PMT-only startup in both receiver modes.

### Broadcast fixtures

Run `bash tool/generate_catalog_media.sh /tmp/lab-media --broadcast` with FFmpeg and libx264. Set `SATIP_LAB_MEDIA_DIR=/tmp/lab-media` and use the bundled 25-service catalog. Test patterns and tones include 720p H.264/AAC, two AAC tracks on ZDF (request PID 6121 too), 1080i H.264/AC-3 with a longer PAT interval on arte, 576i on 3sat and SD MPEG-2/MP2 on phoenix. These codec assignments and low bitrates are synthetic. The original subtitle-input workflow is unchanged.

With `SATIP_LAB_MEDIA_EIT=true`, matching single-program media files can carry EIT p/f in pairs of existing null slots. The generator's simple PAT and SDT layout, matching transport ID, service ID and PMT, and space for both sections are required. Inserted EIT uses the transport and original network IDs from SDT. The SDT present/following flag follows [EN 300 468, table 5](https://www.etsi.org/deliver/etsi_en/300400_300499/300468/01.17.01_60/en_300468v011701p.pdf#page=30). Existing EIT, global TS overrides and other PAT layouts are left alone. EIT reflects the schedule when the payload is prepared. This is a fixed loop, not a continuously advancing broadcast schedule. Use `SATIP_LAB_EPG_CLOCK=real` for current-time UI tests. Request PID 18 for EIT and PID 17 for SDT.
