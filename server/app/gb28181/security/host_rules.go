package security

import (
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"time"

	"go4.org/netipx"
)

// FirewallPrefix is only for firewall targets. SIP source validation must
// continue to accept individual addresses exclusively.
func FirewallPrefix(raw string) (netip.Prefix, error) {
	raw = strings.TrimSpace(raw)
	if ip, err := netip.ParseAddr(raw); err == nil && ip.Zone() == "" {
		ip = ip.Unmap()
		if ip.IsUnspecified() || ip.IsMulticast() {
			return netip.Prefix{}, ErrInvalidAddress
		}
		return netip.PrefixFrom(ip, ip.BitLen()), nil
	}
	p, err := netip.ParsePrefix(raw)
	if err != nil || p.Addr().Is4In6() {
		return netip.Prefix{}, ErrInvalidAddress
	}
	p = p.Masked()
	if p.IsSingleIP() && (p.Addr().IsUnspecified() || p.Addr().IsMulticast()) {
		return netip.Prefix{}, ErrInvalidAddress
	}
	return p, nil
}

func FirewallTarget(p netip.Prefix) string {
	if p.IsSingleIP() {
		return p.Addr().String()
	}
	return p.Masked().String()
}

type hostPlan struct {
	targets   []BanDecision
	automatic []BanDecision
	manual    map[uint64]string
}

func (r *Runtime) hostPlan(policy Policy, active []FirewallBan, now time.Time) hostPlan {
	plan := hostPlan{manual: make(map[uint64]string)}
	if policy.Mode != ModeProtect && policy.Mode != ModeStrict {
		return plan
	}
	for _, d := range enforcementDecisions(policy, active, now) {
		if !r.matcher.IsTrustedSource(d.SourceIP, "", now) {
			plan.automatic = append(plan.automatic, d)
		}
	}
	plan.targets = plan.automatic
	var rules []AccessRule
	var allowed netipx.IPSetBuilder
	for _, rule := range r.accessRules {
		if rule.Status != RuleEnabled || rule.ExpiresAt != nil && !now.Before(*rule.ExpiresAt) || rule.MatchType == MatchUserAgent {
			continue
		}
		if rule.ListType == ListAllowlist {
			if p, err := FirewallPrefix(rule.MatchValue); err == nil {
				allowed.AddPrefix(p)
			}
		} else if rule.ListType == ListBlacklist {
			rules = append(rules, rule)
		}
	}
	if len(rules) == 0 {
		return plan
	}
	for _, network := range policy.Allowlist {
		if p, err := netip.ParsePrefix(network.String()); err == nil {
			allowed.AddPrefix(p)
		}
	}
	// The privileged service may have additional exemptions and only one bound address family.
	status := agentStatus(r.agent)
	for _, cidr := range status.ProtectedNetworks {
		if p, err := netip.ParsePrefix(cidr); err == nil {
			allowed.AddPrefix(p)
		}
	}
	exemptions, _ := allowed.IPSet()
	for _, rule := range rules {
		p, err := FirewallPrefix(rule.MatchValue)
		if err != nil || status.AddressBits != 0 && p.Addr().BitLen() != status.AddressBits {
			plan.manual[rule.ID] = AgentStateFailed
			continue
		}
		if exemptions.ContainsPrefix(p) {
			plan.manual[rule.ID] = "exempt"
			continue
		}
		plan.manual[rule.ID] = AgentStateApplied
		if exemptions.OverlapsPrefix(p) {
			plan.manual[rule.ID] = "partial"
		}
		d := BanDecision{DecisionID: "manual:" + strconv.FormatUint(rule.ID, 10), CreatedAt: rule.CreatedAt, Permanent: rule.ExpiresAt == nil, PolicyMode: policy.Mode, RiskScope: ScopeSource}
		if !d.Permanent {
			d.CreatedAt = now
			d.TTL = rule.ExpiresAt.Sub(now)
		}
		for _, part := range subtractPrefixes(p, exemptions) {
			d.SourceIP = FirewallTarget(part)
			plan.targets = append(plan.targets, d)
		}
	}
	plan.targets = disjointTargets(plan.targets)
	return plan
}

func subtractPrefixes(p netip.Prefix, exclude *netipx.IPSet) []netip.Prefix {
	if !exclude.OverlapsPrefix(p) {
		return []netip.Prefix{p}
	}
	var b netipx.IPSetBuilder
	b.AddPrefix(p)
	b.RemoveSet(exclude)
	set, _ := b.IPSet()
	return set.Prefixes()
}

// Publish each address once. Longer-lived coverage wins. CIDRs are split
// only at overlaps, never expanded into individual hosts.
func disjointTargets(decisions []BanDecision) []BanDecision {
	type entry struct {
		prefix netip.Prefix
		d      BanDecision
	}
	entries := make([]entry, 0, len(decisions))
	for _, d := range decisions {
		if p, err := FirewallPrefix(d.SourceIP); err == nil {
			entries = append(entries, entry{p, d})
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.d.Permanent != b.d.Permanent {
			return a.d.Permanent
		}
		if !a.d.ExpiresAt().Equal(b.d.ExpiresAt()) {
			return a.d.ExpiresAt().After(b.d.ExpiresAt())
		}
		return a.prefix.Bits() < b.prefix.Bits()
	})
	var covered netipx.IPSetBuilder
	var ranges *netipx.IPSet
	singles := make(map[netip.Addr]bool)
	result := make([]BanDecision, 0, len(entries))
	for _, e := range entries {
		if e.prefix.IsSingleIP() {
			ip := e.prefix.Addr()
			if singles[ip] || ranges != nil && ranges.Contains(ip) {
				continue
			}
			singles[ip] = true
			covered.Add(ip)
			result = append(result, e.d)
			continue
		}
		ranges, _ = covered.IPSet()
		for _, part := range subtractPrefixes(e.prefix, ranges) {
			e.d.SourceIP = FirewallTarget(part)
			result = append(result, e.d)
		}
		covered.AddPrefix(e.prefix)
		ranges, _ = covered.IPSet()
	}
	return result
}

func (r *Runtime) hasManualTarget(ip string) bool {
	for _, rule := range r.accessRules {
		if rule.EnforcementLayer() == EnforcementHostFirewall && rule.Matches(ip, "", r.clock.Now()) {
			return true
		}
	}
	return false
}
