package ts

import "encoding/binary"

// insertMediaEIT handles the single-program PAT layout produced by the media
// generator. Leave other layouts and streams with existing EIT untouched.
func insertMediaEIT(data []byte, p ServiceProfile, opts EITOptions) {
	if len(data)%188 != 0 {
		return
	}
	matched := false
	for i := 0; i < len(data); i += 188 {
		q := data[i : i+188]
		if q[0] != 0x47 || PID(q) == 18 {
			return
		}
		if PID(q) != 0 {
			continue
		}
		if q[1] != 0x40 || q[3]&0xf0 != 0x10 || q[4] != 0 || q[5] != 0 || q[6] != 0xb0 || q[7] != 13 ||
			q[10]&1 == 0 || mpegCRC32(q[5:21]) != 0 ||
			q[11] != 0 || q[12] != 0 || int(binary.BigEndian.Uint16(q[13:])) != p.ServiceID || int(binary.BigEndian.Uint16(q[15:])&0x1fff) != p.PMTPID {
			return
		}
		matched = true
	}
	if !matched {
		return
	}
	sections := EITPresentFollowingSections(p, opts)
	first := -1
	var cc byte
	for i := 0; i < len(data); i += 188 {
		if PID(data[i:i+188]) != 8191 {
			continue
		}
		if first < 0 {
			first = i
			continue
		}
		for j, offset := range []int{first, i} {
			copy(data[offset:], syntheticPacket(18, true, cc, psiPayload(sections[j])))
			cc = (cc + 1) & 15
		}
		first = -1
		i += 180 * 188
	}
}
