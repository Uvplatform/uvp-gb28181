//go:build !windows

package main

import (
	"context"
	"flag"

	"os"
	"os/signal"

	"syscall"
	"time"

	"uvplatform.com/uvp-gb28181/app/gb28181/security/firewall"
)

func main() {
	socket := flag.String("socket", "/run/uvp/firewall-agent.sock", "Unix socket path")
	port := flag.Uint("sip-port", 56002, "published SIP port")
	allowlistText := flag.String("allowlist", defaultAllowlist, "comma-separated source networks never blocked")
	flag.Parse()
	if *port == 0 || *port > 65535 {
		os.Exit(2)
	}
	allowlist, err := parseAllowlists(*allowlistText)
	if err != nil {
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	config, err := firewall.DetectNftConfig(ctx, nil, uint16(*port), allowlist)
	if err == nil {
		var backend firewall.Backend
		backend, err = firewall.NewNftBackend(ctx, nil, config)
		if err == nil {
			defer cancel()
			agent := firewall.New(backend, nil, allowlist)
			// 用启动参数建立端口基线：否则平台第一次下发（哪怕值相同）都会触发一次
			// 删表重建 —— 那一下会把内核里已有的封禁集合清空再补回，毫无必要。
			if err := agent.SetSIPPort(context.Background(), uint16(*port)); err != nil {
				os.Exit(1)
			}
			stop := make(chan struct{})
			signals := make(chan os.Signal, 1)
			signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
			go func() { <-signals; close(stop) }()
			if err := agent.ServeUnix(*socket, stop); err != nil {
				os.Exit(1)
			}
			return
		}
	}
	cancel()
	os.Exit(1)
}
