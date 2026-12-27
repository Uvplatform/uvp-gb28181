package security

import (
	"fmt"
	"os"
	"time"
)

// SocketPresenceClient 每次探测代理，允许部署后无需重启 UVP 就能恢复联动。
// 缺少 socket 时既有策略保留应用层防护；从观察或仅应用层切换到主机联动
// 必须先成功同步规则。存在但不可连接时保留具体通信错误。
type SocketPresenceClient struct {
	base   FirewallAgentClient
	socket string
	stat   func(string) (os.FileInfo, error)
}

// NewSocketPresenceClient 包一层 socket 存在性探测。socket 为空或 base 为空时
// 退化成 unsupported 客户端，避免调用方拿到 nil 恐慌。
func NewSocketPresenceClient(base FirewallAgentClient, socketPath string) *SocketPresenceClient {
	return &SocketPresenceClient{base: base, socket: socketPath, stat: os.Stat}
}

func (c *SocketPresenceClient) present() bool {
	if c.base == nil || c.socket == "" {
		return false
	}
	info, err := c.stat(c.socket)
	return err == nil && !info.IsDir()
}

// absentError 必须 %w 包住 ErrFirewallUnsupported：runtime 用 errors.Is 判定
// 「代理不支持」并据此把封禁标成 unsupported，而不是标成同步失败。
func (c *SocketPresenceClient) absentError() error {
	return fmt.Errorf("%w: firewall agent socket %q is absent", ErrFirewallUnsupported, c.socket)
}

// AbsentReason 是给前端看的一句话（会被拼在"应用层拦截仍生效"前面）。
const AbsentReason = "主机防火墙代理未运行（未部署或以非 root 启动）"

func (c *SocketPresenceClient) Capability() AgentCapabilityState {
	if !c.present() {
		return AgentCapabilityUnsupported
	}
	if provider, ok := c.base.(FirewallAgentCapabilityProvider); ok {
		return provider.Capability()
	}
	return AgentCapabilityUnknown
}

func (c *SocketPresenceClient) Ban(decision BanDecision) error {
	if !c.present() {
		return c.absentError()
	}
	return c.base.Ban(decision)
}

func (c *SocketPresenceClient) Unban(sourceIP string) error {
	if !c.present() {
		return c.absentError()
	}
	return c.base.Unban(sourceIP)
}

func (c *SocketPresenceClient) Reconcile(decisions []BanDecision) error {
	if !c.present() {
		return c.absentError()
	}
	if reconciler, ok := c.base.(ReconcileCapable); ok {
		return reconciler.Reconcile(decisions)
	}
	// 底层不支持整表下发时退回逐条封禁（与 runtime 自己的兜底一致）。
	for _, decision := range decisions {
		if err := c.base.Ban(decision); err != nil {
			return err
		}
	}
	return nil
}

func (c *SocketPresenceClient) Status() AgentStatus {
	if !c.present() {
		return AgentStatus{
			Connected:  false,
			Capability: AgentCapabilityUnsupported,
			LastError:  AbsentReason,
			CheckedAt:  time.Now(),
		}
	}
	return c.base.Status()
}

var _ FirewallAgentClient = (*SocketPresenceClient)(nil)
var _ FirewallAgentCapabilityProvider = (*SocketPresenceClient)(nil)
var _ ReconcileCapable = (*SocketPresenceClient)(nil)

// ReconcileCapable 固定住 runtime.reconcileAgent 依赖的「整表下发」能力，
// 避免以后有人给这层包装漏掉 Reconcile（漏了会退化成逐条 Ban，语义不同）。
type ReconcileCapable interface {
	Reconcile([]BanDecision) error
}
