#!/usr/bin/env python3
"""Verify RTSP session initiation, RTP MPEG-TS, decoding and teardown."""

import argparse
from concurrent.futures import ThreadPoolExecutor
import csv
import re
import socket
import struct
import subprocess
import sys
import time
import urllib.request
from urllib.parse import urlsplit, urlunsplit


def exact(reader, count):
    data = reader.read(count)
    if len(data) != count:
        raise ValueError(f"incomplete read ({len(data)}/{count})")
    return data


def message(reader):
    first = exact(reader, 1)
    if first == b"$":
        channel, size = struct.unpack("!BH", exact(reader, 3))
        return channel, exact(reader, size)
    status = first + reader.readline(8192)
    if not status.startswith(b"RTSP/1.0 "):
        raise ValueError(f"unexpected RTSP response: {status!r}")
    headers = {}
    for _ in range(64):
        line = reader.readline(8192)
        if line == b"\r\n":
            break
        key, value = line.decode("ascii").split(":", 1)
        headers[key.lower()] = value.strip()
    else:
        raise ValueError("too many response headers")
    return status.decode("ascii").strip(), headers


def exchange(conn, reader, method, uri, cseq, headers):
    request = [f"{method} {uri} RTSP/1.0", f"CSeq: {cseq}"]
    request.extend(f"{key}: {value}" for key, value in headers.items())
    conn.sendall(("\r\n".join(request) + "\r\n\r\n").encode())
    while True:
        status, response = message(reader)
        if isinstance(status, int):
            continue
        if status != "RTSP/1.0 200 OK" or response.get("cseq") != str(cseq):
            raise ValueError(f"{method} failed: {status}, CSeq {response.get('cseq')}")
        return response


def test_stream(uri, host, capture_seconds):
    target = urlsplit(uri)
    target = target._replace(netloc=f"{host}:{target.port}")
    uri = urlunsplit(target)
    with socket.create_connection((host, target.port), timeout=5) as conn, conn.makefile("rb") as reader:
        started = time.monotonic()
        setup = exchange(conn, reader, "SETUP", uri, 1, {
            # SatPI selects UDP first if the header also says "unicast".
            "Transport": "RTP/AVP/TCP;interleaved=0-1",
        })
        session = setup["session"].split(";", 1)[0]
        stream_id = setup["com.ses.streamid"]
        if not session.isdecimal() or not stream_id.isdecimal():
            raise ValueError("invalid session or stream identifier")
        stream = urlunsplit(target._replace(path=f"/stream={stream_id}", query=""))
        headers = {"Session": session}
        exchange(conn, reader, "PLAY", stream, 2, headers)
        deadline = time.monotonic() + capture_seconds
        data = bytearray()
        count = 0
        first_packet = None
        try:
            while time.monotonic() < deadline:
                channel, packet = message(reader)
                if channel == 1:  # RTCP
                    continue
                if channel != 0 or len(packet) < 12:
                    raise ValueError(f"unexpected interleaved chunk on channel {channel}, bytes {len(packet)}")
                if packet[0] != 0x80 or packet[1] & 0x7f != 33:
                    raise ValueError("invalid MPEG-TS RTP header")
                payload = packet[12:]
                if not payload:  # minisatip may send a header-only startup packet.
                    continue
                if len(payload) % 188 or any(payload[i] != 0x47 for i in range(0, len(payload), 188)):
                    raise ValueError("invalid MPEG-TS sync or alignment")
                if first_packet is None:
                    first_packet = round((time.monotonic() - started) * 1000)
                data.extend(payload)
                count += 1
        finally:
            exchange(conn, reader, "TEARDOWN", stream, 3, headers)

    pids = {(data[i + 1] & 31) << 8 | data[i + 2] for i in range(0, len(data), 188)}
    return data, count, first_packet, pids


def playlist(port):
    with urllib.request.urlopen(f"http://127.0.0.1:{port}/channellist.m3u", timeout=5) as resp:
        return [s for s in resp.read().decode().splitlines() if s.startswith("rtsp://")]


def check_server(server, port, services, args):
    results = []
    failures = []
    key = server + "_url"
    if len(services) != 25 or playlist(port) != [service[key] for service in services]:
        raise ValueError(f"{server}: served playlist does not match the 25-service mapping")
    checked = 0
    for service in services:
        service_id = service["service_id"]
        if args.service and args.service != service_id:
            continue
        checked += 1
        try:
            data, count, startup, pids = test_stream(service[key], "127.0.0.1", args.capture_seconds)
            required = {int(pid) for pid in re.search(r"[?&]pids=([0-9,]+)", service[key])[1].split(",")}
            if count < 10 or not required.issubset(pids):
                raise ValueError(f"RTP packets {count}; missing TS PIDs {sorted(required - pids)}")
            decoded = subprocess.run(
                ["ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error", "-xerror",
                 "-f", "mpegts", "-i", "pipe:0", "-map", "0:v:0", "-map", "0:a:0", "-frames:v", "10",
                 "-progress", "pipe:1", "-f", "null", "-"],
                input=data, capture_output=True, timeout=15, check=False,
            )
            frames = re.findall(rb"^frame=\s*(\d+)", decoded.stdout, re.M)
            if decoded.returncode or not frames or int(frames[-1]) != 10:
                raise ValueError(f"FFmpeg failed: {decoded.stderr.decode(errors='replace').strip()}")
            results.append((server, service_id, count, startup, len(data), int(frames[-1]), "200"))
        except (OSError, KeyError, ValueError, subprocess.SubprocessError) as err:
            failures.append(f"{server}/{service_id}: {err}")
    if checked == 0:
        raise ValueError(f"unknown service {args.service}")
    return results, failures


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mapping", help="generated services.csv")
    parser.add_argument("--server", choices=("satpi", "minisatip", "both"), default="both")
    parser.add_argument("--service", help="one catalog service ID; default verifies all 25")
    parser.add_argument("--capture-seconds", type=float, default=4.0)
    args = parser.parse_args()
    if args.capture_seconds <= 0 or args.capture_seconds > 8:
        parser.error("--capture-seconds must be greater than zero and at most eight")
    with open(args.mapping, encoding="utf-8", newline="") as src:
        services = list(csv.DictReader(src))
    result = csv.writer(sys.stdout)
    result.writerow(("server", "service_id", "rtp_packets", "startup_ms", "ts_bytes", "decoded_frames", "teardown"))
    failures = 0
    servers = [(server, port) for server, port in (("satpi", 31375), ("minisatip", 31475))
               if args.server in ("both", server)]
    with ThreadPoolExecutor(max_workers=len(servers)) as pool:
        runs = [pool.submit(check_server, server, port, services, args) for server, port in servers]
        for run in runs:
            rows, errors = run.result()
            result.writerows(rows)
            for err in errors:
                print(err, file=sys.stderr)
            failures += len(errors)
    return min(failures, 1)


if __name__ == "__main__":
    sys.exit(main())
