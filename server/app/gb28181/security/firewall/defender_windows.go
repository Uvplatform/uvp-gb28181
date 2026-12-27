//go:build windows

package firewall

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Microsoft/go-winio"
	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
	"uvplatform.com/uvp-gb28181/app/gb28181/security"
)

// Only two inbound rules owned by this service may be changed. Windows has no
// rule TTL; keep the deadlines and remove expired addresses even if UVP exits.
const defenderGroup = "UVP GB28181 SIP Guard"

type DefenderBackend struct {
	mu      sync.Mutex
	port    uint16
	entries map[string]time.Time
}

func (b *DefenderBackend) Add(ip string, until time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	next := maps.Clone(b.entries)
	if next == nil {
		next = make(map[string]time.Time)
	}
	next[ip] = until
	return b.commit(next, b.port)
}

func (b *DefenderBackend) Remove(ip string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	next := maps.Clone(b.entries)
	delete(next, ip)
	return b.commit(next, b.port)
}

func (b *DefenderBackend) Replace(next map[string]time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.commit(next, b.port)
}

func (b *DefenderBackend) SetSIPPort(_ context.Context, port uint16) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.port == port {
		return nil
	}
	return b.commit(b.entries, port)
}

func (b *DefenderBackend) Expire(now time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	next := maps.Clone(b.entries)
	maps.DeleteFunc(next, func(_ string, until time.Time) bool { return !until.IsZero() && !now.Before(until) })
	if len(next) == len(b.entries) {
		return nil
	}
	return b.commit(next, b.port)
}

func (b *DefenderBackend) commit(next map[string]time.Time, port uint16) error {
	if len(next) > 0 && port == 0 {
		return errors.New("尚未设置 SIP 端口")
	}
	for ip := range next {
		if _, err := security.FirewallPrefix(ip); err != nil {
			return err
		}
	}
	err := withDefender(func(policy, rules *ole.IDispatch) error {
		if len(next) > 0 {
			if err := checkProfiles(policy); err != nil {
				return err
			}
		}
		if err := syncDefenderRules(rules, next, port, true); err != nil {
			return errors.Join(err, syncDefenderRules(rules, b.entries, b.port, true))
		}
		return nil
	})
	if err == nil {
		b.entries = next
		b.port = port
	}
	return err
}

func (b *DefenderBackend) List() ([]string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	err := withDefender(func(policy, rules *ole.IDispatch) error {
		if err := checkProfiles(policy); err != nil {
			return err
		}
		return syncDefenderRules(rules, b.entries, b.port, false)
	})
	if err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(b.entries)), nil
}

func withDefender(fn func(*ole.IDispatch, *ole.IDispatch) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		var hr *ole.OleError
		if !errors.As(err, &hr) || hr.Code() != 1 {
			return err
		}
	}
	defer ole.CoUninitialize()
	policy, err := dispatch("HNetCfg.FwPolicy2")
	if err != nil {
		return err
	}
	defer policy.Release()
	rules, err := oleutil.GetProperty(policy, "Rules")
	if err != nil {
		return err
	}
	defer rules.Clear()
	return fn(policy, rules.ToIDispatch())
}

func dispatch(name string) (*ole.IDispatch, error) {
	obj, err := oleutil.CreateObject(name)
	if err != nil {
		return nil, err
	}
	defer obj.Release()
	return obj.QueryInterface(ole.IID_IDispatch)
}

func readProperty(obj *ole.IDispatch, name string, args ...any) (any, error) {
	v, err := oleutil.GetProperty(obj, name, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	defer v.Clear()
	return v.Value(), nil
}

func checkProfiles(policy *ole.IDispatch) error {
	active, err := readProperty(policy, "CurrentProfileTypes")
	if err != nil {
		return err
	}
	profiles, ok := active.(int32)
	if !ok || profiles&7 == 0 {
		return errors.New("无法确定 Windows 防火墙活动配置文件")
	}
	for _, id := range []int32{1, 2, 4} {
		if profiles&id == 0 {
			continue
		}
		enabled, err := readProperty(policy, "FirewallEnabled", id)
		if err != nil {
			return err
		}
		if enabled != true {
			return errors.New("当前网络未启用 Windows Defender 防火墙")
		}
	}
	state, err := readProperty(policy, "LocalPolicyModifyState")
	if err != nil {
		return err
	}
	if state != int32(0) {
		return errors.New("Windows 组策略或网络配置限制本地防火墙规则")
	}
	return nil
}

func syncDefenderRules(rules *ole.IDispatch, entries map[string]time.Time, port uint16, write bool) error {
	for _, proto := range []struct {
		suffix string
		number int32
	}{{"UDP", 17}, {"TCP", 6}} {
		name := defenderGroup + " " + proto.suffix
		if err := syncDefenderRule(rules, name, proto.number, entries, port, write); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func syncDefenderRule(rules *ole.IDispatch, name string, protocol int32, entries map[string]time.Time, port uint16, write bool) error {
	item, err := oleutil.CallMethod(rules, "Item", name)
	if err != nil {
		var hr *ole.OleError
		// IDispatch can wrap HRESULT_FROM_WIN32(ERROR_FILE_NOT_FOUND) in
		// DISP_E_EXCEPTION. go-ole renders EXCEPINFO.scode as a hex suffix.
		if !errors.As(err, &hr) {
			return err
		}
		if uint32(hr.Code()) != 0x80070002 && !(uint32(hr.Code()) == 0x80020009 && hr.SubError() != nil && strings.HasSuffix(hr.SubError().Error(), ": 0x80070002")) {
			return fmt.Errorf("Rules.Item HRESULT %#x (%v): %w", hr.Code(), hr.SubError(), err)
		}
		if len(entries) == 0 {
			return nil
		}
		if !write {
			return errors.New("缺少入站规则")
		}
	} else {
		defer item.Clear()
		rule := item.ToIDispatch()
		group, err := readProperty(rule, "Grouping")
		if err != nil {
			return err
		}
		if group != defenderGroup {
			return errors.New("存在其他程序的同名防火墙规则")
		}
		if len(entries) > 0 && matchesRule(rule, protocol, port, entries) {
			return nil
		}
		if !write {
			return errors.New("防火墙入站规则与平台不一致")
		}
		if len(entries) == 0 {
			_, err = oleutil.CallMethod(rules, "Remove", name)
			return err
		}
		// Update in place; never expose a rule with wildcard remote addresses.
		if _, err = oleutil.PutProperty(rule, "RemoteAddresses", strings.Join(slices.Sorted(maps.Keys(entries)), ",")); err != nil {
			return err
		}
		if _, err = oleutil.PutProperty(rule, "LocalPorts", strconv.Itoa(int(port))); err != nil {
			return err
		}
		if !matchesRule(rule, protocol, port, entries) {
			return errors.New("无法确认规则范围")
		}
		return nil
	}
	rule, err := dispatch("HNetCfg.FWRule")
	if err != nil {
		return err
	}
	defer rule.Release()
	for _, prop := range []struct {
		name  string
		value any
	}{
		{"Name", name}, {"Grouping", defenderGroup}, {"Protocol", protocol}, {"LocalPorts", strconv.Itoa(int(port))},
		{"RemoteAddresses", strings.Join(slices.Sorted(maps.Keys(entries)), ",")}, {"Direction", int32(1)},
		{"Action", int32(0)}, {"Profiles", int32(0x7fffffff)}, {"Enabled", true},
	} {
		if _, err := oleutil.PutProperty(rule, prop.name, prop.value); err != nil {
			return fmt.Errorf("%s: %w", prop.name, err)
		}
	}
	if _, err := oleutil.CallMethod(rules, "Add", rule); err != nil {
		return err
	}
	return syncDefenderRule(rules, name, protocol, entries, port, false)
}

func matchesRule(rule *ole.IDispatch, protocol int32, port uint16, entries map[string]time.Time) bool {
	for key, expected := range map[string]any{"Action": int32(0), "Direction": int32(1), "Enabled": true, "Protocol": protocol,
		"Profiles": int32(0x7fffffff), "LocalPorts": strconv.Itoa(int(port))} {
		value, err := readProperty(rule, key)
		if err != nil || value != expected {
			return false
		}
	}
	addresses, err := readProperty(rule, "RemoteAddresses")
	if err != nil {
		return false
	}
	seen := make(map[string]bool)
	for _, raw := range strings.Split(fmt.Sprint(addresses), ",") {
		address, mask, hasMask := strings.Cut(strings.TrimSpace(raw), "/")
		ip := net.ParseIP(address)
		if ip == nil {
			return false
		}
		value := ip.String()
		if hasMask {
			if maskIP := net.ParseIP(mask); maskIP != nil && maskIP.To4() != nil && ip.To4() != nil {
				ones, bits := net.IPMask(maskIP.To4()).Size()
				if bits != 32 {
					return false
				}
				mask = strconv.Itoa(ones)
			}
			value += "/" + mask
		}
		prefix, err := security.FirewallPrefix(value)
		if err != nil {
			return false
		}
		key := security.FirewallTarget(prefix)
		if _, ok := entries[key]; !ok {
			return false
		}
		seen[key] = true
	}
	return len(seen) == len(entries)
}

func (a *Agent) ServePipe(userSID string, stop <-chan struct{}, ready chan<- struct{}) error {
	sid, err := windows.StringToSid(userSID)
	if err != nil {
		return err
	}
	// No FILE_CREATE_PIPE_INSTANCE for the backend account. go-winio also
	// rejects remote clients and requires an unclaimed pipe on first listen.
	listener, err := winio.ListenPipe(security.FirewallPipe, &winio.PipeConfig{
		SecurityDescriptor: "D:P(A;;GA;;;SY)(A;;0x12009b;;;" + sid.String() + ")",
	})
	if err != nil {
		return err
	}
	defer listener.Close()
	close(ready)
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-stop:
			listener.Close()
		case <-done:
		}
	}()
	var workers sync.WaitGroup
	defer workers.Wait()
	for {
		conn, err := listener.Accept()
		if err != nil {
			select {
			case <-stop:
				return nil
			default:
				return err
			}
		}
		workers.Go(func() { a.handleConn(conn) })
	}
}
