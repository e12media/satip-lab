package ts

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"
)

func TestLiveEITAdvancesBothServicesWithoutChangingPacketPositions(t *testing.T) {
	profiles := []ServiceProfile{
		{ID: "das-erste-hd", Name: "Das Erste HD", ServiceID: 1001, PMTPID: 5100},
		{ID: "arte-hd", Name: "arte HD", ServiceID: 1003, PMTPID: 5200},
	}
	packets := [][]byte{syntheticPacket(0, true, 0, psiPayload(patSection(profiles[0])))}
	for range 4 {
		packets = append(packets, syntheticPacket(8191, false, 0, nil))
	}
	mux := bytes.Join(packets, nil)
	InsertMuxEIT(mux, profiles, EITOptions{})
	bySID := map[int]ServiceProfile{1001: profiles[0], 1003: profiles[1]}
	now := time.Date(2026, 3, 29, 0, 59, 55, 0, time.UTC)
	latched := make(LiveEITSlot)
	a := RewriteLiveEIT(mux, bySID, now, 5*time.Second, 0, latched)
	b := RewriteLiveEIT(mux, bySID, now, 5*time.Second, 1, latched)
	for i := 1; i < 5; i++ {
		first, next := a[i*188:(i+1)*188], b[i*188:(i+1)*188]
		if PID(first) != 18 || !bytes.Equal(first[:5], next[:5]) || bytes.Equal(first[19:21], next[19:21]) {
			t.Fatalf("missing stable packet header and changed event at packet %d", i)
		}
		section := next[5:]
		length := 3 + int(binary.BigEndian.Uint16(section[1:])&4095)
		if (section[5]>>1)&31 != 1 || mpegCRC32(section[:length]) != 0 {
			t.Fatalf("invalid EIT version/CRC at packet %d", i)
		}
	}
	if !bytes.Equal(a[:188], mux[:188]) || !bytes.Equal(b[:188], mux[:188]) {
		t.Fatal("PAT was modified")
	}
}

func TestLiveEITKeepsPresentFollowingVersionAcrossChunkBoundary(t *testing.T) {
	profile := ServiceProfile{ID: "one", Name: "One", ServiceID: 1001}
	profiles := map[int]ServiceProfile{1001: profile}
	origin := time.Date(2026, 3, 29, 0, 59, 55, 0, time.UTC)
	tables := EITPresentFollowingSections(profile, EITOptions{Now: origin})
	present := syntheticPacket(18, true, 0, psiPayload(tables[0]))
	following := syntheticPacket(18, true, 1, psiPayload(tables[1]))
	latched := make(LiveEITSlot)
	one := RewriteLiveEIT(present, profiles, origin, 5*time.Second, 0, latched)
	two := RewriteLiveEIT(following, profiles, origin, 5*time.Second, 1, latched)
	three := RewriteLiveEIT(present, profiles, origin, 5*time.Second, 1, latched)
	if one[10] != two[10] || two[10] == three[10] || !bytes.Equal(two[19:26], three[19:26]) {
		t.Fatal("following must retain the previous version and promote on the next present")
	}
}
func TestMarkMuxSDTPresentFollowing(t *testing.T) {
	a := ServiceProfile{ID: "one", Name: "One", ServiceID: 1001}
	b := ServiceProfile{ID: "two", Name: "Two", ServiceID: 1002}
	one, two := sdtSection(a, false), sdtSection(b, false)
	section := append(bytes.Clone(one[:len(one)-4]), two[11:len(two)-4]...)
	section = append(section, 0, 0, 0, 0)
	binary.BigEndian.PutUint16(section[1:], 0xf000|uint16(len(section)-3))
	updateSectionCRC(section)
	packet := syntheticPacket(17, true, 0, psiPayload(section))
	markMuxSDTPresentFollowing(packet, 1, map[uint16]bool{1001: true, 1002: true})
	got := packet[5 : 5+len(section)]
	if got[5] != 0xc3 || got[13]&1 == 0 || got[len(one)-4+2]&1 == 0 || mpegCRC32(got) != 0 {
		t.Fatal("invalid SDT flags, version or CRC")
	}
	updated := bytes.Clone(packet)
	markMuxSDTPresentFollowing(packet, 1, map[uint16]bool{1001: true, 1002: true})
	if !bytes.Equal(packet, updated) {
		t.Fatal("second pass changed the SDT")
	}
}
