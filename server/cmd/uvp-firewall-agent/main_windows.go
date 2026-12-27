//go:build windows

package main

import (
	"flag"
	"os"
	"time"

	"golang.org/x/sys/windows/svc"
	"uvplatform.com/uvp-gb28181/app/gb28181/security"
	"uvplatform.com/uvp-gb28181/app/gb28181/security/firewall"
)

type service struct{ user string }

func (s service) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending, WaitHint: 15000}
	networks, err := parseAllowlists(defaultAllowlist)
	if err != nil {
		return false, 87
	}
	backend := &firewall.DefenderBackend{}
	if err := backend.Replace(nil); err != nil {
		return false, 1064
	}
	agent := firewall.New(backend, nil, networks)
	stop := make(chan struct{})
	ready := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- agent.ServePipe(s.user, stop, ready) }()
	select {
	case <-done:
		return false, 1064
	case <-ready:
	}
	state := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	status <- state
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-done:
			_ = backend.Replace(nil)
			return false, 1064
		case now := <-tick.C:
			_ = backend.Expire(now)
		case req := <-requests:
			switch req.Cmd {
			case svc.Interrogate:
				status <- state
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending, WaitHint: 20000}
				close(stop)
				<-done
				if err := backend.Replace(nil); err != nil {
					return false, 1064
				}
				return false, 0
			}
		}
	}
}

func main() {
	sid := flag.String("user-sid", "", "UVP backend account SID")
	cleanup := flag.Bool("cleanup", false, "remove UVP SIP firewall rules after stopping the service")
	flag.Parse()
	if *cleanup {
		if err := (&firewall.DefenderBackend{}).Replace(nil); err != nil {
			os.Exit(1)
		}
		return
	}
	if *sid == "" || svc.Run(security.FirewallServiceName, service{*sid}) != nil {
		os.Exit(1)
	}
}
