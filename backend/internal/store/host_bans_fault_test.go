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

// setupBanFaultFixture gives the target an unstarted team series (teams deleted) and a sub slot
// in another series (sub removal + lobby recompute), so every write path of a ban is exercised.
func setupBanFaultFixture(t *testing.T) (banFixture, uuid.UUID) {
	t.Helper()
	f := newBanFixture(t)
	teamGroup, teamEvents := f.series(t, f.host.ID, "Team", 24*time.Hour)
	f.teamLobby(t, teamEvents[0], teamNumberPtr(1))
	_, subEvents := f.series(t, f.host.ID, "Sub", 48*time.Hour)
	f.teamLobby(t, subEvents[0], nil)
	return f, teamGroup
}

func TestBanUserFromHostEvents_DatabaseErrors(t *testing.T) {
	injectedErr := errors.New("injected database failure")
	cases := []struct {
		name         string
		failOn       string
		wantContains string
	}{
		{name: "group lookup fails", failOn: "GetEventGroupById", wantContains: "get event group"},
		{name: "target lookup fails", failOn: "GetUserByID", wantContains: "get ban target user"},
		{name: "upcoming registrations fail", failOn: "ListHostUpcomingRegistrationsForUser", wantContains: "list upcoming registrations for ban"},
		{name: "ban insert fails", failOn: "UpsertHostBan", wantContains: "upsert host ban"},
		{name: "team players delete fails", failOn: "DeletePlayersByGroupId", wantContains: "delete players for banned player's series"},
		{name: "team lobbies delete fails", failOn: "DeleteLobbiesByGroupId", wantContains: "delete lobbies for banned player's series"},
		{name: "sub removal fails", failOn: "DeletePlayer", wantContains: "delete banned substitute"},
		{name: "lobby recompute fails", failOn: "UpdateLobbyHost", wantContains: "update lobby host"},
		{name: "registration delete fails", failOn: "DeleteRegistration", wantContains: "delete banned player's registration"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, groupID := setupBanFaultFixture(t)
			faulty := &faultInjectTx{DBTX: f.tx, failOn: tc.failOn, injectedErr: injectedErr}
			s := store.NewPostgresStoreFromDBTXForTest(faulty)

			err := s.BanUserFromHostEvents(f.ctx, groupID, f.host.ID, f.target.ID, defaultMatchmakingSettings())
			require.Error(t, err)
			assert.ErrorIs(t, err, injectedErr)
			assert.Contains(t, err.Error(), tc.wantContains)
		})
	}
}

func TestGetBanImpact_DatabaseErrors(t *testing.T) {
	injectedErr := errors.New("injected database failure")
	cases := []struct {
		failOn       string
		wantContains string
	}{
		{failOn: "GetEventGroupById", wantContains: "get event group"},
		{failOn: "GetUserByID", wantContains: "get ban target user"},
		{failOn: "ListHostUpcomingRegistrationsForUser", wantContains: "list upcoming registrations for ban"},
	}
	for _, tc := range cases {
		t.Run(tc.failOn, func(t *testing.T) {
			f, groupID := setupBanFaultFixture(t)
			faulty := &faultInjectTx{DBTX: f.tx, failOn: tc.failOn, injectedErr: injectedErr}
			s := store.NewPostgresStoreFromDBTXForTest(faulty)

			_, err := s.GetBanImpact(f.ctx, groupID, f.host.ID, f.target.ID)
			require.ErrorIs(t, err, injectedErr)
			assert.Contains(t, err.Error(), tc.wantContains)
		})
	}
}

// The ban check added to both registration upserts wraps its query failures.
func TestRegistrationBanCheck_DatabaseErrors(t *testing.T) {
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
			groupID, events := f.series(t, f.host.ID, "Mine", 24*time.Hour)
			createCompleteUserGameForRegistration(t, f.ctx, f.tx, f.s, f.target.ID, f.gameID)
			faulty := &faultInjectTx{DBTX: f.tx, failOn: tc.failOn, injectedErr: injectedErr}
			s := store.NewPostgresStoreFromDBTXForTest(faulty)

			err := s.UpsertRegistrationForEvent(f.ctx, events[0], f.target.ID, false, false, nil)
			require.ErrorIs(t, err, injectedErr)
			assert.Contains(t, err.Error(), tc.wantContains)

			faulty.calls = nil
			err = s.UpsertRegistrationsForGroup(f.ctx, groupID, f.target.ID, []store.RegistrationUpsertItem{{EventID: events[0]}}, nil)
			require.ErrorIs(t, err, injectedErr)
			assert.Contains(t, err.Error(), tc.wantContains)
		})
	}
}

// Banning by Discord username shares the event flow's writes; each failure is wrapped and
// surfaced, and the user lookup by name adds its own failure point.
func TestBanUserByDiscordName_DatabaseErrors(t *testing.T) {
	injectedErr := errors.New("injected database failure")
	cases := []struct {
		failOn       string
		wantContains string
	}{
		{failOn: "GetUserByName", wantContains: "get ban target by discord name"},
		{failOn: "GetUserByID", wantContains: "get ban target user"},
		{failOn: "ListHostUpcomingRegistrationsForUser", wantContains: "list upcoming registrations for ban"},
		{failOn: "UpsertHostBan", wantContains: "upsert host ban"},
		{failOn: "DeletePlayersByGroupId", wantContains: "delete players for banned player's series"},
		{failOn: "DeleteLobbiesByGroupId", wantContains: "delete lobbies for banned player's series"},
		{failOn: "DeletePlayer", wantContains: "delete banned substitute"},
		{failOn: "UpdateLobbyHost", wantContains: "update lobby host"},
		{failOn: "DeleteRegistration", wantContains: "delete banned player's registration"},
	}
	for _, tc := range cases {
		t.Run(tc.failOn, func(t *testing.T) {
			f, _ := setupBanFaultFixture(t)
			faulty := &faultInjectTx{DBTX: f.tx, failOn: tc.failOn, injectedErr: injectedErr}
			s := store.NewPostgresStoreFromDBTXForTest(faulty)

			bannedID, err := s.BanUserByDiscordName(f.ctx, f.host.ID, *f.target.DiscordName, defaultMatchmakingSettings())
			require.ErrorIs(t, err, injectedErr)
			assert.Contains(t, err.Error(), tc.wantContains)
			assert.Equal(t, uuid.Nil, bannedID)
		})
	}
}

func TestGetBanImpactByDiscordName_DatabaseErrors(t *testing.T) {
	injectedErr := errors.New("injected database failure")
	cases := []struct {
		failOn       string
		wantContains string
	}{
		{failOn: "GetUserByName", wantContains: "get ban target by discord name"},
		{failOn: "GetUserByID", wantContains: "get ban target user"},
		{failOn: "ListHostUpcomingRegistrationsForUser", wantContains: "list upcoming registrations for ban"},
	}
	for _, tc := range cases {
		t.Run(tc.failOn, func(t *testing.T) {
			f, _ := setupBanFaultFixture(t)
			faulty := &faultInjectTx{DBTX: f.tx, failOn: tc.failOn, injectedErr: injectedErr}
			s := store.NewPostgresStoreFromDBTXForTest(faulty)

			_, err := s.GetBanImpactByDiscordName(f.ctx, f.host.ID, *f.target.DiscordName)
			require.ErrorIs(t, err, injectedErr)
			assert.Contains(t, err.Error(), tc.wantContains)
		})
	}
}

func TestListHostBans_DatabaseError(t *testing.T) {
	injectedErr := errors.New("injected database failure")
	f := newBanFixture(t)
	faulty := &faultInjectTx{DBTX: f.tx, failOn: "ListHostBans", injectedErr: injectedErr}
	s := store.NewPostgresStoreFromDBTXForTest(faulty)

	_, _, _, err := s.ListHostBans(f.ctx, f.host.ID, "")
	require.ErrorIs(t, err, injectedErr)
	assert.Contains(t, err.Error(), "list host bans")
}

func TestDeleteHostBan_DatabaseError(t *testing.T) {
	injectedErr := errors.New("injected database failure")
	f := newBanFixture(t)
	faulty := &faultInjectTx{DBTX: f.tx, failOn: "DeleteHostBan", injectedErr: injectedErr}
	s := store.NewPostgresStoreFromDBTXForTest(faulty)

	err := s.DeleteHostBan(f.ctx, f.host.ID, uuid.New())
	require.ErrorIs(t, err, injectedErr)
	assert.NotErrorIs(t, err, store.ErrHostBanNotFound)
	assert.Contains(t, err.Error(), "delete host ban")
}
