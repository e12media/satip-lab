#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 2 ]]; then
  echo "Usage: $0 SERVICE_MEDIA_DIRECTORY MUX_DIRECTORY" >&2
  exit 2
fi
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
media="$1"
out="$2"
mkdir -p "$out"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

# These services share the 11494 H transponder in the bundled 25-service catalog.
# Generate a distinct second audio track for Das Erste.
ffmpeg -nostdin -hide_banner -loglevel error -y \
  -i "$media/das-erste-hd.ts" -i "$media/arte-hd.ts" \
  -f lavfi -i 'sine=frequency=880:sample_rate=32000' \
  -map 0:v:0 -map 0:a:0 -map 2:a:0 -map 1:v:0 -map 1:a:0 \
  -c copy -c:a:1 aac -b:a:1 64k -filter:a:1 'asetpts=PTS+1024' \
  -metadata:s:a:0 language=deu -metadata:s:a:1 language=eng \
  -shortest -streamid 0:5101 -streamid 1:5102 -streamid 2:5103 \
  -streamid 3:5201 -streamid 4:5202 \
  -program 'program_num=1001:title=Das Erste HD:st=0:st=1:st=2' \
  -program 'program_num=1003:title=arte HD:st=3:st=4' \
  -mpegts_pmt_start_pid 5098 -mpegts_transport_stream_id 1 \
  -mpegts_original_network_id 1 -muxrate 6000000 -f mpegts "$tmp/stable.ts"

python3 "$root/tool/switch_hardware_mux.py" "$tmp/stable.ts" "$out/src1-11494h-22000-dvbs2.ts"
