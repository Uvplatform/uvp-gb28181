package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDirectoryOptionsValidateAndPreserveLegacy(t *testing.T) {
	legacy := GbCascadePlatform{PublishCivil: true, PublishGroup: true}
	defaults, err := legacy.DirectoryOptions()
	require.NoError(t, err)
	require.Equal(t, DirectoryOptions{StreetMode: StreetStandard, GroupSource: GroupPrivateFirst}, defaults)
	require.False(t, legacy.UsesResourceGroups())
	mapping := DirectoryOptions{StreetMode: StreetMapping, GroupSource: GroupResource, StreetMappings: map[string]string{"370103002": "37010303", "370103003": "37010304"}}
	encoded, err := mapping.Encode()
	require.NoError(t, err)
	platform := GbCascadePlatform{DirectoryOptionsJSON: encoded}
	parsed, err := platform.DirectoryOptions()
	require.NoError(t, err)
	require.Equal(t, mapping, parsed)
	require.True(t, platform.UsesResourceGroups())
	for _, bad := range []DirectoryOptions{
		{StreetMode: "shorten"}, {GroupSource: "all"},
		{StreetMappings: map[string]string{"370103002": "37010300"}},
		{StreetMappings: map[string]string{"370103002": "37010201"}},
		{StreetMappings: map[string]string{"370103002": "370103012"}},
		{StreetMappings: map[string]string{"37010302": "37010301"}},
		{StreetMappings: map[string]string{"37010300A": "37010301"}},
		{StreetMappings: map[string]string{"370103002": "370103A1"}},
		{StreetMappings: map[string]string{"000000001": "00000001"}},
		{StreetMappings: map[string]string{"370103002": "37010301", "370103004": "37010301"}},
	} {
		_, err := bad.Encode()
		require.Error(t, err, "%+v", bad)
	}
	_, err = (GbCascadePlatform{DirectoryOptionsJSON: "{"}).DirectoryOptions()
	require.Error(t, err)
}
