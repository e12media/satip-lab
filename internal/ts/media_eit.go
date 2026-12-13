package ts

import (
	"bytes"
	"encoding/binary"
)

// insertMediaEIT handles the single-program PAT layout produced by the media
// generator. Leave other layouts and streams with existing EIT untouched.
func insertMediaEIT(data []byte, p ServiceProfile, opts EITOptions) {
	if len(data)%188 != 0 {
		return
	}
	matched := false
	var transportID uint16
	var tables [][]byte
	nulls := 0
	for i := 0; i < len(data); i += 188 {
		q := data[i : i+188]
		if q[0] != 0x47 || PID(q) == 18 {
			return
		}
		switch PID(q) {
		case 8191:
			nulls++
			continue
		case 17:
			section := singleServiceSDT(q, p.ServiceID)
			if section == nil || len(tables) > 0 && !bytes.Equal(tables[0], section) {
				return
			}
			tables = append(tables, section)
			continue
		case 0:
		default:
			continue
		}
		if q[1] != 0x40 || q[3]&0xf0 != 0x10 || q[4] != 0 || q[5] != 0 || q[6] != 0xb0 || q[7] != 13 ||
			q[10]&1 == 0 || mpegCRC32(q[5:21]) != 0 ||
			q[11] != 0 || q[12] != 0 || int(binary.BigEndian.Uint16(q[13:])) != p.ServiceID || int(binary.BigEndian.Uint16(q[15:])&0x1fff) != p.PMTPID {
			return
		}
		id := binary.BigEndian.Uint16(q[8:])
		if matched && id != transportID {
			return
		}
		transportID = id
		matched = true
	}
	if !matched || nulls < 2 || len(tables) == 0 || binary.BigEndian.Uint16(tables[0][3:]) != transportID {
		return
	}
	sections := EITPresentFollowingSections(p, opts)
	for _, section := range sections {
		// Use the fixture's triplet even when the network is not the synthetic one.
		copy(section[8:10], tables[0][3:5])
		copy(section[10:12], tables[0][8:10])
		updateSectionCRC(section)
	}
	for _, section := range tables {
		if section[13]&1 == 0 {
			section[13] |= 1
			section[5] = section[5]&0xc1 | (section[5]+2)&0x3e
			updateSectionCRC(section)
		}
	}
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

func updateSectionCRC(section []byte) {
	body := section[:len(section)-4]
	binary.BigEndian.PutUint32(section[len(body):], mpegCRC32(body))
}
