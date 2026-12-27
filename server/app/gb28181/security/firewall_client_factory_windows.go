//go:build windows

package security

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const FirewallServiceName = "UVPSIPFirewall"
const FirewallPipe = `\\.\pipe\UVPSIPFirewall`

// Share the JSON contract and timeouts with Linux, never accept a remote pipe.
type windowsFirewallClient struct{ *UnixFirewallClient }

func NewFirewallAgentClient(_ string, timeout time.Duration) FirewallAgentClient {
	client := NewUnixFirewallClient(FirewallPipe, timeout)
	client.dial = dialFirewallService
	return &windowsFirewallClient{client}
}

func firewallServicePID() (uint32, error) {
	manager, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return 0, err
	}
	defer windows.CloseServiceHandle(manager)
	name, err := windows.UTF16PtrFromString(FirewallServiceName)
	if err != nil {
		return 0, err
	}
	handle, err := windows.OpenService(manager, name, windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return 0, ErrFirewallUnsupported
	}
	if err != nil {
		return 0, err
	}
	service := mgr.Service{Handle: handle}
	defer service.Close()
	status, err := service.Query()
	if err != nil {
		return 0, err
	}
	if status.State != svc.Running || status.ProcessId == 0 {
		return 0, ErrFirewallUnsupported
	}
	return status.ProcessId, nil
}

func (*windowsFirewallClient) Capability() AgentCapabilityState {
	if _, err := firewallServicePID(); errors.Is(err, ErrFirewallUnsupported) {
		return AgentCapabilityUnsupported
	}
	return AgentCapabilitySupported
}

func dialFirewallService(ctx context.Context) (net.Conn, error) {
	pid, err := firewallServicePID()
	if err != nil {
		return nil, err
	}
	conn, err := winio.DialPipeAccess(ctx, FirewallPipe, windows.GENERIC_READ|windows.FILE_WRITE_DATA)
	if err != nil {
		return nil, err
	}
	var peer uint32
	file, ok := conn.(interface{ Fd() uintptr })
	if !ok || windows.GetNamedPipeServerProcessId(windows.Handle(file.Fd()), &peer) != nil || peer != pid {
		conn.Close()
		return nil, errors.New("Windows 防火墙代理服务身份校验失败")
	}
	return conn, nil
}
