package main

import (
	"net"
	"strings"
)

const defaultAllowlist = "127.0.0.0/8,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,::1/128,fc00::/7,fe80::/10"

func parseAllowlists(raw string) ([]net.IPNet, error) {
	items := make([]net.IPNet, 0)
	for _, value := range strings.Split(raw, ",") {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		_, network, err := net.ParseCIDR(value)
		if err != nil {
			return nil, err
		}
		items = append(items, *network)
	}
	return items, nil
}
