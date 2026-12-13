package ts

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestInsertMediaEIT(t *testing.T) {
	p := ServiceProfile{ID: "zdf-hd", ServiceID: 1002, PMTPID: 6100, VideoPID: 6110, AudioPID: 6120}
	pat := syntheticPacket(0, true, 0, psiPayload(patSection(p)))
	video := syntheticPacket(6110, true, 0, nil)
	null := syntheticPacket(8191, false, 0, nil)
	sdt := sdtSection(p, false)
	binary.BigEndian.PutUint16(sdt[8:], 0xff01)
	updateSectionCRC(sdt)
	service := syntheticPacket(17, true, 0, psiPayload(sdt))
	clip := bytes.Join([][]byte{pat, null, video, null, service}, nil)
	for _, short := range [][]byte{bytes.Join([][]byte{pat, null, service}, nil), bytes.Join([][]byte{pat, null, null}, nil)} {
		copyBefore := bytes.Clone(short)
		insertMediaEIT(short, p, EITOptions{})
		if !bytes.Equal(short, copyBefore) {
			t.Fatal("partial insertion")
		}
	}
	mismatch := bytes.Clone(clip)
	other := mismatch[4*188+5 : 4*188+5+len(sdt)]
	other[4]++
	updateSectionCRC(other)
	beforeIDs := bytes.Clone(mismatch)
	insertMediaEIT(mismatch, p, EITOptions{})
	if !bytes.Equal(mismatch, beforeIDs) {
		t.Fatal("mismatched transport modified")
	}
	original := bytes.Clone(clip)
	corrupt := bytes.Clone(clip)
	corrupt[20] ^= 1
	beforeCRC := bytes.Clone(corrupt)
	insertMediaEIT(corrupt, p, EITOptions{})
	if !bytes.Equal(corrupt, beforeCRC) {
		t.Fatal("corrupt PAT modified")
	}
	wrong := p
	wrong.ServiceID++
	insertMediaEIT(clip, wrong, EITOptions{})
	if !bytes.Equal(clip, original) {
		t.Fatal("mismatched service modified")
	}
	insertMediaEIT(clip, p, EITOptions{})
	if PID(clip[188:]) != 18 || PID(clip[564:]) != 18 || !bytes.Equal(clip[376:564], video) {
		t.Fatal("invalid insertion")
	}
	actual := singleServiceSDT(clip[4*188:], p.ServiceID)
	if actual == nil || actual[13]&3 != 1 {
		t.Fatal("SDT not updated or invalid checksum")
	}
	for _, offset := range []int{188 + 5, 564 + 5} {
		sec := clip[offset:]
		n := 3 + int(binary.BigEndian.Uint16(sec[1:])&4095)
		if mpegCRC32(sec[:n]) != 0 || !bytes.Equal(sec[8:12], []byte{0, 1, 0xff, 1}) {
			t.Fatal("EIT mismatch")
		}
	}
	again := append(bytes.Clone(clip), null...)
	again = append(again, null...)
	before := bytes.Clone(again)
	insertMediaEIT(again, p, EITOptions{})
	if !bytes.Equal(again, before) {
		t.Fatal("duplicate EIT insertion")
	}
}
