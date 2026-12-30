package gb28181

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	gbconfig "uvplatform.com/uvp-gb28181/app/gb28181/config"
	"uvplatform.com/uvp-gb28181/app/gb28181/zlm/node"
	"uvplatform.com/uvp-gb28181/app/gb28181/zlm/service"
)

func windowsStandaloneRoot() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	return os.Getenv("UVP_STANDALONE_ROOT")
}

func localZLMHost(host string) bool {
	return strings.EqualFold(host, "localhost") || net.ParseIP(strings.Trim(host, "[]")).IsLoopback()
}

func matchesBuiltinZLM(cfg gbconfig.ZLMConfig, n *node.Node) bool {
	return localZLMHost(cfg.Host) && localZLMHost(n.Host) &&
		cfg.MediaServerID != "" && cfg.MediaServerID == n.MediaServerUUID &&
		cfg.Secret != "" && cfg.Secret == n.APISecret && cfg.HTTPPort > 0 && cfg.HTTPPort <= 65535
}

func readBuiltinZLM(ctx context.Context, n *node.Node, read zlmConfigReader) (node.ServerConfig, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	raw, err := read(probeCtx, n)
	if err != nil {
		return node.ServerConfig{}, errors.New("内置 ZLM 配置读取失败，请检查端口、密钥和 logs/zlm.log")
	}
	actual := node.ParseServerConfig(raw)
	if raw["general.mediaServerId"] != n.MediaServerUUID || actual.HTTPPort != n.APIPort {
		return node.ServerConfig{}, errors.New("内置 ZLM 身份或 HTTP 端口不匹配")
	}
	return actual, nil
}

// Only reconcile the package's own loopback endpoint, before startup probes
// or hook handlers can see the old address. Never replace a node's credentials.
func reconcileBuiltinZLM(ctx context.Context, reg *node.Registry, cfg gbconfig.ZLMConfig, read zlmConfigReader) error {
	n, ok := reg.GetByUUID(cfg.MediaServerID)
	if !ok || !matchesBuiltinZLM(cfg, n) || n.RecoveryRequired {
		return nil
	}
	candidate := *n
	candidate.APIPort = cfg.HTTPPort
	actual, err := readBuiltinZLM(ctx, &candidate, read)
	if err != nil {
		return err
	}
	if actual.RTPProxyPort > 0 && actual.RTPProxyPort <= 65535 {
		candidate.RTPProxyPort = actual.RTPProxyPort
	}
	if actual.RTPPortRangeStart > 0 {
		candidate.RTPPortStart, candidate.RTPPortEnd = actual.RTPPortRangeStart, actual.RTPPortRangeEnd
	}
	if candidate.APIPort == n.APIPort && candidate.RTPProxyPort == n.RTPProxyPort &&
		candidate.RTPPortStart == n.RTPPortStart && candidate.RTPPortEnd == n.RTPPortEnd {
		return nil
	}
	return reg.Update(ctx, candidate)
}

func builtinRestartResolver(cfg gbconfig.ZLMConfig, run func(context.Context) error, read zlmConfigReader) service.ManagedRestartResolver {
	return func(n *node.Node) (func(context.Context) error, error) {
		if !localZLMHost(n.Host) {
			return nil, nil
		}
		// Never dispatch the image-wide Windows restartServer command to a
		// loopback node, even if its registration is stale or ambiguous.
		if !matchesBuiltinZLM(cfg, n) || cfg.HTTPPort != n.APIPort {
			return nil, errors.New("本机节点与内置 ZLM 配置不匹配，请核对节点身份和 API 端口")
		}
		return func(ctx context.Context) error {
			if err := run(ctx); err != nil {
				return fmt.Errorf("内置 ZLM 重启失败，请检查 logs/zlm.log: %w", err)
			}
			_, err := readBuiltinZLM(ctx, n, read)
			return err
		}, nil
	}
}

func configureBuiltinRestart(s *service.NodeService, cfg gbconfig.ZLMConfig) {
	root := windowsStandaloneRoot()
	if root == "" {
		return
	}
	s.SetManagedRestart(builtinRestartResolver(cfg, func(ctx context.Context) error {
		exe, err := os.Executable()
		if err != nil || !filepath.IsAbs(root) || !strings.EqualFold(filepath.Dir(exe), filepath.Join(root, "bin")) {
			return errors.New("无法确认便携包安装目录")
		}
		return restartWindowsZLM(ctx, root)
	}, defaultZLMConfigRead))
}
