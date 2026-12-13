package ts

import "encoding/binary"

// trimLoopAudioTail shortens a complete trailing ADTS PES that overlaps the
// next pass. It preserves packet positions and the shared A/V clock. Leave
// other audio formats and PES packets spanning several TS packets unchanged.
func trimLoopAudioTail(payload []byte, duration int64) []byte {
	type audioTrack struct {
		firstPTS int64
		last     int
	}
	tracks := make(map[uint16]audioTrack)
	for offset := 0; offset+transportPacketSize <= len(payload); offset += transportPacketSize {
		packet := payload[offset : offset+transportPacketSize]
		if packet[0] != 0x47 || packet[3]&0x10 == 0 {
			continue
		}
		pid := PID(packet)
		info, seen := tracks[pid]
		if seen {
			info.last = offset
			tracks[pid] = info
			continue
		}
		_, _, pts, ok := audioPESTimestamp(packet)
		if ok {
			tracks[pid] = audioTrack{firstPTS: pts, last: offset}
		}
	}

	out := payload
	copied := false
	for _, info := range tracks {
		packet := payload[info.last : info.last+transportPacketSize]
		pesStart, dataStart, pts, ok := audioPESTimestamp(packet)
		if !ok || packet[3]&0x20 == 0 || packet[4] == 0 {
			continue
		}
		pesEnd := pesStart + 6 + int(binary.BigEndian.Uint16(packet[pesStart+4:]))
		if pesEnd != len(packet) {
			continue
		}
		elapsed := (pts - info.firstPTS) & timestampMask
		if elapsed >= timestampHalfRange {
			continue
		}
		data := packet[dataStart:pesEnd]
		keep := adtsPrefixWithin(data, duration-elapsed)
		if keep < 0 || keep == len(data) {
			continue
		}
		if !copied {
			out = append([]byte(nil), payload...)
			copied = true
		}
		target := out[info.last : info.last+transportPacketSize]
		if keep == 0 {
			// Preserve the PID, packet position and existing adaptation data.
			target[1] &^= 0x40
			target[3] &^= 0x10
			target[4] = transportPacketSize - 5
			for i := pesStart; i < len(target); i++ {
				target[i] = 0xff
			}
			continue
		}
		removed := len(data) - keep
		newStart := pesStart + removed
		target[4] += byte(removed)
		for i := pesStart; i < newStart; i++ {
			target[i] = 0xff
		}
		copy(target[newStart:], packet[pesStart:dataStart+keep])
		binary.BigEndian.PutUint16(target[newStart+4:], uint16(len(target)-newStart-6))
	}
	return out
}

func audioPESTimestamp(packet []byte) (pesStart, dataStart int, pts int64, ok bool) {
	start, hasPayload := payloadOffset(packet)
	if !hasPayload || packet[1]&0x40 == 0 || packet[3]&0xc0 != 0 || start+14 > len(packet) {
		return 0, 0, 0, false
	}
	pes := packet[start:]
	if pes[0] != 0 || pes[1] != 0 || pes[2] != 1 || pes[3] < 0xc0 || pes[3] > 0xdf ||
		pes[6]&0xc0 != 0x80 || pes[7]&0xc0 != 0x80 || pes[8] < 5 || 9+int(pes[8]) >= len(pes) {
		return 0, 0, 0, false
	}
	return start, start + 9 + int(pes[8]), readPESTimestamp(pes[9:14]), true
}

// adtsPrefixWithin keeps the ADTS frames that start before the next loop. A
// final frame can straddle the boundary when the clocks are not sample-aligned.
// Malformed frames or mixed sample rates return -1.
func adtsPrefixWithin(data []byte, ticks int64) int {
	rates := [...]int64{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}
	var rate, samples int64
	keep := 0
	for offset := 0; offset < len(data); {
		frame := data[offset:]
		if len(frame) < 7 || frame[0] != 0xff || frame[1]&0xf6 != 0xf0 || frame[6]&3 != 0 {
			return -1
		}
		index := (frame[2] >> 2) & 15
		if int(index) >= len(rates) || (rate != 0 && rate != rates[index]) {
			return -1
		}
		rate = rates[index]
		length := int(frame[3]&3)<<11 | int(frame[4])<<3 | int(frame[5]>>5)
		headerLength := 7
		if frame[1]&1 == 0 {
			headerLength = 9
		}
		if length <= headerLength || length > len(frame) {
			return -1
		}
		offset += length
		samples += 1024
		if (samples-1024)*90000 < ticks*rate {
			keep = offset
		}
	}
	return keep
}
