package security

import (
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type ruleAgent struct {
	activationAgent
	current []BanDecision
	status  AgentStatus
}

func (a *ruleAgent) Status() AgentStatus { return a.status }
func (a *ruleAgent) Reconcile(ds []BanDecision) error {
	if a.failure != nil {
		return a.failure
	}
	a.current = append([]BanDecision(nil), ds...)
	return nil
}
func (a *ruleAgent) Unban(ip string) error {
	return errors.New("unexpected individual removal of " + ip)
}
func (a *ruleAgent) matches(t *testing.T, ip string) int {
	count := 0
	for _, d := range a.current {
		p, err := FirewallPrefix(d.SourceIP)
		require.NoError(t, err)
		if p.Contains(netip.MustParseAddr(ip)) {
			count++
		}
	}
	return count
}

func TestManualHostNetworksRespectExemptionsAndRecover(t *testing.T) {
	ctx := t.Context()
	store := NewGormStore(newSecurityStoreTestDB(t))
	agent := &ruleAgent{status: AgentStatus{Connected: true, AddressBits: 32, ProtectedNetworks: []string{"203.0.113.64/26"}}}
	r, err := NewPersistentRuntime(ctx, store, nil, agent, nil)
	require.NoError(t, err)
	defer r.Close(ctx)
	subnet := AccessRule{ListType: ListBlacklist, MatchType: MatchCIDR, MatchValue: "203.0.113.7/24", Status: RuleEnabled}
	require.NoError(t, r.CreateAccessRule(&subnet, "operator"))
	require.Equal(t, "partial", r.AccessRules(ListBlacklist)[0].FirewallState)
	require.Zero(t, agent.matches(t, "203.0.113.82"))
	require.Equal(t, 1, agent.matches(t, "203.0.113.4"))
	require.NoError(t, r.CreateAccessRule(&AccessRule{ListType: ListBlacklist, MatchType: MatchUserAgent, MatchValue: "test-*"}, "operator"))
	require.Len(t, agent.current, 2)
	allow := AccessRule{ListType: ListAllowlist, MatchType: MatchIP, MatchValue: "203.0.113.4"}
	require.NoError(t, r.CreateAccessRule(&allow, "operator"))
	require.Zero(t, agent.matches(t, allow.MatchValue))
	require.Equal(t, 1, agent.matches(t, "203.0.113.3"))
	require.Equal(t, 1, agent.matches(t, "203.0.113.5"))
	require.NoError(t, r.Close(ctx))
	agent.current = nil
	restored, err := NewPersistentRuntime(ctx, store, nil, agent, nil)
	require.NoError(t, err)
	defer restored.Close(ctx)
	require.Zero(t, agent.matches(t, allow.MatchValue))
	require.Equal(t, 1, agent.matches(t, "203.0.113.5"))
	require.NoError(t, restored.DeleteAccessRule(allow.ID, "operator"))
	require.Equal(t, 1, agent.matches(t, allow.MatchValue))
	for _, mode := range []Mode{ModeObserve, ModeApplication, ModeStrict, ModeProtect} {
		policy := restored.Policy()
		policy.Mode = mode
		require.NoError(t, restored.UpdatePolicy(policy))
		if mode == ModeObserve || mode == ModeApplication {
			require.Empty(t, agent.current)
		} else {
			require.Equal(t, 1, agent.matches(t, "203.0.113.3"))
		}
	}
	subnet.Status = RuleDisabled
	require.NoError(t, restored.UpdateAccessRule(subnet, "operator"))
	require.Empty(t, agent.current)
	subnet.Status = RuleEnabled
	require.NoError(t, restored.UpdateAccessRule(subnet, "operator"))
	require.NotEmpty(t, agent.current)
	require.NoError(t, restored.DeleteAccessRule(subnet.ID, "operator"))
	require.Empty(t, agent.current)
}

func TestManualAndAutomaticHaveIndependentLifetimes(t *testing.T) {
	for _, match := range []AccessMatchType{MatchIP, MatchCIDR} {
		for _, releaseAuto := range []bool{true, false} {
			t.Run(string(match)+map[bool]string{true: "-auto-first", false: "-manual-first"}[releaseAuto], func(t *testing.T) {
				ctx := t.Context()
				store := NewGormStore(newSecurityStoreTestDB(t))
				d := BanDecision{DecisionID: "risk", SourceIP: "192.0.2.33", CreatedAt: time.Now(), Permanent: true}
				require.NoError(t, store.SaveBan(ctx, FirewallBan{Decision: d, Origin: "auto", Status: BanActive}))
				agent := &ruleAgent{status: AgentStatus{Connected: true}}
				r, err := NewPersistentRuntime(ctx, store, nil, agent, nil)
				require.NoError(t, err)
				defer r.Close(ctx)
				rule := AccessRule{ListType: ListBlacklist, MatchType: match, MatchValue: d.SourceIP}
				if match == MatchCIDR {
					rule.MatchValue += "/24"
				}
				require.NoError(t, r.CreateAccessRule(&rule, "operator"))
				require.Equal(t, AgentStateApplied, r.AccessRules(ListBlacklist)[0].FirewallState)
				require.Equal(t, AgentStateApplied, r.Bans()[0].AgentState)
				require.Equal(t, 1, agent.matches(t, d.SourceIP))
				if releaseAuto {
					require.NoError(t, r.Unban(d.DecisionID, "operator"))
					require.Equal(t, 1, agent.matches(t, d.SourceIP))
					require.NoError(t, r.DeleteAccessRule(rule.ID, "operator"))
					require.Empty(t, agent.current)
				} else {
					require.NoError(t, r.DeleteAccessRule(rule.ID, "operator"))
					require.Equal(t, 1, agent.matches(t, d.SourceIP))
					require.Len(t, agent.current, 1)
					require.Equal(t, d.DecisionID, agent.current[0].DecisionID)
				}
			})
		}
	}
}

func TestManualRulesRetryAndNeverClaimUnsupportedCoverage(t *testing.T) {
	ctx := t.Context()
	store := NewGormStore(newSecurityStoreTestDB(t))
	agent := &ruleAgent{status: AgentStatus{Connected: true, AddressBits: 32}}
	r, err := NewPersistentRuntime(ctx, store, nil, agent, nil)
	require.NoError(t, err)
	defer r.Close(ctx)
	agent.failure = errors.New("offline")
	rule := AccessRule{ListType: ListBlacklist, MatchType: MatchIP, MatchValue: "192.0.2.3"}
	require.NoError(t, r.CreateAccessRule(&rule, "operator"))
	require.Equal(t, AgentStateFailed, r.AccessRules(ListBlacklist)[0].FirewallState)
	require.Empty(t, agent.current)
	agent.failure = nil
	require.NoError(t, r.reconcileAgent())
	require.Equal(t, AgentStateApplied, r.AccessRules(ListBlacklist)[0].FirewallState)
	require.Len(t, agent.current, 1)
	require.True(t, agent.current[0].Permanent)
	for value, state := range map[string]string{"10.10.10.10": "exempt", "2001:db8::1": "failed"} {
		require.NoError(t, r.CreateAccessRule(&AccessRule{ListType: ListBlacklist, MatchType: MatchIP, MatchValue: value}, "operator"))
		for _, row := range r.AccessRules(ListBlacklist) {
			if row.MatchValue == value {
				require.Equal(t, state, row.FirewallState)
			}
		}
	}
	require.Len(t, agent.current, 1)
	agent.failure = errors.New("offline")
	require.NoError(t, r.DeleteAccessRule(rule.ID, "operator"))
	require.NotEmpty(t, r.AgentStatus().LastError)
	agent.failure = nil
	require.NoError(t, r.reconcileAgent())
	require.Empty(t, agent.current)
}

func TestDisjointTargetsPreserveLongestExpiry(t *testing.T) {
	now := time.Now()
	targets := disjointTargets([]BanDecision{
		{SourceIP: "2001:db8::/64", CreatedAt: now, TTL: time.Hour},
		{SourceIP: "2001:db8::4", Permanent: true},
		{SourceIP: "2001:db8::/66", CreatedAt: now, TTL: time.Minute},
	})
	agent := ruleAgent{current: targets}
	require.Equal(t, 1, agent.matches(t, "2001:db8::4"))
	require.Equal(t, 1, agent.matches(t, "2001:db8::5"))
	require.Zero(t, agent.matches(t, "2001:db8:1::5"))
	for _, d := range targets {
		if d.SourceIP != "2001:db8::4" {
			require.Equal(t, time.Hour, d.TTL)
		} else {
			require.True(t, d.Permanent)
		}
	}
}
