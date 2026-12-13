package ts

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/e12media/satip-lab/internal/channels"
)

func TestIconsInAllCatalogServices(t *testing.T) {
	catalog, err := channels.LoadCatalogFile("../../fixtures/astra-19.2e-dach.yaml")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for i, ch := range catalog {
		p := ServiceProfile{ID: ch.ID, Name: ch.Name, ServiceID: 1001 + i, PMTPID: ch.Pids[2]}
		src := Source{DVBLogos: "generated"}
		payload, err := src.LoadServicePayload(p)
		if err != nil {
			t.Fatal(err)
		}
		icon := readServiceIcon(t, payload, p.ServiceID)
		if _, err := png.Decode(bytes.NewReader(icon)); err != nil {
			t.Fatalf("%s: %v", ch.ID, err)
		}
		seen[string(icon)] = true
	}
	if len(seen) != 25 {
		t.Fatalf("distinct icons: %d", len(seen))
	}
}

func readServiceIcon(t *testing.T, payload []byte, sid int) []byte {
	t.Helper()
	var section []byte
	for i := 0; i+188 <= len(payload); i += 188 {
		p := payload[i : i+188]
		if PID(p) != 17 {
			continue
		}
		if p[1]&64 != 0 {
			if len(section) > 0 {
				break
			}
			section = append(section, p[5:]...)
		} else {
			section = append(section, p[4:]...)
		}
	}
	if len(section) < 20 {
		t.Fatal("missing SDT")
	}
	n := 3 + int(binary.BigEndian.Uint16(section[1:])&4095)
	if n > len(section) || n > 1024 || mpegCRC32(section[:n]) != 0 || int(binary.BigEndian.Uint16(section[11:])) != sid || int(binary.BigEndian.Uint16(section[14:])&4095) != n-20 {
		t.Fatal("bad SDT")
	}
	var b []byte
	next, last := 0, -1
	for d := section[16 : n-4]; len(d) > 0; d = d[2+int(d[1]):] {
		if d[0] != 127 {
			continue
		}
		data := d[2 : 2+int(d[1])]
		if data[0] != 0 || int(data[1]>>4) != next || data[2] != 0xf9 {
			t.Fatal("bad extension")
		}
		if next == 0 {
			last = int(data[1] & 15)
			if data[3] != 31 || data[4] != 9 || string(data[5:14]) != "image/png" {
				t.Fatal("wrong type")
			}
			data = data[14:]
		} else {
			data = data[3:]
		}
		if int(data[0]) != len(data)-1 {
			t.Fatal("wrong icon length")
		}
		b = append(b, data[1:]...)
		next++
	}
	if next == 0 || next != last+1 {
		t.Fatal("missing icon fragments")
	}
	return b
}

func TestFileIconUsesOnlySDTAndStuffing(t *testing.T) {
	p := ServiceProfile{ID: "one", Name: "One", ServiceID: 1001}
	src := Source{MediaDir: t.TempDir(), DVBLogos: t.TempDir()}
	file := filepath.Join(src.MediaDir, "one.ts")
	original := syntheticPacket(17, true, 0, psiPayload(sdtSection(p, true)))
	video := syntheticPacket(321, true, 0, []byte("preserve"))
	original = append(original, video...)
	original = append(original, syntheticNullTransport()...)
	if err := os.WriteFile(file, original, 0600); err != nil {
		t.Fatal(err)
	}
	unchanged := func() {
		v, err := src.LoadServicePayload(p)
		if err != nil || !bytes.Equal(v, original) {
			t.Fatal("unexpected media change", err)
		}
	}
	unchanged()
	icon := generatedIcon(p)
	path := filepath.Join(src.DVBLogos, "one.png")
	for _, data := range [][]byte{[]byte("not png"), make([]byte, 1025)} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		unchanged()
	}
	if err := os.WriteFile(path, icon, 0600); err != nil {
		t.Fatal(err)
	}
	payload, err := src.LoadServicePayload(p)
	if err != nil || len(payload) != len(original) || !bytes.Equal(payload[188:376], video) || !bytes.Equal(readServiceIcon(t, payload, p.ServiceID), icon) {
		t.Fatal("file icon", err)
	}
	p.ServiceID++
	unchanged()
	p.ServiceID--
	original = original[:376]
	if err := os.WriteFile(file, original, 0600); err != nil {
		t.Fatal(err)
	}
	unchanged()
}

func TestPreserveMultiSectionSDT(t *testing.T) {
	p := ServiceProfile{ID: "one", Name: "One", ServiceID: 1001}
	src := Source{DVBLogos: "generated"}
	var data []byte
	for i := 0; i < 2; i++ {
		q := p
		q.ServiceID += i
		section := sdtSection(q, true)
		section[6] = byte(i)
		section[7] = 1
		section = appendCRC(section[:len(section)-4])
		data = append(data, syntheticPacket(17, true, byte(i), psiPayload(section))...)
		data = append(data, syntheticNullTransport()...)
	}
	original := bytes.Clone(data)
	if !bytes.Equal(src.withServiceIcon(data, p, false), original) {
		t.Fatal("partially updated a multi-section SDT")
	}
}

func TestOmitUnmodifiedDuplicateAtEndOfLoop(t *testing.T) {
	p := ServiceProfile{ID: "one", Name: "One", ServiceID: 1001}
	src := Source{DVBLogos: "generated"}
	packet := syntheticPacket(17, true, 0, psiPayload(sdtSection(p, true)))
	data := append(bytes.Clone(packet), syntheticNullTransport()...)
	data = append(data, packet...)
	got := src.withServiceIcon(data, p, false)
	if PID(got[len(got)-188:]) != 8191 {
		t.Fatal("stale SDT would replace the icon at each loop boundary")
	}
	readServiceIcon(t, got, p.ServiceID)
}
