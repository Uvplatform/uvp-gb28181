package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"uvplatform.com/uvp-gb28181/app/gb28181/zlm/node"
	"uvplatform.com/uvp-gb28181/app/gb28181/zlm/service"
)

func TestManagedRestartIgnoresOldHeartbeatAndReapplies(t *testing.T) {
	reg := node.NewRegistry(newT13Repo())
	n := t13Node(t, reg)
	reg.SetAutoOnDemandReady(n.ID, true)
	probe := &t13Probe{}
	s := service.NewNodeService(reg, probe, service.MediaTuning{})
	c := service.NewRestartCoordinator(reg, time.Second)
	s.SetRestartCoordinator(c)
	defer c.Close()
	release := make(chan struct{})
	started := make(chan struct{})
	s.SetManagedRestart(func(*node.Node) (func(context.Context) error, error) {
		return func(ctx context.Context) error {
			close(started)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-release:
				return nil
			}
		}, nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	accepted, err := s.RestartAccepted(ctx, n.ID, 0)
	cancel()
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("managed restart did not start")
	}
	_, err = s.RestartAccepted(context.Background(), n.ID, 0)
	require.ErrorIs(t, err, service.ErrRestartPending)
	c.OnNodeStarted(n.ID)
	c.OnNodeHeartbeat(n.ID)
	require.True(t, s.RestartPending(n.ID))
	require.True(t, reg.IsAdmissionBlocked(n.ID))
	close(release)
	waitRestartStatus(t, s, n.ID, service.RestartStatusReady)
	require.False(t, reg.IsAdmissionBlocked(n.ID))
	require.Equal(t, 0, probe.restartCalls)
	require.Len(t, probe.applyNodes, 1)
	require.Len(t, probe.gets, 1)
}

func TestManagedRestartFailureNeverFallsBack(t *testing.T) {
	reg := node.NewRegistry(newT13Repo())
	n := t13Node(t, reg)
	probe := &t13Probe{}
	s := service.NewNodeService(reg, probe, service.MediaTuning{})
	s.SetManagedRestart(func(*node.Node) (func(context.Context) error, error) {
		return nil, errors.New("identity mismatch")
	})
	_, err := s.RestartAccepted(context.Background(), n.ID, 0)
	require.Error(t, err)
	require.False(t, reg.IsAdmissionBlocked(n.ID))
	s.SetManagedRestart(func(*node.Node) (func(context.Context) error, error) {
		return func(context.Context) error { return errors.New("restart failed") }, nil
	})
	_, err = s.RestartAccepted(context.Background(), n.ID, 0)
	require.NoError(t, err)
	waitRestartStatus(t, s, n.ID, service.RestartStatusFailed)
	require.True(t, reg.IsAdmissionBlocked(n.ID))
	require.False(t, reg.IsAutoOnDemandReady(n.ID))
	require.Zero(t, probe.restartCalls)
	require.Empty(t, probe.applyNodes)
}
