#!/usr/bin/env python3
"""Verify the opt-in shared mux on a running, dedicated one-tuner Lab."""

import concurrent.futures
import http.client
import json
import socket
import struct
import sys
import time


HOST = "127.0.0.1"
TUNE = "src=1&freq=11494&pol=h&msys=dvbs2&sr=22000"
NULL = 8191


class Client:
    def __init__(self, port):
        self.connection = socket.create_connection((HOST, port), timeout=3)
        self.incoming = self.connection.makefile("rb")
        self.base = f"rtsp://{HOST}:{port}/"
        self.cseq = 0
        self.session = ""

    def __enter__(self):
        return self

    def __exit__(self, *_):
        self.incoming.close()
        self.connection.close()

    def frame(self):
        head = self.incoming.read(4)
        if len(head) != 4 or head[0] != 36:
            raise RuntimeError(f"expected RTP/RTCP frame, got {head!r}")
        return head[1], self.incoming.read(struct.unpack(">H", head[2:])[0])

    def command(self, method, query="", expected=200):
        self.cseq += 1
        headers = [f"CSeq: {self.cseq}"]
        if method == "SETUP":
            headers.append("Transport: RTP/AVP/TCP;unicast;interleaved=0-1")
        elif self.session:
            headers.append(f"Session: {self.session}")
        path = self.base + (f"?{query}" if query else "")
        self.connection.sendall(
            (f"{method} {path} RTSP/1.0\r\n" + "\r\n".join(headers) + "\r\n\r\n").encode()
        )
        while self.incoming.peek(1)[:1] == b"$":
            self.frame()
        line = self.incoming.readline().decode().strip()
        parts = line.split()
        assert len(parts) >= 2 and int(parts[1]) == expected, (method, line, expected)
        result = {}
        while (line := self.incoming.readline().decode().strip()):
            key, value = line.split(":", 1)
            result[key.lower()] = value.strip()
        assert result.get("cseq") == str(self.cseq), result
        if method == "SETUP" and expected == 200:
            self.session = result["session"].split(";", 1)[0]
        self.incoming.read(int(result.get("content-length", 0)))

    def collect(self, seconds):
        evidence = Evidence()
        end = time.monotonic() + seconds
        while time.monotonic() < end:
            channel, frame = self.frame()
            if channel == 0:
                evidence.record(frame)
        return evidence


class Evidence:
    def __init__(self):
        self.pids = set()
        self.versions = set()
        self.events = set()
        self.programs = set()
        self.elements = set()
        self.first = None
        self.last = None
        self.sequence_gaps = 0

    def record(self, frame):
        assert len(frame) >= 200 and frame[0] == 0x80 and frame[1] & 127 == 33, frame[:12]
        sequence = int.from_bytes(frame[2:4], "big")
        if self.first is None:
            self.first = sequence
        if self.last is not None and (sequence - self.last) & 65535 != 1:
            self.sequence_gaps += 1
        self.last = sequence
        data = frame[12:]
        assert len(data) % 188 == 0
        for i in range(0, len(data), 188):
            packet = data[i : i + 188]
            assert packet[0] == 0x47
            pid = int.from_bytes(packet[1:3], "big") & 8191
            self.pids.add(pid)
            pos = 5 + packet[4] if packet[3] & 32 else 4
            if not packet[1] & 64 or not packet[3] & 16 or pos >= 188:
                continue
            start = pos + 1 + packet[pos]
            if start + 16 > 188:
                continue
            length = 3 + (int.from_bytes(packet[start + 1:start + 3], "big") & 4095)
            if length < 12 or start + length > 188:
                continue
            section = packet[start:start + length]
            version = (section[5] >> 1) & 31
            is_pat = pid == 0 and section[0] == 0
            is_pmt = pid in {5100, 5120, 5200} and section[0] == 2
            is_eit = pid == 18 and section[0] == 0x4E and length >= 30
            if not (is_pat or is_pmt or is_eit):
                continue
            assert mpeg_crc(section) == 0, (pid, version)
            if is_pat or is_pmt:
                self.versions.add((pid, version))
            if is_pat:
                for pos in range(8, length - 4, 4):
                    sid = int.from_bytes(section[pos:pos + 2], "big")
                    pmt = int.from_bytes(section[pos + 2:pos + 4], "big") & 8191
                    self.programs.add((version, sid, pmt))
            if is_pmt:
                sid = int.from_bytes(section[3:5], "big")
                pcr = int.from_bytes(section[8:10], "big") & 8191
                pos = 12 + (int.from_bytes(section[10:12], "big") & 4095)
                elementary = set()
                while pos + 5 <= length - 4:
                    elementary.add(int.from_bytes(section[pos + 1:pos + 3], "big") & 8191)
                    pos += 5 + (int.from_bytes(section[pos + 3:pos + 5], "big") & 4095)
                assert pos == length - 4, (pid, version)
                self.elements.add((pid, version, sid, pcr, frozenset(elementary)))
            if is_eit and section[6] == 0:
                self.events.add((int.from_bytes(section[3:5], "big"), version, section[14:16]))


def mpeg_crc(section):
    crc = 0xFFFFFFFF
    for octet in section:
        crc ^= octet << 24
        for _ in range(8):
            crc = ((crc << 1) ^ (0x04C11DB7 if crc & 0x80000000 else 0)) & 0xFFFFFFFF
    return crc


def api(port, path, body=None):
    conn = http.client.HTTPConnection(HOST, port, timeout=3)
    try:
        conn.request("GET" if body is None else "POST", path,
                     body=None if body is None else json.dumps(body),
                     headers={} if body is None else {"Content-Type": "application/json"})
        response = conn.getresponse()
        assert response.status == 200, (path, response.status)
        return json.loads(response.read())
    finally:
        conn.close()


def verify(rtsp, control, phase_check):
    assert api(control, "/api/sessions") == [], "use an idle dedicated receiver"
    with Client(rtsp) as first, Client(rtsp) as second, Client(rtsp) as third:
        first.command("SETUP", TUNE + "&sid=1003&pids=all&fec=23&mtype=8psk&plts=on&ro=0.35")
        second.command("SETUP", TUNE + "&pids=5200")
        third.command("SETUP", "src=1&freq=11362&pol=h&msys=dvbs2&sr=22000&sid=1002", 503)
        sessions = api(control, "/api/sessions")
        assert len(sessions) == 2 and all(s["service_id"] == "arte-hd" for s in sessions), sessions
        assert sessions[0]["tuner_id"] == sessions[1]["tuner_id"], sessions
        first.command("PLAY")
        with concurrent.futures.ThreadPoolExecutor(max_workers=1) as pool:
            entire = pool.submit(first.collect, 28 if phase_check else 1.5)
            second.command("PLAY")
            partial = second.collect(.65)
            assert partial.pids == {5200, NULL}, partial.pids
            second.command("PLAY", "pids=0,17,18,5200,5201,5202")
            selected = second.collect(.65)
            assert {0, 5200, 5201, 5202} <= selected.pids <= {0, 17, 18, 5200, 5201, 5202, NULL}, selected.pids
            assert (selected.first - partial.last) & 65535 < 300, (selected.first, partial.last)
            second.command("TEARDOWN")
            full = entire.result()
        assert {5100, 5101, 5102, 5103, 5200, 5201, 5202} <= full.pids, full.pids
        if phase_check:
            assert {5111, 5112, 5113, 5120} <= full.pids, full.pids
            assert {(0, 0), (0, 1), (5100, 0), (5120, 1), (5200, 1)} <= full.versions, full.versions
            assert {(0, 1001, 5100), (0, 1003, 5200), (1, 1001, 5120), (1, 1003, 5200)} <= full.programs, full.programs
            assert {
                (5100, 0, 1001, 5101, frozenset({5101, 5102, 5103})),
                (5120, 1, 1001, 5111, frozenset({5111, 5112, 5113})),
                (5200, 1, 1003, 5201, frozenset({5201, 5202})),
            } <= full.elements, full.elements
            assert all(len({event for event in full.events if event[0] == sid}) > 1 for sid in (1001, 1003)), full.events
        try:
            api(control, "/api/scenario", {"name": "rtp_loss"})
            assert first.collect(.3).sequence_gaps > 0
            api(control, "/api/scenario", {"name": "rtp_blackhole"})
            first.connection.settimeout(1)
            deadline = time.monotonic() + 2
            # TCP may already have queued media, and RTCP remains active.
            # Demand a media-free interval after draining that queue.
            last_media = time.monotonic()
            while time.monotonic() - last_media < .35:
                assert time.monotonic() < deadline, "blackhole still delivered media"
                channel, _ = first.frame()
                if channel == 0:
                    last_media = time.monotonic()
            assert len(api(control, "/api/sessions")) == 1
        finally:
            api(control, "/api/scenario", {"name": "normal"})
        assert first.collect(.3).first is not None, "media did not resume on the same connection"
        # Close the interleaved connection without TEARDOWN to test cleanup.
    deadline = time.monotonic() + 2
    while api(control, "/api/sessions") and time.monotonic() < deadline:
        time.sleep(.025)
    assert api(control, "/api/sessions") == []
    with Client(rtsp) as client:
        client.command("SETUP", TUNE + "&sid=1003")
        client.command("PLAY")
        assert {0, 5200, 5201, 5202} <= client.collect(.65).pids
        client.command("TEARDOWN")
    assert api(control, "/api/sessions") == []
    print("SID, PID replacement, tuner sharing/exhaustion, loss/blackhole and recovery verified")
    if phase_check:
        print("Shared PAT/PMT versions, new elementary PIDs, and advancing EIT verified")


if __name__ == "__main__":
    verify(int(sys.argv[1]), int(sys.argv[2]), "--phases" in sys.argv[3:])
