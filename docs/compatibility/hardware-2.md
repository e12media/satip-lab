# Hardware Compatibility 2.0 lab fixtures

These are opt-in receiver fixtures built from generated MPEG-TS media. The
standalone receiver profiles continue to document only their collected evidence.

## Generate and start

```bash
mkdir -p /tmp/satip-hardware2
SATIP_LAB_FIXTURE_SECONDS=48 SATIP_LAB_FIXTURE_MUXRATE=6000000 \
  bash tool/generate_catalog_media.sh /tmp/satip-hardware2/media --broadcast
bash tool/generate_hardware_mux.sh /tmp/satip-hardware2/media /tmp/satip-hardware2/mux
go build -o /tmp/satip-hardware2/satip-lab ./cmd/satip-lab
/tmp/satip-hardware2/satip-lab --bind=127.0.0.1 --public-host=127.0.0.1 \
  --http-port=31275 --rtsp-port=31254 --ssdp-port=0 --control-port=31276 \
  --receiver-mode=strict --catalog=fixtures/astra-19.2e-dach.yaml \
  --media-dir=/tmp/satip-hardware2/media --mux-media-dir=/tmp/satip-hardware2/mux \
  --ts-muxrate=6000000 --media-eit --eit-event-seconds=5 --tuners=2
```

For bare mode use `--receiver-mode=bare --http-port=31285 --rtsp-port=31264
--control-port=31286`. Its device XML advertises no playlist. Strict mode
serves the advertised descriptor and playlist. Both modes accept unicast
transport, can be limited to UDP or TCP with `--transport`, and use the separate
loopback port for lab controls. Use the same TS muxrate for encoding and
playback. Other catalog muxes fall back to their per-service files. Leave the
global `--ts-path` unset to use shared mux fixtures.

## Tune and follow the multiplex

The shared frequency is `src=1&freq=11494&pol=h&msys=dvbs2&sr=22000`.
Append any of the following to that query.

| Variant | Query suffix |
|---|---|
| Shuffled Das Erste selection | `&pids=5102,17,5101,5100,0` |
| arte PMT only | `&pids=5200` |
| arte SID and default PIDs | `&sid=1003` |
| Das Erste SID and full multiplex | `&sid=1001&pids=all` |
| arte SID, full multiplex, extra tuning hints | `&sid=1003&pids=all&fec=23&mtype=8psk&plts=on&ro=0.35` |

SID selects the requested service on the specified mux for allocation and
diagnostics. `pids=all` sends the full multiplex. Strict and bare filter by PID
and replace excluded TS packets with null stuffing. On an existing session
use PLAY with `pids=0,17,18,5200,5201,5202` to replace a PMT-only filter, or use
`addpids` / `delpids` to modify it. Include PID 18 for EIT p/f.

The shared mux has Das Erste (SID 1001) and arte (SID 1003). In the second
half of the file, the PAT and PMTs transition from version 0 to version 1.
Das Erste PMT moves from 5100 to 5120, and video/primary/secondary audio move
from 5101/5102/5103 to 5111/5112/5113. arte retains its PIDs. The file wraps
back to version 0. Start with `pids=all` to observe both phases, or use PID 0
and update the filter as the tables change. The two Das Erste audio PIDs carry
different tones. The mux is a replay fixture. The transition can cut a GOP
and a player may reacquire at the next keyframe.

`--media-eit --eit-event-seconds=5` fills null packets and advances present and
following events every five seconds from the configured EPG origin. This is
an accelerated in-stream EIT schedule. XMLTV retains the regular schedule.

## Faults and cleanup

With one tuner, simultaneous requests for Das Erste and arte share it. A
different mux returns 503 while that tuner is held. TEARDOWN releases it.
While a session is playing, send a scenario timeline to the control endpoint
to exercise packet loss, interruption and recovery:

```bash
curl -fsS -H 'Content-Type: application/json' --data \
  '{"timeline":[{"at_ms":0,"name":"normal"},{"at_ms":1000,"name":"rtp_loss"},{"at_ms":3000,"name":"rtp_blackhole"},{"at_ms":5000,"name":"normal"}]}' \
  http://127.0.0.1:31276/api/scenario
```

For receiver restart, stop the owned foreground process with Ctrl-C and
rerun the same command. Reconnect and confirm decoding starts again and
`/api/sessions` contains only the new sessions. With a one-tuner receiver and
no other clients, run the packet-level verifier before starting your client:

```bash
python3 tool/verify_hardware_mux.py 31254 31276 --phases
python3 tool/verify_hardware_mux.py 31264 31286
```

## Import sanitized evidence

The source-level smoke probe emits local wire evidence. Keep that JSON private
when it contains receiver addresses or session values. Extract a replay summary
with the allowlisted fields before sharing it:

```bash
go run ./cmd/satip-lab-smoke --host 127.0.0.1 --rtsp-port 31254 --json > /tmp/receiver-probe.json
go run ./cmd/satip-lab-compat-evidence --import-probe --input /tmp/receiver-probe.json > /tmp/receiver-steps.json
SATIP_LAB_TEST_RTSP_TRANSCRIPT=/tmp/receiver-steps.json \
  go test -count=1 ./internal/simulator -run '^TestSanitizedRTSPTranscript$'
```

The import emits methods, numeric response status, and a fixed set of header
names. It omits header values, addresses, identifiers, and arbitrary text.
Record which implementation and source material were used separately.
