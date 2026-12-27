package upgrade

import (
	"context"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
	"uvplatform.com/uvp-gb28181/internal/resources"
)

func TestResourceSocket(t *testing.T) {
	req := ProtocolRequest{Protocol: UpdaterProtocolVersion, Action: ActionResources}
	require.NoError(t, req.Validate())
	invalid := req
	invalid.TaskID = "anything"
	require.Error(t, invalid.Validate())
	invalid = req
	invalid.Page = 1
	require.Error(t, invalid.Validate())
	store, err := OpenTaskStore(t.TempDir())
	require.NoError(t, err)
	m := &resources.Monitor{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx, resources.Source{Host: func(context.Context) *resources.Sample {
		return &resources.Sample{At: 42, Scope: "docker-host", Total: 1024}
	}})
	require.Eventually(t, func() bool { return m.Current() != nil }, time.Second, time.Millisecond)
	server := &UnixServer{SocketPath: daemonSocketPath(), Store: store, Resources: m}
	stop, done := startUnixServer(t, server)
	defer func() { stop(); <-done }()
	result, err := CallUnix(ctx, server.SocketPath, req)
	require.NoError(t, err)
	require.True(t, result.OK)
	require.Equal(t, uint64(1024), result.Resources.Total)
	require.Nil(t, result.Status)
	require.Empty(t, result.Tasks)
	require.False(t, (&UnixServer{}).dispatch(ctx, req).OK)
}
