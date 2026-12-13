package ts

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
)

// An operator can supply compact artwork without publishing it in the fixture.
func (s *Source) serviceIcon(p ServiceProfile) []byte {
	switch s.DVBLogos {
	case "":
		return nil
	case "generated":
		return generatedIcon(p)
	}
	file, err := os.OpenInRoot(s.DVBLogos, p.ID+".png")
	if err != nil {
		return nil
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1024 {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(file, 1025))
	if err != nil || len(data) > 1024 {
		return nil
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 256 || cfg.Height > 256 {
		return nil
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return nil
	}
	return data
}

// A distinct, repeatable test pattern for each service, with no brand assets.
func generatedIcon(p ServiceProfile) []byte {
	seed := mpegCRC32([]byte(p.ID))
	img := image.NewPaletted(image.Rect(0, 0, 64, 48), color.Palette{
		color.RGBA{20, 29, 56, 255}, color.RGBA{byte(seed) | 64, byte(seed>>8) | 96, byte(seed>>16) | 128, 255}, color.White,
	})
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			if x < 4 || x >= 60 || y < 4 || y >= 44 {
				continue
			}
			idx := uint8(1 + (seed>>uint((x-4)/8+7*((y-4)/10)))&1)
			if (x+y)%11 == 0 {
				idx = 0
			}
			img.SetColorIndex(x, y, idx)
		}
	}
	var b bytes.Buffer
	if png.Encode(&b, img) != nil {
		return nil
	}
	return b.Bytes()
}

// EN 300 468 §6.4.7. Icon 1, inline delivery, no position. Each descriptor
// body (including the extension byte and length fields) fits in 255 bytes.
func imageDescriptors(icon []byte) []byte {
	const fragment = 240
	last := (len(icon) - 1) / fragment
	var out []byte
	for i := 0; len(icon) > 0; i++ {
		body := []byte{0, byte(i<<4 | last), 0xf9}
		if i == 0 {
			body = append(body, 0x1f, 9)
			body = append(body, "image/png"...)
		}
		n := min(fragment, len(icon))
		out = append(out, 0x7f, byte(len(body)+1+n))
		out = append(out, body...)
		out = append(out, byte(n))
		out = append(out, icon[:n]...)
		icon = icon[n:]
	}
	return out
}

// Extend only the fixture's single-service, single-packet SDT actual. Preserve
// the original transport/network identifiers, service descriptor and EIT flags.
func singleServiceSDT(packet []byte, sid int) []byte {
	if packet[0] != 0x47 || packet[1] != 0x40 || packet[2] != 17 || packet[3]&0xf0 != 0x10 || packet[4] != 0 {
		return nil
	}
	section := packet[5:]
	n := 3 + int(binary.BigEndian.Uint16(section[1:])&4095)
	if section[0] != 0x42 || section[5]&1 == 0 || section[6] != 0 || section[7] != 0 || n < 22 || n > len(section) ||
		int(binary.BigEndian.Uint16(section[11:])) != sid || int(binary.BigEndian.Uint16(section[14:])&4095) != n-20 ||
		section[16] != 0x48 || int(section[17]) != n-22 || mpegCRC32(section[:n]) != 0 {
		return nil
	}
	for _, b := range section[n:] {
		if b != 0xff {
			return nil
		}
	}
	return section[:n]
}

func iconPackets(packet []byte, sid int, descriptors []byte) [][]byte {
	section := singleServiceSDT(packet, sid)
	if section == nil || len(section)+len(descriptors) > 1024 {
		return nil
	}
	body := append(bytes.Clone(section[:len(section)-4]), descriptors...)
	body[5] = (body[5] & 0xc1) | ((body[5] + 2) & 0x3e)
	binary.BigEndian.PutUint16(body[1:], 0xf000|uint16(len(body)+1))
	binary.BigEndian.PutUint16(body[14:], binary.BigEndian.Uint16(section[14:])&0xf000|uint16(len(body)-16))
	data := psiPayload(appendCRC(body))
	var packets [][]byte
	for len(data) > 0 {
		size := min(len(data), 184)
		packets = append(packets, syntheticPacket(17, len(packets) == 0, byte(len(packets)), data[:size]))
		data = data[size:]
	}
	return packets
}

func (s *Source) withServiceIcon(data []byte, p ServiceProfile, synthetic bool) []byte {
	icon := s.serviceIcon(p)
	if len(icon) == 0 || len(data)%188 != 0 {
		return data
	}
	// Only handle repetitions of one identical SDT. Plan every replacement
	// before touching data to avoid exposing two versions in the same loop.
	var original []byte
	var packets [][]byte
	var repeats [][]int
	complete := false
	for i := 0; i < len(data); i += 188 {
		packet := data[i : i+188]
		if packet[0] != 0x47 {
			return data
		}
		switch PID(packet) {
		case 17:
			if original == nil {
				packets = iconPackets(packet, p.ServiceID, imageDescriptors(icon))
				if len(packets) == 0 {
					return data
				}
				if synthetic {
					return bytes.Join([][]byte{data[:i], bytes.Join(packets, nil), data[i+188:]}, nil)
				}
				original = packet[4:]
			} else if packet[1] != 0x40 || packet[3]&0xf0 != 0x10 || !bytes.Equal(original, packet[4:]) {
				return data
			}
			repeats = append(repeats, []int{i})
		case 8191:
			if len(repeats) == 0 {
				continue
			}
			last := len(repeats) - 1
			if len(repeats[last]) < len(packets) {
				repeats[last] = append(repeats[last], i)
			}
		default:
			continue
		}
		if len(repeats) > 0 && len(repeats[len(repeats)-1]) == len(packets) {
			complete = true
		}
	}
	if !complete {
		return data
	}
	var counter byte
	for _, slots := range repeats {
		if len(slots) < len(packets) {
			// Suppress the stale repetition when the final SDT has no
			// room before the end of the clip. Keep all media in place.
			copy(data[slots[0]:], syntheticPacket(8191, false, 0, nil))
			continue
		}
		for k, offset := range slots {
			packets[k][3] = 0x10 | (counter & 15)
			counter++
			copy(data[offset:], packets[k])
		}
	}
	return data
}
