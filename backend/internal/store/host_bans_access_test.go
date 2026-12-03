package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/KatieSuth/MatchmakerAPI/internal/store"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsUserBannedByHost(t *testing.T) {
	f := newBanFixture(t)
	other := createTestUser(t, f.ctx, f.s)

	banned, err := f.s.IsUserBannedByHost(f.ctx, f.host.ID, f.target.ID)
	require.NoError(t, err)
	assert.False(t, banned, "no ban recorded yet")

	_, err = f.banByName(t)
	require.NoError(t, err)

	banned, err = f.s.IsUserBannedByHost(f.ctx, f.host.ID, f.target.ID)
	require.NoError(t, err)
	assert.True(t, banned, "banned by user ID")

	banned, err = f.s.IsUserBannedByHost(f.ctx, other.ID, f.target.ID)
	require.NoError(t, err)
	assert.False(t, banned, "another host's events are unaffected")

	banned, err = f.s.IsUserBannedByHost(f.ctx, f.host.ID, other.ID)
	require.NoError(t, err)
	assert.False(t, banned, "other players are unaffected")
}

// After the banned account is deleted and recreated, only the Discord ID links the ban to them.
func TestIsUserBannedByHost_DiscordIDOnly(t *testing.T) {
	f := newBanFixture(t)
	f.insertBan(t, f.host.ID, nil, *f.target.DiscordID, time.Now())

	banned, err := f.s.IsUserBannedByHost(f.ctx, f.host.ID, f.target.ID)
	require.NoError(t, err)
	assert.True(t, banned)
}

// A user ID with no row (e.g. account deleted while a token is still valid) is not an error.
func TestIsUserBannedByHost_UnknownUser(t *testing.T) {
	f := newBanFixture(t)
	banned, err := f.s.IsUserBannedByHost(f.ctx, f.host.ID, uuid.New())
	require.NoError(t, err)
	assert.False(t, banned)
}

func TestIsUserBannedByHost_DatabaseErrors(t *testing.T) {
	injectedErr := errors.New("injected database failure")
	cases := []struct {
		failOn       string
		wantContains string
	}{
		{failOn: "GetUserByID", wantContains: "get user for ban check"},
		{failOn: "IsUserBannedByHost", wantContains: "check host ban"},
	}
	for _, tc := range cases {
		t.Run(tc.failOn, func(t *testing.T) {
			f := newBanFixture(t)
			s := store.NewPostgresStoreFromDBTXForTest(&faultInjectTx{DBTX: f.tx, failOn: tc.failOn, injectedErr: injectedErr})
			banned, err := s.IsUserBannedByHost(f.ctx, f.host.ID, f.target.ID)
			require.ErrorIs(t, err, injectedErr)
			assert.Contains(t, err.Error(), tc.wantContains)
			assert.False(t, banned)
		})
	}
}
