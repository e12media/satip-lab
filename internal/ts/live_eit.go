package ts

import (
	"bytes"
	"encoding/binary"
	"time"
)

// InsertMuxEIT reserves existing null packets for EIT p/f on the first PAT's
// transport. The generated mux fixture uses original network ID 1.
func InsertMuxEIT(payload []byte, profiles []ServiceProfile, opts EITOptions) {
	var transportID uint16
	found := false
	nulls := 0
	for off := 0; off+188 <= len(payload); off += 188 {
		packet := payload[off : off+188]
		if PID(packet) == 18 {
			return // Preserve user-supplied EIT.
		}
		if PID(packet) == 8191 {
			nulls++
		}
		if PID(packet) == 0 && !found {
			start, ok := psiTableIDOffset(packet)
			if ok && start+5 < len(packet) && packet[start] == 0 {
				transportID = binary.BigEndian.Uint16(packet[start+3:])
				found = true
			}
		}
	}
	if !found || len(profiles) == 0 || nulls < 2*len(profiles) {
		return
	}
	var sections [][]byte
	services := make(map[uint16]bool, len(profiles))
	for _, profile := range profiles {
		services[uint16(profile.ServiceID)] = true
		for _, section := range EITPresentFollowingSections(profile, opts) {
			binary.BigEndian.PutUint16(section[8:], transportID)
			updateSectionCRC(section)
			sections = append(sections, section)
		}
	}
	for off := 0; off+188 <= len(payload); off += 188 {
		packet := payload[off : off+188]
		if PID(packet) == 17 {
			markMuxSDTPresentFollowing(packet, transportID, services)
		}
	}
	next := 0
	for off := 0; off+188 <= len(payload); off += 188 {
		packet := payload[off : off+188]
		if PID(packet) != 8191 {
			continue
		}
		copy(packet, syntheticPacket(18, true, byte(next&15), psiPayload(sections[next%len(sections)])))
		next++
		if next%len(sections) == 0 {
			off += 700 * 188
		}
	}
}

// markMuxSDTPresentFollowing only changes complete, CRC-checked SDT sections
// for the generated transport and original network.
func markMuxSDTPresentFollowing(packet []byte, transportID uint16, services map[uint16]bool) {
	begin, ok := psiTableIDOffset(packet)
	if !ok || begin+15 > len(packet) || packet[begin] != 0x42 {
		return
	}
	length := 3 + int(binary.BigEndian.Uint16(packet[begin+1:])&4095)
	if length < 15 || begin+length > len(packet) {
		return
	}
	section := packet[begin : begin+length]
	if binary.BigEndian.Uint16(section[3:]) != transportID ||
		binary.BigEndian.Uint16(section[8:]) != 1 || mpegCRC32(section) != 0 {
		return
	}
	end := length - 4
	var changes []int
	for pos := 11; pos < end; {
		if pos+5 > end {
			return
		}
		next := pos + 5 + int(binary.BigEndian.Uint16(section[pos+3:])&4095)
		if next > end {
			return
		}
		if services[binary.BigEndian.Uint16(section[pos:])] && section[pos+2]&1 == 0 {
			changes = append(changes, pos+2)
		}
		pos = next
	}
	if len(changes) == 0 {
		return
	}
	for _, pos := range changes {
		section[pos] |= 1
	}
	section[5] = section[5]&0xc1 | (section[5]+2)&0x3e
	updateSectionCRC(section)
}

// LiveEITSlot returns the latched event slot for a pair. Switch versions
// on present, then keep following on that version until present repeats.
type LiveEITSlot map[int]int64

// RewriteLiveEIT updates only single-packet EIT p/f sections for the lab
// services on this mux. Keep the TS header, EIT triplet and continuity counter.
func RewriteLiveEIT(chunk []byte, profiles map[int]ServiceProfile, origin time.Time, duration time.Duration, slot int64, latched LiveEITSlot) []byte {
	out := chunk
	copied := false
	for off := 0; off+188 <= len(chunk); off += 188 {
		packet := chunk[off : off+188]
		if PID(packet) != 18 {
			continue
		}
		begin, ok := psiTableIDOffset(packet)
		if !ok || begin+14 > len(packet) || packet[begin] != 0x4e || packet[begin+6] > 1 || packet[begin+7] != 1 {
			continue
		}
		oldLength := 3 + int(binary.BigEndian.Uint16(packet[begin+1:])&4095)
		if oldLength < 18 || begin+oldLength > len(packet) || mpegCRC32(packet[begin:begin+oldLength]) != 0 {
			continue
		}
		sid := int(binary.BigEndian.Uint16(packet[begin+3:]))
		profile, ok := profiles[sid]
		if !ok {
			continue
		}
		number := int(packet[begin+6])
		eventSlot, seen := latched[sid]
		if !seen || number == 0 {
			eventSlot = slot
			latched[sid] = slot
		}
		running := 4
		if number == 1 {
			running = 1
		}
		section := eitSection(profile, number, 1, running, origin.Add((time.Duration(eventSlot)+time.Duration(number))*duration), duration)
		if begin+len(section) > len(packet) {
			continue
		}
		section[5] = 0xc1 | byte(eventSlot&31)<<1
		copy(section[8:12], packet[begin+8:begin+12])
		updateSectionCRC(section)
		if !copied {
			out = bytes.Clone(chunk)
			copied = true
		}
		target := out[off+begin : off+188]
		copy(target, section)
		for i := len(section); i < len(target); i++ {
			target[i] = 0xff
		}
	}
	return out
}
