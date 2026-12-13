package ts

import (
	"bytes"
	"testing"
)

func TestInsertMediaEIT(t *testing.T) {
	p := ServiceProfile{ID: "zdf-hd", ServiceID: 1002, PMTPID: 6100, VideoPID: 6110, AudioPID: 6120}
	pat := syntheticPacket(0, true, 0, psiPayload(patSection(p)))
	video := syntheticPacket(6110, true, 0, nil)
	null := syntheticPacket(8191, false, 0, nil)
	clip := bytes.Join([][]byte{pat, null, video, null}, nil)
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
	again := append(bytes.Clone(clip), null...)
	again = append(again, null...)
	before := bytes.Clone(again)
	insertMediaEIT(again, p, EITOptions{})
	if !bytes.Equal(again, before) {
		t.Fatal("duplicate EIT insertion")
	}
}
