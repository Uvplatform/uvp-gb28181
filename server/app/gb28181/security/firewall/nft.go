package firewall

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"uvplatform.com/uvp-gb28181/app/gb28181/security"
)

type CommandRunner interface {
	Run(context.Context, string, []string, []byte) ([]byte, error)
}

type execCommandRunner struct{}

func (execCommandRunner) Run(ctx context.Context, name string, args []string, input []byte) ([]byte, error) {
	command := exec.CommandContext(ctx, name, args...)
	if len(input) > 0 {
		command.Stdin = strings.NewReader(string(input))
	}
	output, err := command.CombinedOutput()
	if err != nil {
		return output, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(output)))
	}
	return output, nil
}

type NftConfig struct {
	Interface   string
	Destination net.IP
	Port        uint16
	Allowlist   []net.IPNet
}

type NftBackend struct {
	runner CommandRunner
	// cfg 在构造后**只读**（Port 除外：它单独用原子变量存，见 port）。
	// ⛔ 别改成"直接写 b.cfg.Port"：Add/Remove/List 与 SetSIPPort 是并发调用的，
	//   整结构体赋值会与那些只读字段构成数据竞争。
	cfg  NftConfig
	port atomic.Uint32
}

func NewNftBackend(ctx context.Context, runner CommandRunner, cfg NftConfig) (*NftBackend, error) {
	if runner == nil {
		runner = execCommandRunner{}
	}
	if err := validateNftConfig(cfg); err != nil {
		return nil, err
	}
	b := &NftBackend{runner: runner, cfg: cfg}
	b.port.Store(uint32(cfg.Port))
	if err := b.ensure(ctx); err != nil {
		return nil, err
	}
	return b, nil
}

// Port 返回当前规则表匹配的 SIP 端口。
func (b *NftBackend) Port() uint16 { return uint16(b.port.Load()) }

func DetectNftConfig(ctx context.Context, runner CommandRunner, port uint16, allowlist []net.IPNet) (NftConfig, error) {
	if runner == nil {
		runner = execCommandRunner{}
	}
	output, err := runner.Run(ctx, "ip", []string{"-j", "route", "get", "1.1.1.1"}, nil)
	if err != nil {
		return NftConfig{}, fmt.Errorf("detect default route: %w", err)
	}
	var routes []struct {
		Dev     string `json:"dev"`
		Prefsrc string `json:"prefsrc"`
	}
	if err := json.Unmarshal(output, &routes); err != nil || len(routes) == 0 {
		return NftConfig{}, errors.New("default route response is invalid")
	}
	destination := net.ParseIP(routes[0].Prefsrc)
	if destination == nil {
		return NftConfig{}, errors.New("default route has no local destination")
	}
	return NftConfig{Interface: routes[0].Dev, Destination: destination, Port: port, Allowlist: allowlist}, nil
}

func (b *NftBackend) ensure(ctx context.Context) error {
	_, err := b.runner.Run(ctx, "nft", []string{"-j", "list", "table", "inet", "uvp_sip_guard"}, nil)
	script := b.tableScript()
	if err == nil {
		script = "delete table inet uvp_sip_guard\n" + script
	}
	_, err = b.runner.Run(ctx, "nft", []string{"-f", "-"}, []byte(script))
	if err != nil {
		return fmt.Errorf("create uvp_sip_guard table: %w", err)
	}
	return nil
}

// SetSIPPort 用新端口重建规则表（平台下发的端口变了才会被调用）。
//
// ⛔ 重建 = delete table + add table ⇒ 集合里的封禁 IP 会被一起清空，
//
//	调用方（Agent.SetSIPPort）负责随后把已跟踪规则补回去。
//
// ⛔ 失败要回滚端口值，否则后续 ban 会往"没建成的新表"里写，静默落空。
func (b *NftBackend) SetSIPPort(ctx context.Context, port uint16) error {
	if port == 0 || port == b.Port() {
		return nil
	}
	next := b.cfg
	next.Port = port
	if err := validateNftConfig(next); err != nil {
		return err
	}
	previous := b.port.Swap(uint32(port))
	if err := b.ensure(ctx); err != nil {
		b.port.Store(previous)
		return err
	}
	return nil
}

func (b *NftBackend) Add(sourceIP string, expiresAt time.Time) error {
	ip, err := security.FirewallPrefix(sourceIP)
	if err != nil {
		return err
	}
	if overlapsProtected(ip, b.cfg.Allowlist) {
		return ErrAllowlisted
	}
	if expiresAt.IsZero() {
		return b.addElement(ip, "")
	}
	remaining := time.Until(expiresAt)
	if remaining <= 0 {
		return errors.New("firewall rule already expired")
	}
	return b.addElement(ip, fmt.Sprintf(" timeout %ds", max(1, int(remaining/time.Second))))
}

func (b *NftBackend) addElement(ip netip.Prefix, timeout string) error {
	set, err := b.sourceSet(ip)
	if err != nil {
		return err
	}
	existing, err := b.List()
	if err != nil {
		return err
	}
	input := fmt.Sprintf("add element inet uvp_sip_guard %s { %s%s }\n", set, security.FirewallTarget(ip), timeout)
	for _, current := range existing {
		if current == security.FirewallTarget(ip) {
			input = fmt.Sprintf("delete element inet uvp_sip_guard %s { %s }\nadd element inet uvp_sip_guard %s { %s%s }\n", set, security.FirewallTarget(ip), set, security.FirewallTarget(ip), timeout)
			break
		}
	}
	if _, err := b.runner.Run(context.Background(), "nft", []string{"-f", "-"}, []byte(input)); err != nil {
		return err
	}
	return nil
}

func (b *NftBackend) Remove(sourceIP string) error {
	ip, err := security.FirewallPrefix(sourceIP)
	if err != nil {
		return err
	}
	set, err := b.sourceSet(ip)
	if err != nil {
		return err
	}
	input := fmt.Sprintf("delete element inet uvp_sip_guard %s { %s }\n", set, security.FirewallTarget(ip))
	if _, err := b.runner.Run(context.Background(), "nft", []string{"-f", "-"}, []byte(input)); err != nil {
		// nft reports a missing element as an error; removal is intentionally idempotent.
		if strings.Contains(strings.ToLower(err.Error()), "no such file") || strings.Contains(strings.ToLower(err.Error()), "not found") {
			return nil
		}
		return err
	}
	return nil
}

func (b *NftBackend) List() ([]string, error) {
	values, _, err := b.readSet()
	return values, err
}
func (b *NftBackend) readSet() ([]string, bool, error) {
	set := "blocked_v4"
	if b.cfg.Destination.To4() == nil {
		set = "blocked_v6"
	}
	output, err := b.runner.Run(context.Background(), "nft", []string{"-j", "list", "set", "inet", "uvp_sip_guard", set}, nil)
	if err != nil {
		return nil, false, err
	}
	var document interface{}
	if err := json.Unmarshal(output, &document); err != nil {
		return nil, false, err
	}
	values := make([]string, 0)
	collectNftValues(document, &values)
	return values, bytes.Contains(output, []byte(`"expires"`)), nil
}

// CheckRules verifies the chain as well as its sets, including when no sources are blocked.
func (b *NftBackend) CheckRules(ctx context.Context) error {
	output, err := b.runner.Run(ctx, "nft", []string{"-n", "list", "chain", "inet", "uvp_sip_guard", "guard_prerouting"}, nil)
	if err != nil {
		return err
	}
	chain := string(output)
	if !strings.Contains(chain, "type filter hook prerouting priority ") {
		return errors.New("SIP firewall prerouting hook is missing")
	}
	for _, prefix := range b.rulePrefixes() {
		found := false
		for _, line := range strings.Split(chain, "\n") {
			rule := strings.TrimSpace(line)
			if strings.HasPrefix(rule, prefix+" counter ") && strings.HasSuffix(rule, " drop") {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("SIP firewall rule missing for port %d", b.Port())
		}
	}
	return nil
}

func (b *NftBackend) AddressBits() int {
	if b.cfg.Destination.To4() != nil {
		return 32
	}
	return 128
}

func (b *NftBackend) sourceSet(ip netip.Prefix) (string, error) {
	if ip.Addr().BitLen() != b.AddressBits() {
		return "", errors.New("source address family does not match configured destination")
	}
	if ip.Addr().Is4() {
		return "blocked_v4", nil
	}
	return "blocked_v6", nil
}

// Update the scoped set in one nft transaction. Individual removals followed
// by additions would briefly expose an entire subnet when an exemption changes.
func (b *NftBackend) Replace(next map[string]time.Time) error {
	set := "blocked_v4"
	if b.AddressBits() == 128 {
		set = "blocked_v6"
	}
	elements := make([]string, 0, len(next))
	for value, until := range next {
		p, err := security.FirewallPrefix(value)
		if err != nil {
			return err
		}
		if _, err = b.sourceSet(p); err != nil {
			return err
		}
		if overlapsProtected(p, b.cfg.Allowlist) {
			return ErrAllowlisted
		}
		elem := security.FirewallTarget(p)
		if !until.IsZero() {
			remaining := time.Until(until)
			if remaining <= 0 {
				continue
			}
			elem += fmt.Sprintf(" timeout %ds", max(1, int(remaining/time.Second)))
		}
		elements = append(elements, elem)
	}
	// Permanent sets are the common case. Read back the exact network
	// membership to repair external changes without rewriting stable rules.
	sort.Strings(elements)
	if current, expiring, err := b.readSet(); err == nil && !expiring && len(current) == len(elements) {
		sort.Strings(current)
		if slices.Equal(current, elements) {
			return nil
		}
	}
	script := "flush set inet uvp_sip_guard " + set + "\n"
	if len(elements) > 0 {
		script += "add element inet uvp_sip_guard " + set + " { " + strings.Join(elements, ", ") + " }\n"
	}
	_, err := b.runner.Run(context.Background(), "nft", []string{"-f", "-"}, []byte(script))
	return err
}

func (b *NftBackend) tableScript() string {
	family := "ipv4_addr"
	blocked := "blocked_v4"
	if b.cfg.Destination.To4() == nil {
		family = "ipv6_addr"
		blocked = "blocked_v6"
	}
	var builder strings.Builder
	fmt.Fprintf(&builder, "add table inet uvp_sip_guard\nadd set inet uvp_sip_guard %s { type %s; flags interval,timeout; }\n", blocked, family)
	fmt.Fprintf(&builder, "add chain inet uvp_sip_guard guard_prerouting { type filter hook prerouting priority raw; policy accept; }\n")
	for _, prefix := range b.rulePrefixes() {
		fmt.Fprintf(&builder, "add rule inet uvp_sip_guard guard_prerouting %s counter drop\n", prefix)
	}
	return builder.String()
}

func (b *NftBackend) rulePrefixes() [2]string {
	protocol, blocked := "ip", "blocked_v4"
	if b.cfg.Destination.To4() == nil {
		protocol, blocked = "ip6", "blocked_v6"
	}
	base := fmt.Sprintf("iifname %q %s daddr %s %s saddr @%s", b.cfg.Interface, protocol, b.cfg.Destination, protocol, blocked)
	port := b.Port()
	return [2]string{fmt.Sprintf("%s udp dport %d", base, port), fmt.Sprintf("%s tcp dport %d", base, port)}
}

func validateNftConfig(cfg NftConfig) error {
	if cfg.Interface == "" || strings.ContainsAny(cfg.Interface, " \t\n\"'") {
		return errors.New("invalid firewall interface")
	}
	if cfg.Destination == nil || cfg.Destination.IsUnspecified() || cfg.Destination.IsMulticast() {
		return errors.New("invalid firewall destination")
	}
	if cfg.Port == 0 {
		return errors.New("invalid firewall port")
	}
	return nil
}

func collectNftValues(value any, values *[]string) {
	switch current := value.(type) {
	case map[string]any:
		if prefix, ok := current["prefix"].(map[string]any); ok {
			if p, err := security.FirewallPrefix(fmt.Sprintf("%v/%v", prefix["addr"], prefix["len"])); err == nil {
				*values = append(*values, security.FirewallTarget(p))
			}
			return
		}
		for _, key := range []string{"nftables", "set", "elem", "val"} {
			if child, ok := current[key]; ok {
				collectNftValues(child, values)
			}
		}
	case []any:
		for _, child := range current {
			collectNftValues(child, values)
		}
	case string:
		if p, err := security.FirewallPrefix(current); err == nil {
			*values = append(*values, security.FirewallTarget(p))
		}
	}
}
