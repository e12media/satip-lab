package rtsp

import (
	"time"

	"github.com/e12media/satip-lab/internal/epg"
	"github.com/e12media/satip-lab/internal/lab"
	"github.com/e12media/satip-lab/internal/ts"
)

func (s *Server) muxServiceProfiles(mux lab.Mux) []ts.ServiceProfile {
	var profiles []ts.ServiceProfile
	for _, service := range s.lab.Catalog().Services {
		if service.MuxID == mux.ID {
			profiles = append(profiles, ts.ServiceProfile{
				ID: service.ID, Name: service.Name, ServiceID: service.ServiceID,
				PMTPID: service.PMTPID, VideoPID: service.VideoPID, AudioPID: service.AudioPID,
			})
		}
	}
	return profiles
}

func (s *Server) liveEITForMux(mux lab.Mux) func([]byte, time.Time) []byte {
	clock, err := epg.ParseClock(s.cfg.EPGClock)
	if err != nil {
		return nil
	}
	profiles := make(map[int]ts.ServiceProfile)
	for _, profile := range s.muxServiceProfiles(mux) {
		profiles[profile.ServiceID] = profile
	}
	duration := time.Duration(s.cfg.EITEventSeconds) * time.Second
	start := s.startedAt
	if clock.Mode == "real" {
		clock.Now = start.In(clock.Now.Location())
	}
	latched := make(ts.LiveEITSlot)
	return func(chunk []byte, now time.Time) []byte {
		slot := int64(now.Sub(start) / duration)
		return ts.RewriteLiveEIT(chunk, profiles, clock.Now, duration, slot, latched)
	}
}
