#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 2 ]]; then
  echo "Usage: $0 OUTPUT_DIRECTORY DVB_SUBTITLE_INPUT.ts|--broadcast" >&2
  exit 2
fi

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
catalog="${root}/fixtures/astra-19.2e-dach.yaml"
out="$1"
subtitle_input="$2"
seconds="${SATIP_LAB_FIXTURE_SECONDS:-12}"
muxrate="${SATIP_LAB_FIXTURE_MUXRATE:-1052800}"
if [[ ! "$seconds" =~ ^[1-9][0-9]*$ || ! "$muxrate" =~ ^[1-9][0-9]*$ ]]; then
  echo "Fixture duration and muxrate must be positive integers" >&2
  exit 2
fi
if [[ "$subtitle_input" != --broadcast && "$(ffprobe -v error -select_streams s:0 -show_entries stream=codec_name \
  -of default=noprint_wrappers=1:nokey=1 "$subtitle_input")" != dvb_subtitle* ]]; then
  echo "DVB_SUBTITLE_INPUT must contain a DVB subtitle stream" >&2
  exit 1
fi
mkdir -p "$out"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

# The bundled catalog formats each service's PID tuple on one line.
awk '/^  - id:/ {id=$3}
     /^    pids: / {gsub(/\[|\]|,/, "", $0); print id, $4, $5, $6, ++n}' "$catalog" > "$tmp/services"
if [[ "$(wc -l < "$tmp/services" | tr -d '[:space:]')" != 25 ]]; then
  echo "Expected 25 services in $catalog" >&2
  exit 1
fi

# Render one source per media profile and remux it with each service's PIDs.
profiles=(sd hd interlaced multi-audio)
if [[ "$subtitle_input" == --broadcast ]]; then
  profiles+=(hd-ac3 sd-mp2)
fi
for profile in "${profiles[@]}"; do
  audio_opts=(-af "aresample=32000,asetpts=PTS+1024" -c:a aac -ar 32000 -b:a 64k)
  pattern=testsrc2
  size=1280x720
  rate=25
  # Reserve room for two audio tracks and TS overhead at the lab's fixed rate.
  video_opts=(-c:v libx264 -preset veryfast -tune zerolatency -pix_fmt yuv420p -g 25
              -b:v 575k -maxrate 695k -bufsize 270k)
  if (( muxrate >= 5000000 )); then
    size=1920x1080
    video_opts+=(-b:v 1900k -maxrate 2300k -bufsize 1800k)
  fi
  inputs=()
  extra_maps=()
  case "$profile" in
    sd) size=720x576 ;;
    hd-ac3)
      size=1920x1080
      rate=50
      # Keep the 1080i test pattern within the fixed lab bitrate.
      pattern=testsrc
      video_opts+=(-vf tinterlace=mode=interleave_top -flags +ilme+ildct -x264-params tff=1)
      audio_opts=(-af "asetpts=PTS+256" -c:a ac3 -ar 48000 -b:a 128k)
      ;;
    sd-mp2)
      size=720x576
      pattern=testsrc
      video_opts=(-c:v mpeg2video -pix_fmt yuv420p -g 12 -bf 0 -b:v 530k -maxrate 660k -bufsize 410k -qmax 31)
      audio_opts=(-af "asetpts=PTS+481" -c:a mp2 -b:a 128k -ar 48000)
      ;;
    interlaced)
      size=720x576
      rate=50
      video_opts+=(-vf tinterlace=mode=interleave_top -flags +ilme+ildct -x264-params tff=1)
      ;;
    multi-audio)
      inputs=(-f lavfi -i 'sine=frequency=880:sample_rate=48000')
      extra_maps=(-map 2:a -metadata:s:a:0 language=deu -metadata:s:a:1 language=eng)
      ;;
  esac
  if [[ "$subtitle_input" == --broadcast && "$profile" != sd-mp2 ]]; then
    # Keep one slice per picture even on hosts with many cores.
    video_opts+=(-threads:v 1)
  fi
  # At 32 kHz, 375 AAC frames span 12 seconds. Offset the encoder's
  # 1,024-sample delay so the first audio and video timestamps coincide.
  ffmpeg -nostdin -hide_banner -loglevel error -y \
    -f lavfi -i "${pattern}=size=${size}:rate=${rate}" \
    -f lavfi -i 'sine=frequency=440:sample_rate=48000' \
    "${inputs[@]+"${inputs[@]}"}" -map 0:v -map 1:a "${extra_maps[@]+"${extra_maps[@]}"}" \
    "${video_opts[@]}" "${audio_opts[@]}" -ac 2 -t "$seconds" -f mpegts "$tmp/$profile.ts"
done

while read -r id pmt video audio number; do
  case "$id" in
    das-erste-hd) profile=hd ;;
    zdf-hd) profile=multi-audio ;;
    arte-hd) profile=subtitles ;;
    3sat-hd) profile=interlaced ;;
    phoenix-hd) profile=sd ;;
    *-hd) profile=hd ;;
    *) profile=sd ;;
  esac
  if [[ "$subtitle_input" == --broadcast ]]; then
    case "$id" in
      arte-hd) profile=hd-ac3 ;;
      phoenix-hd) profile=sd-mp2 ;;
    esac
  fi
  source="$tmp/$profile.ts"
  inputs=()
  maps=(-map 0)
  extra=()
  if [[ "$profile" == multi-audio ]]; then
    extra=(-streamid "2:$((audio + 1))")
  elif [[ "$profile" == subtitles ]]; then
    source="$tmp/hd.ts"
    inputs=(-i "$subtitle_input")
    maps+=(-map 1:s:0)
    extra=(-streamid "2:$((audio + 1))")
  fi
  si_opts=()
  if [[ "$subtitle_input" == --broadcast && "$id" == arte-hd ]]; then
    si_opts=(-pat_period 0.3 -sdt_period 0.8)
  fi
  # The RTP sender transmits 1,316 bytes every 10 ms (1,052,800 bits/s).
  ffmpeg -nostdin -hide_banner -loglevel error -y -i "$source" "${inputs[@]+"${inputs[@]}"}" \
    "${maps[@]}" -c copy -t "$seconds" -streamid "0:$video" -streamid "1:$audio" "${extra[@]+"${extra[@]}"}" \
    -mpegts_service_id "$((1000 + number))" -mpegts_pmt_start_pid "$pmt" \
    -metadata "service_name=$id" -metadata service_provider=satip-lab \
    "${si_opts[@]+"${si_opts[@]}"}" -muxrate "$muxrate" -f mpegts "$out/$id.ts"
done < "$tmp/services"
