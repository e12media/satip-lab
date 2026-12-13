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
func iconPackets(packet []byte, sid int, descriptors []byte) [][]byte {
	if packet[0] != 0x47 || packet[1] != 0x40 || packet[2] != 17 || packet[3]&0xf0 != 0x10 || packet[4] != 0 {
		return nil
	}
	section := packet[5:]
	n := 3 + int(binary.BigEndian.Uint16(section[1:])&4095)
	if section[0] != 0x42 || section[5]&1 == 0 || n < 22 || n > len(section) || n+len(descriptors) > 1024 ||
		int(binary.BigEndian.Uint16(section[11:])) != sid || int(binary.BigEndian.Uint16(section[14:])&4095) != n-20 ||
		section[16] != 0x48 || int(section[17]) != n-22 || mpegCRC32(section[:n]) != 0 {
		return nil
	}
	for _, b := range section[n:] {
		if b != 0xff {
			return nil
		}
	}
	body := append(bytes.Clone(section[:n-4]), descriptors...)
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
	desc := imageDescriptors(icon)
	var counter byte
	for i := 0; i < len(data); i += 188 {
		packet := data[i : i+188]
		if PID(packet) != 17 {
			continue
		}
		packets := iconPackets(packet, p.ServiceID, desc)
		if len(packets) == 0 {
			continue
		}
		if synthetic {
			// Generated transports have one SDT and no fixed media clock.
			return bytes.Join([][]byte{data[:i], bytes.Join(packets, nil), data[i+188:]}, nil)
		}
		// File loops keep all timestamps and packet positions. Only use null
		// packets before the next SDT. Never send half an icon.
		slots := []int{i}
		for j := i + 188; j < len(data) && len(slots) < len(packets); j += 188 {
			next := data[j : j+188]
			if next[0] != 0x47 || PID(next) == 17 {
				break
			}
			if PID(next) == 8191 {
				slots = append(slots, j)
			}
		}
		if len(slots) != len(packets) {
			continue
		}
		for k, offset := range slots {
			packets[k][3] = 0x10 | (counter & 15)
			counter++
			copy(data[offset:], packets[k])
		}
		i = slots[len(slots)-1]
	}
	return data
}
