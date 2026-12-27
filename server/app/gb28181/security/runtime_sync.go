package security

import (
	"context"
	"errors"
	"time"
)

// The enforcement mutex orders writes, retries, and manual releases. Store the
// latest absolute counters per decision so retrying a flush cannot double count.
func (r *Runtime) queueBan(item FirewallBan) {
	if r.store == nil {
		return
	}
	if r.pending == nil {
		r.pending = make(map[string]FirewallBan)
	}
	r.pending[item.Decision.DecisionID] = item
}

func (r *Runtime) persistBan(item FirewallBan) error {
	if r.store == nil {
		return nil
	}
	r.queueBan(item)
	return r.writePending(context.Background(), item)
}

func (r *Runtime) writePending(ctx context.Context, item FirewallBan) error {
	if err := r.store.SaveBan(ctx, item); err != nil {
		r.persistFailed.Store(true)
		return err
	}
	delete(r.pending, item.Decision.DecisionID)
	if len(r.pending) == 0 {
		r.persistFailed.Store(false)
	}
	return nil
}

func (r *Runtime) flushPending(ctx context.Context) error {
	for _, item := range r.pending {
		if err := r.writePending(ctx, item); err != nil {
			return err
		}
	}
	return nil
}

// Keep the ban decision for audit and reactivation. A successful empty
// reconciliation confirms removal of the host rule, not a manual unban.
func (r *Runtime) updateFirewallLedger(active []FirewallBan, plan hostPlan, unsupported bool, syncErr error) {
	r.mu.Lock()
	for i := range r.accessRules {
		rule := &r.accessRules[i]
		if rule.EnforcementLayer() != EnforcementHostFirewall {
			continue
		}
		state := plan.manual[rule.ID]
		switch {
		case syncErr != nil && (state != "" || rule.Status == RuleDisabled || rule.FirewallState != ""):
			state = AgentStateFailed
		case state == "":
			state = AgentStateInactive
		case unsupported:
			state = AgentStateUnsupported
		}
		rule.FirewallState = state
	}
	r.mu.Unlock()
	desired := plan.automatic
	targets := make(map[string]bool, len(desired))
	for _, d := range desired {
		targets[d.SourceIP] = true
	}
	now := r.clock.Now()
	for _, item := range active {
		if item.Status != BanActive && item.Status != BanAgentFailed {
			continue
		}
		ip := item.Decision.SourceIP
		switch {
		case unsupported:
			if _, changed := normalizeUnsupportedBan(item); !changed {
				continue
			}
			r.bans.MarkUnsupported(ip)
		case syncErr != nil:
			if !targets[ip] && item.AgentState != AgentStateApplied && item.AgentState != AgentStateFailed {
				continue
			}
			if item.AgentState == AgentStateFailed && item.LastError == syncErr.Error() {
				continue
			}
			r.bans.MarkAgentFailed(ip, syncErr.Error())
		case targets[ip]:
			if item.AgentState == AgentStateApplied {
				continue
			}
			r.bans.MarkApplied(ip, now)
		default:
			if item.AgentState == AgentStateInactive {
				continue
			}
			r.bans.markInactive(ip)
		}
		current, _ := r.bans.Get(ip, now)
		r.queueBan(current)
	}
}

func (s *BanStore) markInactive(ip string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[ip]
	if !ok {
		return
	}
	item.Status = BanActive
	item.AgentState = AgentStateInactive
	item.LastError = ""
	item.FirewallAppliedAt = time.Time{}
	s.items[ip] = item
}

func (r *Runtime) reconcileLocked() error {
	ctx := context.Background()
	// Retry storage even on application-only hosts and while the agent is down.
	if err := r.flushPending(ctx); err != nil {
		return err
	}
	now := r.clock.Now()
	active := r.bans.List(now)
	plan := r.hostPlan(r.Policy(), active, now)
	desired := plan.targets
	unsupported := isFirewallUnsupported(r.agent)
	var err error
	if !unsupported {
		if agent, ok := r.agent.(ReconcileCapable); ok {
			err = agent.Reconcile(desired)
		} else if r.agent != nil {
			for _, d := range desired {
				if err = r.agent.Ban(d); err != nil {
					break
				}
			}
		} else {
			err = errors.New("agent unavailable")
		}
	}
	status := agentStatus(r.agent)
	if err == nil && !unsupported && len(desired) > 0 && !status.Connected && status.LastError != "" {
		err = errors.New(status.LastError)
	}
	r.updateFirewallLedger(active, plan, unsupported, err)
	if err != nil {
		status.LastError = err.Error()
	}
	r.mu.Lock()
	r.agentHealth = status
	r.mu.Unlock()
	return errors.Join(err, r.flushPending(ctx))
}

func (r *Runtime) RevokeEndpoint(deviceID string) {
	// Retain the historical address for shared-egress protection only.
	r.scorer.mu.Lock()
	defer r.scorer.mu.Unlock()
	if endpoint, ok := r.scorer.endpoints[deviceID]; ok {
		endpoint.ExpiresAt = r.clock.Now()
		r.scorer.endpoints[deviceID] = endpoint
	}
}

func (r *Runtime) autoBanEnabled() bool {
	r.scorer.mu.Lock()
	defer r.scorer.mu.Unlock()
	return !r.scorer.autoBanDisabled
}
