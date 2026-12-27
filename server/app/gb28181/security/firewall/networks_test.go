package firewall

import (
	"context"
	"net"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"uvplatform.com/uvp-gb28181/app/gb28181/security"
)

func TestNetworkExemptionsApplyToEntireTarget(t *testing.T) {
	_, n, err := net.ParseCIDR("192.0.2.64/26")
	require.NoError(t, err)
	backend := NewMemoryBackend()
	a := New(backend, nil, []net.IPNet{*n})
	d := security.BanDecision{SourceIP: "192.0.2.0/24", Permanent: true}
	require.ErrorIs(t, a.Ban(d), ErrAllowlisted)
	require.NoError(t, a.Reconcile([]security.BanDecision{d}))
	require.Zero(t, a.Status().AppliedRules)
	require.Equal(t, []string{"192.0.2.64/26"}, a.Status().ProtectedNetworks)
	d.SourceIP = "192.0.2.18/26"
	require.NoError(t, a.Reconcile([]security.BanDecision{d}))
	require.Contains(t, backend.rules, "192.0.2.0/26")
	require.NoError(t, a.Reconcile(nil))
	require.Empty(t, backend.rules)
}

func TestNftNetworkJSON(t *testing.T) {
	input := []byte(`{"nftables":[{"set":{"elem":[{"prefix":{"addr":"192.0.2.0","len":25}},{"elem":{"val":{"prefix":{"addr":"198.51.100.0","len":28}},"timeout":120}},{"elem":{"val":"203.0.113.10","expires":60}}]}}]}`)
	b := NftBackend{cfg: NftConfig{Destination: net.ParseIP("192.0.2.2")}, runner: &fakeRunner{fn: func(string, []string, string) ([]byte, error) { return input, nil }}}
	got, err := b.List()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"192.0.2.0/25", "198.51.100.0/28", "203.0.113.10"}, got)
	require.Error(t, b.Replace(map[string]time.Time{"192.0.2.1/24; delete table": {}}))
	require.Error(t, b.Replace(map[string]time.Time{"2001:db8::/64": {}}))
}

// Opt in only in a disposable network namespace, with no existing UVP table.
func TestIsolatedNftNetworks(t *testing.T) {
	if os.Getenv("UVP_NFT_TEST") != "isolated" {
		t.Skip("requires disposable namespace")
	}
	ctx := context.Background()
	runner := execCommandRunner{}
	if _, err := runner.Run(ctx, "nft", []string{"list", "table", "inet", "uvp_sip_guard"}, nil); err == nil {
		t.Fatal("existing table")
	}
	b, err := NewNftBackend(ctx, nil, NftConfig{Interface: "lo", Destination: net.ParseIP("192.0.2.3"), Port: 59862})
	require.NoError(t, err)
	defer runner.Run(ctx, "nft", []string{"delete", "table", "inet", "uvp_sip_guard"}, nil)
	a := New(b, nil, nil)
	require.NoError(t, b.CheckRules(ctx))
	ip := security.BanDecision{SourceIP: "198.51.100.10", Permanent: true}
	subnet := security.BanDecision{SourceIP: "203.0.113.0/24", Permanent: true}
	require.NoError(t, a.Reconcile([]security.BanDecision{subnet, ip}))
	check := func(expected ...string) {
		got, err := b.List()
		require.NoError(t, err)
		require.ElementsMatch(t, expected, got)
		require.Equal(t, len(expected), a.Status().AppliedRules)
	}
	check(ip.SourceIP, subnet.SourceIP)
	require.NoError(t, a.SetSIPPort(ctx, 59863))
	check(ip.SourceIP, subnet.SourceIP)
	require.NoError(t, a.Unban(ip.SourceIP))
	check(subnet.SourceIP)
	require.NoError(t, a.Ban(ip))
	check(ip.SourceIP, subnet.SourceIP)
	parts := []security.BanDecision{ip, {SourceIP: "203.0.113.0/26", Permanent: true}, {SourceIP: "203.0.113.128/25", CreatedAt: time.Now(), TTL: time.Hour}}
	require.NoError(t, a.Reconcile(parts))
	check(ip.SourceIP, parts[1].SourceIP, parts[2].SourceIP)
	require.NoError(t, a.Reconcile(parts))
	check(ip.SourceIP, parts[1].SourceIP, parts[2].SourceIP)
	require.NoError(t, a.Reconcile(nil))
	check()
}
