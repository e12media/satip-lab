# Hardware-free SatPI and minisatip reference servers

These are upstream SAT>IP binaries with generated MPEG-TS input. The SatPI
endpoint uses its FILE tuner directly. The minisatip endpoint receives
RTP/UDP from a private SatPI Child PIPE tuner on the dedicated Docker network.
Its predefined routes pace the generated TS files without re-encoding them. This
exercises a separate RTSP server and relay implementation while both paths
use the same generated transport streams, service IDs, and primary PIDs. Neither endpoint
is a capture from physical hardware.

The [SatPI source commit](https://github.com/Barracuda09/SATPI/tree/06ce49cf21603f75b69caf958f9dca1c2d2f1d7f)
and [minisatip source commit](https://github.com/catalinii/minisatip/tree/c810d6f21b7e4d26d73037af610532d0d29b42d0)
are pinned in the reference image. Docker builds the upstream binaries locally.

## Start the reference stack

Run from the Lab checkout with Docker, Go, and FFmpeg on PATH.

```bash
state="$(mktemp -d)"
SATIP_LAB_FIXTURE_SECONDS=12 SATIP_LAB_FIXTURE_MUXRATE=1052800 \
  bash tool/generate_catalog_media.sh "$state/media" --broadcast
bash tool/hardware2-reference.sh up "$state/config" "$state/media"
```

The generated [Astra catalog](../../fixtures/astra-19.2e-dach.yaml) contains shared
frequencies, and the SatPI FILE mapping chooses a file by frequency alone.
The reference playlists therefore use unique routing frequencies 12001 through
12025 MHz and preserve the catalog's service IDs and primary PIDs. The generated
`$state/config/services.csv` records the original and reference frequency, SID,
file name, and both tune URLs for each of the 25 services.

| Server | Host device description | Android emulator playlist | Android emulator RTSP |
|---|---|---|---|
| SatPI | `http://127.0.0.1:31375/desc.xml` | `http://10.0.2.2:31375/channellist.m3u` | `rtsp://10.0.2.2:31354/` |
| minisatip | `http://127.0.0.1:31475/desc.xml` | `http://10.0.2.2:31475/channellist.m3u` | `rtsp://10.0.2.2:31454/` |

Use the full tune URLs in the playlist, including the query. A fourth argument
to `up` sets the advertised host. Use `127.0.0.1` for direct host clients. The
launcher publishes only localhost TCP ports and disables SSDP. The reference
upstream instance uses internal TCP ports 31554 and 31575 with no published
ports. Its RTP/UDP traffic remains on the Docker network.

## Verify real media

```bash
python3 tool/hardware2-reference-probe.py "$state/config/services.csv"
```

The probe compares each served playlist with the generated 25-service mapping.
It performs SETUP and PLAY, receives interleaved RTP with MPEG-TS payload type
33 and checks the requested TS PIDs and packet alignment. It verifies successful
TEARDOWN and ten decoded video frames with an audio stream mapped in FFmpeg.
CSV output records media packet counts, first media packet latency from SETUP,
TS bytes, decoded video frames, and TEARDOWN status. To check one repeatable
sample, append `--service das-erste-hd`.

SatPI returns 404 to an initial DESCRIBE when no stream is set up. The verified
client sequence is SETUP, PLAY on the returned `com.ses.streamID`, media
reception and TEARDOWN, using `RTP/AVP/TCP;interleaved=0-1` in SETUP.
Both references use finite generated files. The private upstream reads them
at 1,052,800 bits/s. Restart the RTSP session to replay a file.
Each reference path has one virtual tuner. The probe verifies sequential channel
sweeps and may run one sweep against each endpoint simultaneously. Reference
results describe these exact server builds and inputs.

## Clean up

```bash
bash tool/hardware2-reference.sh down
```

This removes containers `satip-hardware2-satpi`,
`satip-hardware2-satpi-upstream` and `satip-hardware2-minisatip` and network
`satip-hardware2-reference` only when they carry the launcher ownership
label. The image `satip-hardware2-reference:local` and caller-owned media and
configuration directories remain available for reuse.
