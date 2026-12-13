#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
image=satip-hardware2-reference:local
network=satip-hardware2-reference
satpi=satip-hardware2-satpi
upstream=satip-hardware2-satpi-upstream
mini=satip-hardware2-minisatip
label=org.e12media.satip-lab.fixture
owner=hardware2-reference

usage() {
  echo "Usage: $0 up STATE_DIRECTORY MEDIA_DIRECTORY [ADVERTISED_HOST]" >&2
  echo "       $0 down" >&2
  exit 2
}

down() {
  local name
  for name in "$mini" "$upstream" "$satpi"; do
    if [[ "$(docker inspect --type container -f "{{index .Config.Labels \"$label\"}}" "$name" 2>/dev/null || true)" == "$owner" ]]; then
      docker rm -f "$name"
    fi
  done
  if [[ "$(docker network inspect -f "{{index .Labels \"$label\"}}" "$network" 2>/dev/null || true)" == "$owner" ]]; then
    docker network rm "$network"
  fi
}

run_satpi() {
  local name="$1" http="$2" rtsp="$3" config="$4" mapping="$5" readers="$6"
  shift 6
  docker run -d --name "$name" --label "$label=$owner" --network "$network" \
    --tmpfs /run/fixture:uid=65532,gid=65532,mode=0700 \
    --mount "type=bind,source=$state,destination=/fixture,readonly" \
    --mount "type=bind,source=$media,destination=/media,readonly" \
    --mount "type=bind,source=$state/satpi.m3u,destination=/usr/local/share/satpi/channellist.m3u,readonly" \
    "$@" "$image" sh -ec '
      cd /run/fixture
      cp "/fixture/$3" SatPI.xml
      cp "/fixture/$4" mapping.m3u
      for input in /media/*.ts; do ln -s "$input" "${input##*/}"; done
      exec satpi --no-daemon --no-ssdp --dvb-path /no-devices \
        --app-data-path /run/fixture --http-path /usr/local/share/satpi \
        --http-port "$1" --rtsp-port "$2" --childpipe "$5"
    ' sh "$http" "$rtsp" "$config" "$mapping" "$readers"
}

wait_http() {
  local address="$1" i
  for ((i=0; i<40; i++)); do
    if curl --silent --fail --max-time 1 "$address" >/dev/null; then
      return
    fi
    sleep .25
  done
  echo "Timed out waiting for $address" >&2
  return 1
}

case "${1-}" in
  down) [[ $# == 1 ]] || usage; down ;;
  up)
    [[ $# == 3 || $# == 4 ]] || usage
    mkdir -p "$2"
    state="$(cd "$2" && pwd)"
    media="$(cd "$3" && pwd)"
    host="${4:-10.0.2.2}"
    cd "$root"
    down
    go run ./tool/hardware2-reference -state "$state" -media "$media" -host "$host"
    docker build -t "$image" -f tool/hardware2-reference.Dockerfile tool
    trap down ERR
    docker network create --label "$label=$owner" "$network"
    run_satpi "$satpi" 31375 31354 SatPI.xml mapping.m3u 0 \
      -p 127.0.0.1:31375:31375/tcp -p 127.0.0.1:31354:31354/tcp
    # Give minisatip a private rate-limited TS input, isolated from direct tests.
    run_satpi "$upstream" 31575 31554 SatPI-upstream.xml upstream.m3u 1
    docker run -d --name "$mini" --label "$label=$owner" --network "$network" \
      --tmpfs /run/fixture:uid=65532,gid=65532,mode=0700 \
      -p 127.0.0.1:31475:31475/tcp -p 127.0.0.1:31454:31454/tcp \
      --mount "type=bind,source=$state/minisatip.m3u,destination=/usr/local/share/minisatip/channellist.m3u,readonly" \
      "$image" minisatip -f -G -z /run/fixture -R /usr/local/share/minisatip/ \
      -s "dvbs2:$upstream:31554" -y 31454 -x 31475 -P 31700 \
      -w "$host:31475" -p "http://$host:31475/channellist.m3u"
    wait_http http://127.0.0.1:31375/desc.xml
    wait_http http://127.0.0.1:31475/desc.xml
    trap - ERR
    printf 'SatPI playlist: http://%s:31375/channellist.m3u\n' "$host"
    printf 'minisatip playlist: http://%s:31475/channellist.m3u\n' "$host"
    printf 'Service mapping: %s/services.csv\n' "$state"
    ;;
  *) usage ;;
esac
