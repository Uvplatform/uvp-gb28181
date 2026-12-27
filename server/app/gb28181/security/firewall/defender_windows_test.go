//go:build windows

package firewall

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/go-ole/go-ole"
	"github.com/stretchr/testify/require"
	"uvplatform.com/uvp-gb28181/app/gb28181/security"
)

// Opt in only on a dedicated Windows test host with no existing UVP rules.
// Uses documentation-only source addresses and never alters firewall profiles.
func TestDefenderRuleLifecycle(t *testing.T) {
	if os.Getenv("UVP_TEST_DEFENDER") != "isolated" {
		t.Skip("requires isolated Windows firewall")
	}
	backend := &DefenderBackend{}
	require.Error(t, backend.Add("not-an-address", time.Time{}))
	require.NoError(t, backend.SetSIPPort(context.Background(), 59862))
	err := withDefender(func(policy, rules *ole.IDispatch) error {
		if err := syncDefenderRules(rules, nil, 0, false); err != nil {
			return err
		}
		defer func() { require.NoError(t, syncDefenderRules(rules, nil, 0, true)) }()
		t.Log("profile health:", checkProfiles(policy))
		entries := map[string]time.Time{"192.0.2.17": {}}
		if err := syncDefenderRules(rules, entries, 59862, true); err != nil {
			return err
		}
		if err := syncDefenderRules(rules, entries, 59862, false); err != nil {
			return err
		}
		entries["203.0.113.6"] = time.Now().Add(time.Minute)
		entries["198.51.100.0/25"] = time.Time{}
		if err := syncDefenderRules(rules, entries, 59863, true); err != nil {
			return err
		}
		if err := syncDefenderRules(rules, entries, 59863, false); err != nil {
			return err
		}
		delete(entries, "192.0.2.17")
		return syncDefenderRules(rules, entries, 59863, true)
	})
	require.NoError(t, err)
	require.NoError(t, backend.Replace(nil))
}

func TestDefenderService(t *testing.T) {
	if os.Getenv("UVP_TEST_DEFENDER") != "service" {
		t.Skip("requires isolated service")
	}
	client := security.NewFirewallAgentClient("", 5*time.Second)
	client.(interface{ SetSIPPort(uint16) }).SetSIPPort(59862)
	require.NoError(t, client.(security.ReconcileCapable).Reconcile(nil))
	status := client.Status()
	t.Logf("status: %+v", status)
	require.Equal(t, security.AgentCapabilitySupported, status.Capability)
	if status.Connected {
		require.NoError(t, client.Ban(security.BanDecision{SourceIP: "203.0.113.8", Permanent: true}))
		require.Equal(t, 1, client.Status().AppliedRules)
		require.NoError(t, client.Unban("203.0.113.8"))
		require.Zero(t, client.Status().AppliedRules)
	} else {
		require.Contains(t, status.LastError, "当前网络未启用")
		require.Error(t, client.Ban(security.BanDecision{SourceIP: "203.0.113.8", Permanent: true}))
	}
}
