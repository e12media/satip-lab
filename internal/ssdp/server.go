package ssdp

import (
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/e12media/satip-lab/internal/config"
	"golang.org/x/net/ipv4"
)

type Server struct {
	cfg    config.Config
	conn   *net.UDPConn
	stopCh chan struct{}
}

func New(cfg config.Config) *Server {
	return &Server{cfg: cfg}
}

func (s *Server) Start() error {
	addr, err := net.ResolveUDPAddr("udp4", fmt.Sprintf(":%d", s.cfg.SSDPort))
	if err != nil {
		return err
	}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		return err
	}
	mcast := &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}
	stop := make(chan struct{})
	s.conn, s.stopCh = conn, stop
	go s.readLoop(conn)
	packet := ipv4.NewPacketConn(conn)
	if err := joinMulticastGroup(packet, mcast); err != nil {
		return fmt.Errorf("join SSDP multicast group (unicast remains available): %w", err)
	}
	go s.notifyLoop(conn, mcast, stop)
	return nil
}

func joinMulticastGroup(conn *ipv4.PacketConn, group *net.UDPAddr) error {
	defaultErr := conn.JoinGroup(nil, group)
	if defaultErr == nil {
		return nil
	}
	// Some systems cannot resolve a default multicast interface even when a
	// usable IPv4 interface exists. Try explicit memberships in that case.
	interfaces, err := net.Interfaces()
	if err != nil {
		return defaultErr
	}
	joined := false
	for i := range interfaces {
		iface := &interfaces[i]
		if iface.Flags&(net.FlagUp|net.FlagMulticast) != net.FlagUp|net.FlagMulticast {
			continue
		}
		if conn.JoinGroup(iface, group) == nil {
			joined = true
		}
	}
	if joined {
		return nil
	}
	return defaultErr
}

func (s *Server) Stop() {
	if s.stopCh != nil {
		close(s.stopCh)
		s.stopCh = nil
	}
	if s.conn != nil {
		_ = s.conn.Close()
		s.conn = nil
	}
}

func (s *Server) readLoop(conn *net.UDPConn) {
	buf := make([]byte, 4096)
	for {
		n, remote, err := conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if isSatIPSearch(string(buf[:n])) {
			_, _ = conn.WriteToUDP([]byte(s.searchResponse()), remote)
		}
	}
}

func (s *Server) notifyLoop(conn *net.UDPConn, multicast *net.UDPAddr, stop <-chan struct{}) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			msg := []byte(s.notifyMessage())
			_, _ = conn.WriteToUDP(msg, multicast)
		}
	}
}

func isSatIPSearch(payload string) bool {
	upper := strings.ToUpper(payload)
	if !strings.Contains(upper, "M-SEARCH") {
		return false
	}
	return strings.Contains(upper, strings.ToUpper(config.SatIPSearchTarget)) ||
		strings.Contains(upper, "SES-COM:DEVICE:SATIPSERVER")
}

func (s *Server) searchResponse() string {
	profile := s.cfg.CompatibilityProfile()
	return strings.Join([]string{
		"HTTP/1.1 200 OK",
		"CACHE-CONTROL: max-age=1800",
		"EXT:",
		"LOCATION: " + s.cfg.DeviceDescriptionURL(),
		"CONFIGID.UPNP.ORG: 1",
		"SERVER: " + profile.SSDP.Server,
		"ST: " + profile.SSDP.ST,
		"USN: " + profile.SSDP.USN,
		"", "",
	}, "\r\n")
}

func (s *Server) notifyMessage() string {
	profile := s.cfg.CompatibilityProfile()
	return strings.Join([]string{
		"NOTIFY * HTTP/1.1",
		"HOST: 239.255.255.250:1900",
		"CACHE-CONTROL: max-age=1800",
		"LOCATION: " + s.cfg.DeviceDescriptionURL(),
		"CONFIGID.UPNP.ORG: 1",
		"NT: " + profile.SSDP.ST,
		"NTS: ssdp:alive",
		"SERVER: " + profile.SSDP.Server,
		"USN: " + profile.SSDP.USN,
		"", "",
	}, "\r\n")
}
