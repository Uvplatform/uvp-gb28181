package gb28181

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"uvplatform.com/uvp-gb28181/app/gb28181/zlm/node"
)

func TestBuiltinZLMReconcilesVerifiedPortsOnly(t *testing.T) {
	ctx := context.Background()
	repo := newSeedRepo()
	reg := node.NewRegistry(repo)
	cfg := seedTestConfig()
	seeded, err := seedDefaultNode(ctx, reg, cfg, readerOf(nil, nil))
	require.NoError(t, err)
	n := *seeded.Node
	n.Name = "renamed"
	n.State = node.StateMaintenance
	n.AdminState = "disabled"
	n.HookIP = "192.0.2.23"
	require.NoError(t, reg.Update(ctx, n))
	cfg.ZLM.HTTPPort = 37264
	read := func(_ context.Context, target *node.Node) (map[string]string, error) {
		require.Equal(t, 37264, target.APIPort)
		return map[string]string{"general.mediaServerId": cfg.ZLM.MediaServerID, "http.port": "37264", "rtp_proxy.port": "37214", "rtp_proxy.port_range": "37214-37263"}, nil
	}
	require.NoError(t, reconcileBuiltinZLM(ctx, reg, cfg.ZLM, read))
	saved, ok := repo.row(n.ID)
	require.True(t, ok)
	require.Equal(t, 37264, saved.APIPort)
	require.Equal(t, 37214, saved.RTPProxyPort)
	require.Equal(t, 37214, saved.RTPPortStart)
	require.Equal(t, 37263, saved.RTPPortEnd)
	require.Equal(t, n.Name, saved.Name)
	require.Equal(t, n.HookIP, saved.HookIP)
	require.Equal(t, n.State, saved.State)
	require.Equal(t, n.AdminState, saved.AdminState)
	before, _ := reg.Get(n.ID)
	require.NoError(t, reconcileBuiltinZLM(ctx, reg, cfg.ZLM, read))
	after, _ := reg.Get(n.ID)
	require.Equal(t, before, after)
}

func TestBuiltinZLMNeverReassignsUnverifiedOrExternalNodes(t *testing.T) {
	ctx := context.Background()
	cfg := seedTestConfig()
	for _, change := range []func(*node.Node){
		func(n *node.Node) { n.Host = "192.0.2.8" },
		func(n *node.Node) { n.APISecret = "custom" },
		func(n *node.Node) { n.MediaServerUUID = "remote" },
		func(n *node.Node) { n.RecoveryRequired = true },
	} {
		reg := node.NewRegistry(newSeedRepo())
		n := node.Node{Host: cfg.ZLM.Host, APIPort: 12345, MediaServerUUID: cfg.ZLM.MediaServerID, APISecret: cfg.ZLM.Secret}
		change(&n)
		added, err := reg.Add(ctx, n)
		require.NoError(t, err)
		require.NoError(t, reconcileBuiltinZLM(ctx, reg, cfg.ZLM, func(context.Context, *node.Node) (map[string]string, error) {
			t.Fatal("unexpected probe")
			return nil, nil
		}))
		got, _ := reg.Get(added.ID)
		require.Equal(t, 12345, got.APIPort)
	}
	reg := node.NewRegistry(newSeedRepo())
	seeded, err := seedDefaultNode(ctx, reg, cfg, readerOf(nil, nil))
	require.NoError(t, err)
	cfg.ZLM.HTTPPort = 37264
	for _, read := range []zlmConfigReader{
		readerOf(nil, errors.New("failed?secret="+cfg.ZLM.Secret)),
		readerOf(map[string]string{"general.mediaServerId": "other", "http.port": "37264"}, nil),
		readerOf(map[string]string{"general.mediaServerId": cfg.ZLM.MediaServerID, "http.port": "1234"}, nil),
	} {
		err := reconcileBuiltinZLM(ctx, reg, cfg.ZLM, read)
		require.Error(t, err)
		require.NotContains(t, err.Error(), cfg.ZLM.Secret)
		got, _ := reg.Get(seeded.Node.ID)
		require.Equal(t, 51004, got.APIPort)
	}
}

func TestBuiltinRestartResolver(t *testing.T) {
	cfg := seedTestConfig().ZLM
	n := &node.Node{Host: cfg.Host, APIPort: cfg.HTTPPort, MediaServerUUID: cfg.MediaServerID, APISecret: cfg.Secret}
	runs := 0
	resolve := builtinRestartResolver(cfg, func(context.Context) error { runs++; return nil }, readerOf(map[string]string{"general.mediaServerId": cfg.MediaServerID, "http.port": "51004"}, nil))
	run, err := resolve(n)
	require.NoError(t, err)
	require.NoError(t, run(context.Background()))
	n.APIPort++
	_, err = resolve(n)
	require.Error(t, err)
	n.Host = "192.0.2.1"
	run, err = resolve(n)
	require.NoError(t, err)
	require.Nil(t, run)
	require.Equal(t, 1, runs)
}
