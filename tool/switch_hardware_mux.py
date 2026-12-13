#!/usr/bin/env python3
"""Build a controlled mid-loop PAT/PMT and PID change for the generated mux."""

import pathlib
import sys


PACKET = 188


def crc32_mpeg(section):
    crc = 0xFFFFFFFF
    for octet in section:
        crc ^= octet << 24
        for _ in range(8):
            crc = ((crc << 1) ^ (0x04C11DB7 if crc & 0x80000000 else 0)) & 0xFFFFFFFF
    return crc.to_bytes(4, "big")


def section_bounds(packet):
    if not packet[1] & 0x40 or not packet[3] & 0x10:
        return None
    pos = 5 + packet[4] if packet[3] & 0x20 else 4
    if pos >= PACKET:
        return None
    start = pos + 1 + packet[pos]
    if start + 3 > PACKET:
        return None
    end = start + 3 + ((packet[start + 1] & 15) << 8) + packet[start + 2]
    if end > PACKET:
        return None
    return start, end


def map_pid_field(section, pos, mapping):
    old = ((section[pos] & 31) << 8) | section[pos + 1]
    new = mapping.get(old, old)
    section[pos] = section[pos] & 224 | (new >> 8)
    section[pos + 1] = new & 255


def rewrite(packet, phase):
    pid = ((packet[1] & 31) << 8) | packet[2]
    mapping = {5098: 5120 if phase else 5100, 5099: 5200}
    if phase:
        mapping.update({5101: 5111, 5102: 5112, 5103: 5113})
    new = mapping.get(pid, pid)
    packet[1] = packet[1] & 224 | (new >> 8)
    packet[2] = new & 255
    if pid not in (0, 5098, 5099):
        return
    bounds = section_bounds(packet)
    if bounds is None:
        raise ValueError(f"expected a single-packet table on PID {pid}")
    start, end = bounds
    section = packet[start:end]
    section[5] = section[5] & 193 | (phase << 1)
    if pid == 0:
        for pos in range(8, len(section) - 4, 4):
            map_pid_field(section, pos + 2, mapping)
    else:
        map_pid_field(section, 8, mapping)
        pos = 12 + ((section[10] & 15) << 8) + section[11]
        while pos + 5 <= len(section) - 4:
            map_pid_field(section, pos + 1, mapping)
            pos += 5 + ((section[pos + 3] & 15) << 8) + section[pos + 4]
    section[-4:] = crc32_mpeg(section[:-4])
    packet[start:end] = section


def main(source, output):
    data = pathlib.Path(source).read_bytes()
    if len(data) % PACKET or not data:
        raise ValueError("input must be a nonempty 188-byte packet stream")
    midpoint = len(data) // 2
    phase = 0
    with pathlib.Path(output).open("wb") as target:
        for offset in range(0, len(data), PACKET):
            packet = bytearray(data[offset : offset + PACKET])
            if packet[0] != 0x47:
                raise ValueError(f"missing sync at {offset}")
            # Switch at a PAT boundary so the new table leads the new PID set.
            if offset >= midpoint and packet[1] == 0x40 and packet[2] == 0:
                phase = 1
            rewrite(packet, phase)
            target.write(packet)
    if not phase:
        raise ValueError("no second-half PAT found")


if __name__ == "__main__":
    main(*sys.argv[1:])
