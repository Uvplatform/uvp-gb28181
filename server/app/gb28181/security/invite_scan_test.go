package security

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestUDPInviteScanAdmissionPersistsAndUnbans(t *testing.T) {
	clock := &fakeClock{now: time.Now()}
	agent := &fakeAgent{}
	store := NewGormStore(newSecurityStoreTestDB(t))
	r := NewRuntime(DefaultPolicy(), clock, agent, nil)
	r.store = store
	// Similar to the observed traffic: several calls per malformed From ID.
	for i := 0; i < 20; i++ {
		for n := 0; n < 4; n++ {
			packet := admissionSIPFrame("UDP", "INVITE", fmt.Sprint(1000+i), fmt.Sprintf("%d-%d", i, n), "")
			out, err := r.Admission().Filter(readProps(), packet)
			require.NoError(t, err)
			require.Empty(t, out)
			require.Equal(t, i == 19, r.Admission().IsBanned("198.51.100.10"))
			clock.now = clock.now.Add(time.Second)
		}
	}
	require.Len(t, agent.banCalls, 1)
	d := agent.banCalls[0]
	require.Equal(t, ReasonUDPInviteScan, d.Reason)
	require.Equal(t, "INVITE", d.TriggerMethod)
	require.True(t, d.Permanent)
	require.Equal(t, 20, d.TriggerCount)
	require.Equal(t, 20, d.TriggerThreshold)
	require.Equal(t, 600, d.WindowSeconds)
	rows, err := store.ActiveBans(context.Background(), clock.now)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "auto", rows[0].Origin)
	require.Equal(t, ReasonUDPInviteScan, rows[0].Decision.Reason)
	require.Equal(t, AgentStateApplied, rows[0].AgentState)
	require.True(t, rows[0].Decision.Permanent)
	require.NoError(t, r.Unban(d.SourceIP, "operator"))
	require.Empty(t, r.scorer.inviteScans)
	_, err = r.Admission().Filter(readProps(), admissionSIPFrame("UDP", "INVITE", "new-id", "new-call", ""))
	require.NoError(t, err)
	require.False(t, r.Admission().IsBanned(d.SourceIP))
}

func TestUDPInviteScanGates(t *testing.T) {
	for _, tc := range []string{"one ID", "19 IDs", "valid IDs", "missing ID", "burst", "expired", "different sources", "retransmission", "observe", "shared", "allowlist", "disabled", "private", "other method", "device scope"} {
		t.Run(tc, func(t *testing.T) {
			clock := &fakeClock{now: time.Unix(1000, 0)}
			p := DefaultPolicy()
			if tc == "observe" {
				p.Mode = ModeObserve
			}
			if tc == "private" {
				p.Allowlist = nil
			}
			s := NewScorer(p, clock, nil, nil)
			if tc == "disabled" {
				s.SetAutoBanEnabled(false)
			}
			const ip = "198.51.100.10"
			if tc == "shared" {
				require.NoError(t, s.UpdateTrustedEndpoint("device", "UDP", ip, clock.now.Add(time.Second)))
			}
			for i := 0; i < 40; i++ {
				e := Event{SourceIP: ip, Transport: "UDP", Method: "INVITE", Reason: ReasonInviteRate, DeviceID: fmt.Sprint(i + 100), TransactionID: fmt.Sprint(i), RiskScope: ScopeSource}
				switch tc {
				case "one ID":
					e.DeviceID = "900"
				case "19 IDs":
					e.DeviceID = fmt.Sprint(i % 19)
				case "valid IDs":
					e.DeviceID = fmt.Sprintf("%020d", i)
				case "missing ID":
					e.DeviceID = ""
				case "expired":
					if i%10 == 0 {
						clock.now = clock.now.Add(10 * time.Minute)
					}
				case "different sources":
					e.SourceIP = fmt.Sprintf("198.51.100.%d", 1+i%3)
				case "retransmission":
					e.TransactionID = "same"
				case "allowlist", "private":
					e.SourceIP = "192.168.2.3"
				case "other method":
					e.Method = "REGISTER"
				case "device scope":
					e.RiskScope = ScopeDevice
				}
				obs, d, err := s.Observe(e)
				require.NoError(t, err)
				require.Nil(t, d)
				if tc == "shared" && i >= 19 {
					require.Equal(t, DispositionSharedSource, obs.Disposition)
				}
				if tc != "burst" {
					clock.now = clock.now.Add(2 * time.Second)
				}
			}
		})
	}
}

func TestUDPInviteScanFastAndBounded(t *testing.T) {
	clock := &fakeClock{now: time.Unix(1000, 0)}
	p := DefaultPolicy()
	p.MaxEventKeys = 4
	s := NewScorer(p, clock, nil, nil)
	for n := 1; n <= 10; n++ {
		for i := 0; i <= 60; i++ {
			obs, d, err := s.Observe(Event{SourceIP: fmt.Sprintf("198.51.100.%d", n), RiskScope: ScopeSource, Transport: "UDP", Method: "INVITE", DeviceID: fmt.Sprint(i), Reason: ReasonInviteRate})
			require.NoError(t, err)
			if i < 60 {
				require.Nil(t, d)
			} else {
				require.NotNil(t, d)
				require.Equal(t, DispositionBanDecision, obs.Disposition)
				require.Equal(t, ActionBan, obs.Action)
			}
			clock.now = clock.now.Add(500 * time.Millisecond)
		}
	}
	require.LessOrEqual(t, len(s.inviteScans), p.MaxEventKeys)
	for _, ids := range s.inviteScans {
		require.LessOrEqual(t, len(ids), udpInviteScanIDs)
	}
}

func TestUDPInviteScanRuntimeModesAndTrust(t *testing.T) {
	for _, tc := range []struct {
		name          string
		mode          Mode
		ban, firewall bool
	}{
		{"strict", ModeStrict, true, true},
		{"app only", ModeApplication, true, false},
		{"observe", ModeObserve, false, false},
		{"trusted cascade", ModeProtect, false, false},
		{"allowlisted CIDR", ModeProtect, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clock := &fakeClock{now: time.Unix(1000, 0)}
			agent := &fakeAgent{}
			r := NewRuntime(DefaultPolicyWithMode(tc.mode), clock, agent, nil)
			switch tc.name {
			case "trusted cascade":
				r.SetPeerTrustResolver(func(ip, transport string) bool { return ip == "198.51.100.10" && transport == "UDP" })
			case "allowlisted CIDR":
				r.setAccessRules([]AccessRule{{ListType: ListAllowlist, MatchType: MatchCIDR, MatchValue: "198.51.100.0/24", Status: RuleEnabled}})
			}
			for i := 0; i < 20; i++ {
				packet := admissionSIPFrame("UDP", "INVITE", fmt.Sprint(i+100), fmt.Sprint(i), "")
				out, err := r.Admission().Filter(readProps(), packet)
				require.NoError(t, err)
				if !tc.ban {
					require.Equal(t, packet, out)
				}
				clock.now = clock.now.Add(2 * time.Second)
			}
			require.Equal(t, tc.ban, r.Admission().IsBanned("198.51.100.10"))
			require.Equal(t, tc.firewall, len(agent.banCalls) > 0)
		})
	}
}
