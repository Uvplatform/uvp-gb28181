package security

import (
	"strings"
	"time"
)

const (
	udpInviteScanIDs     = 20
	udpInviteScanMinSpan = 30 * time.Second
)

type inviteScanID struct {
	id string
	at time.Time
}

// An unverified datagram alone must never qualify for an IP ban. Only a
// sustained sweep of distinct malformed From IDs can bypass source verification.
// State shares the unverified INVITE key's eviction and unban lifecycle.
func (s *Scorer) observeUDPInviteScan(key string, event Event) bool {
	id := strings.TrimSpace(event.DeviceID)
	if id == "" || len(id) > 64 || ValidDeviceID(id) {
		return false
	}
	entries := s.inviteScans[key]
	for len(entries) > 0 && event.Occurred.Sub(entries[0].at) >= persistentInviteWindow {
		entries = entries[1:]
	}
	for _, e := range entries {
		if e.id == id {
			return false
		}
	}
	// Keep the first observation through fast bursts so sustained high rates
	// cannot push the entire sample into the last few seconds.
	if len(entries) == udpInviteScanIDs {
		copy(entries[1:], entries[2:])
		entries = entries[:udpInviteScanIDs-1]
	}
	entries = append(entries, inviteScanID{id: strings.Clone(id), at: event.Occurred})
	s.inviteScans[key] = entries
	return len(entries) == udpInviteScanIDs && event.Occurred.Sub(entries[0].at) >= udpInviteScanMinSpan
}
