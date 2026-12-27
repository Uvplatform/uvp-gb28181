package security

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPolicyDeactivationKeepsAdmissionAndLedgerConsistent(t *testing.T) {
	for _, tc := range []struct {
		name    string
		mode    Mode
		failure bool
	}{
		{"Observe", ModeObserve, false}, {"AppOnly", ModeApplication, false}, {"ObserveSyncError", ModeObserve, true}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			store := NewGormStore(newSecurityStoreTestDB(t))
			agent := &activationAgent{}
			r, err := NewPersistentRuntime(ctx, store, nil, agent, nil)
			require.NoError(t, err)
			defer r.Close(ctx)
			item := BanDecision{DecisionID: "review", SourceIP: "198.51.100.10", CreatedAt: time.Now(), Permanent: true}
			r.bans.Upsert(item, "auto")
			require.NoError(t, r.admit.Ban(item.SourceIP, time.Time{}))
			require.NoError(t, r.applyBan(item))
			next := r.Policy()
			next.Mode = tc.mode
			if tc.failure {
				agent.failure = errors.New("mock sync failed")
			}
			err = r.UpdatePolicy(next, "review")
			saved, loadErr := store.LoadPolicy(ctx)
			require.NoError(t, loadErr)
			if tc.failure {
				require.Error(t, err)
				require.Equal(t, ModeProtect, saved.Mode)
				require.Equal(t, ModeProtect, r.Policy().Mode)
				require.True(t, r.admit.IsBanned(item.SourceIP))
			} else {
				require.NoError(t, err)
				require.Equal(t, AgentStateInactive, r.Bans()[0].AgentState)
				require.Equal(t, tc.mode == ModeApplication, r.Bans()[0].ApplicationActive)
				require.Equal(t, 0, agent.writes[len(agent.writes)-1])
			}
		})
	}
}

func TestBanHitCountSurvivesRestart(t *testing.T) {
	ctx := t.Context()
	store := NewGormStore(newSecurityStoreTestDB(t))
	agent := NewUnsupportedFirewallClient()
	d := BanDecision{DecisionID: "review", SourceIP: "198.51.100.10", CreatedAt: time.Now().Add(-time.Minute), Permanent: true}
	require.NoError(t, store.SaveBan(ctx, FirewallBan{Decision: d, Status: BanActive, Origin: "auto"}))
	r, err := NewPersistentRuntime(ctx, store, nil, agent, nil)
	require.NoError(t, err)
	require.True(t, r.admit.RejectBannedSource(readProps()))
	require.NoError(t, r.Close(ctx))
	r2, err := NewPersistentRuntime(ctx, store, nil, agent, nil)
	require.NoError(t, err)
	defer r2.Close(ctx)
	require.EqualValues(t, 1, r2.Bans()[0].BlockedCountAfterBan)
	require.True(t, r.Bans()[0].LastBlockedAt.Equal(r2.Bans()[0].LastBlockedAt))
}

func TestApplicationOnlyBanRetriesAfterDatabaseRecovery(t *testing.T) {
	ctx := t.Context()
	base := NewGormStore(newSecurityStoreTestDB(t))
	p := DefaultPolicyWithMode(ModeApplication)
	require.NoError(t, base.SavePolicy(ctx, p, "review"))
	store := &countingBanStore{Store: base, saveErr: errors.New("temporary database issue")}
	r, err := NewPersistentRuntime(ctx, store, nil, &activationAgent{}, nil)
	require.NoError(t, err)
	defer r.Close(ctx)
	d := BanDecision{DecisionID: "review", SourceIP: "198.51.100.10", CreatedAt: time.Now(), Permanent: true}
	r.bans.Upsert(d, "auto")
	require.Error(t, r.applyBan(d))
	require.True(t, r.Snapshot().PersistenceError)
	store.saveErr = nil
	require.NoError(t, r.reconcileAgent())
	require.NoError(t, r.reconcileAgent())
	rows, err := base.ActiveBans(ctx, time.Now())
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.False(t, r.Snapshot().PersistenceError)
	require.Equal(t, AgentStateInactive, rows[0].AgentState)
	require.NoError(t, r.Unban(d.DecisionID, "review"))
	require.NoError(t, r.reconcileAgent())
	rows, err = base.ActiveBans(ctx, time.Now())
	require.NoError(t, err)
	require.Empty(t, rows)
}

func TestManualAllowlistSuspendsAndRestoresEnforcement(t *testing.T) {
	ctx := t.Context()
	store := NewGormStore(newSecurityStoreTestDB(t))
	agent := &activationAgent{}
	d := BanDecision{DecisionID: "review", SourceIP: "198.51.100.10", CreatedAt: time.Now().Add(-time.Minute), Permanent: true}
	require.NoError(t, store.SaveBan(ctx, FirewallBan{Decision: d, Status: BanActive, Origin: "auto"}))
	r, err := NewPersistentRuntime(ctx, store, nil, agent, nil)
	require.NoError(t, err)
	defer r.Close(ctx)
	require.NoError(t, r.CreateAccessRule(&AccessRule{ListType: ListAllowlist, MatchType: MatchIP, MatchValue: d.SourceIP, Status: RuleEnabled}, "review"))
	require.NoError(t, r.reconcileAgent())
	require.Equal(t, 0, agent.writes[len(agent.writes)-1])
	require.False(t, r.Bans()[0].ApplicationActive)
	require.Equal(t, AgentStateInactive, r.Bans()[0].AgentState)
	require.Equal(t, DispositionAllowlisted, riskDisposition(t, r, d.SourceIP))
	require.NoError(t, r.DeleteAccessRule(r.AccessRules(ListAllowlist)[0].ID, "review"))
	require.True(t, r.admit.RejectBannedSource(readProps()))
	require.True(t, r.Bans()[0].ApplicationActive)
	require.Equal(t, AgentStateApplied, r.Bans()[0].AgentState)
	require.Equal(t, 1, agent.writes[len(agent.writes)-1])
}

type delayedRuleStore struct {
	Store
	captured chan struct{}
	resume   chan struct{}
	calls    atomic.Int32
}

func (s *delayedRuleStore) ListAccessRules(ctx context.Context, kind AccessListType) ([]AccessRule, error) {
	n := s.calls.Add(1)
	rows, err := s.Store.ListAccessRules(ctx, kind)
	if n == 2 {
		close(s.captured)
		<-s.resume
	}
	return rows, err
}

func TestConcurrentRuleUpdatesPublishLatestSnapshot(t *testing.T) {
	ctx := t.Context()
	base := NewGormStore(newSecurityStoreTestDB(t))
	st := &delayedRuleStore{Store: base, captured: make(chan struct{}), resume: make(chan struct{})}
	r, err := NewPersistentRuntime(ctx, st, nil, NewUnsupportedFirewallClient(), nil)
	require.NoError(t, err)
	defer r.Close(ctx)
	makeRule := func(ip string) *AccessRule {
		return &AccessRule{ListType: ListBlacklist, MatchType: MatchIP, MatchValue: ip, Status: RuleEnabled}
	}
	done := make(chan error, 1)
	go func() { done <- r.CreateAccessRule(makeRule("192.0.2.1"), "review") }()
	<-st.captured
	second := make(chan error, 1)
	go func() { second <- r.CreateAccessRule(makeRule("192.0.2.2"), "review") }()
	select {
	case <-second:
		close(st.resume)
		t.Fatal("second update overtook the first reload")
	case <-time.After(30 * time.Millisecond):
	}
	close(st.resume)
	require.NoError(t, <-done)
	require.NoError(t, <-second)
	db, err := base.ListAccessRules(ctx, ListBlacklist)
	require.NoError(t, err)
	require.Len(t, db, 2)
	require.Len(t, r.AccessRules(ListBlacklist), len(db))
}

func riskDisposition(t *testing.T, r *Runtime, ip string) Disposition {
	t.Helper()
	event, decision, err := r.scorer.Observe(Event{SourceIP: ip, Reason: ReasonUnknownMethod, Transport: "TCP"})
	require.NoError(t, err)
	require.Nil(t, decision)
	return event.Disposition
}

func TestMemoryFallbackReportsAndRejectsPolicyEdits(t *testing.T) {
	r := NewRuntime(DefaultPolicy(), nil, nil, nil)
	r.SetAutoBanEnabled(false)
	require.False(t, r.Snapshot().Persistent)
	require.False(t, r.Snapshot().AutoBanEnabled)
	require.ErrorIs(t, r.UpdatePolicy(DefaultPolicyWithMode(ModeObserve)), ErrPersistenceUnavailable)
	require.Equal(t, ModeProtect, r.Policy().Mode)
}

func TestUserAgentCannotBeEnabledAsAnAllowlist(t *testing.T) {
	rule := AccessRule{ListType: ListAllowlist, MatchType: MatchUserAgent, MatchValue: "example*", Status: RuleEnabled}
	require.Error(t, rule.Validate())
	rule.Status = RuleDisabled
	require.NoError(t, rule.Validate())
}

func TestPolicyWriteFailureRestoresPreviousHostSet(t *testing.T) {
	agent := &activationAgent{}
	r := NewRuntime(DefaultPolicy(), nil, agent, nil)
	r.store = failingActivationStore{NewGormStore(newSecurityStoreTestDB(t))}
	d := BanDecision{DecisionID: "previous", SourceIP: "198.51.100.10", CreatedAt: time.Now(), Permanent: true}
	r.bans.Upsert(d, "auto")
	require.NoError(t, r.admit.Ban(d.SourceIP, time.Time{}))
	require.Error(t, r.UpdatePolicy(DefaultPolicyWithMode(ModeApplication)))
	require.Equal(t, []int{0, 1}, agent.writes)
	require.True(t, r.admit.IsBanned(d.SourceIP))
	require.Equal(t, ModeProtect, r.Policy().Mode)
}

func TestTemporaryCIDRExemptionExpiresWithoutAnotherEdit(t *testing.T) {
	clock := &fakeClock{now: time.Now().UTC()}
	agent := &activationAgent{}
	r := NewRuntime(DefaultPolicy(), clock, agent, nil)
	d := BanDecision{DecisionID: "expiry", SourceIP: "198.51.100.10", CreatedAt: clock.now, Permanent: true}
	r.bans.Upsert(d, "auto")
	require.NoError(t, r.admit.Ban(d.SourceIP, time.Time{}))
	until := clock.now.Add(time.Minute)
	r.setAccessRules([]AccessRule{{ListType: ListAllowlist, MatchType: MatchCIDR, MatchValue: "198.51.100.0/24", ExpiresAt: &until, Status: RuleEnabled}})
	require.NoError(t, r.reconcileAgent())
	require.False(t, r.admit.RejectBannedSource(readProps()))
	require.Equal(t, DispositionAllowlisted, riskDisposition(t, r, d.SourceIP))
	clock.now = until
	require.NoError(t, r.reconcileAgent())
	require.True(t, r.admit.RejectBannedSource(readProps()))
	require.Equal(t, []int{0, 1}, agent.writes)
	require.True(t, r.Bans()[0].ApplicationActive)
}

func TestHitFlushDoesNotReviveReleasedBan(t *testing.T) {
	ctx := t.Context()
	base := NewGormStore(newSecurityStoreTestDB(t))
	r, err := NewPersistentRuntime(ctx, base, nil, NewUnsupportedFirewallClient(), nil)
	require.NoError(t, err)
	defer r.Close(ctx)
	p := unsupportedBanPolicy()
	p.Mode = ModeApplication
	require.NoError(t, r.UpdatePolicy(p))
	require.NoError(t, r.Record(Event{Transport: "TCP", SourceIP: "198.51.100.10", Reason: ReasonUnknownMethod}))
	require.True(t, r.admit.RejectBannedSource(readProps()))
	require.NoError(t, r.Unban(r.Bans()[0].Decision.DecisionID, "operator"))
	require.NoError(t, r.reconcileAgent())
	rows, err := base.RecentBans(ctx, 10, time.Now())
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, BanUnbanned, rows[0].Status)
	require.EqualValues(t, 1, rows[0].BlockedCountAfterBan)
}
