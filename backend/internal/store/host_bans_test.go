package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/KatieSuth/MatchmakerAPI/internal/db"
	"github.com/KatieSuth/MatchmakerAPI/internal/model"
	"github.com/KatieSuth/MatchmakerAPI/internal/store"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// banFixture is a host, a ban target, and a 2v2 game mode; series are added per test.
type banFixture struct {
	s      *store.PostgresStore
	tx     db.DBTX
	ctx    context.Context
	host   model.User
	target model.User
	gameID uuid.UUID
	modeID uuid.UUID
}

func newBanFixture(t *testing.T) banFixture {
	t.Helper()
	s, tx := createEventTestStoreTx(t)
	ctx := context.Background()
	games, err := s.GetSystemGames(ctx)
	require.NoError(t, err)
	return banFixture{
		s:      s,
		tx:     tx,
		ctx:    ctx,
		host:   createTestUser(t, ctx, s),
		target: createTestUser(t, ctx, s),
		gameID: games[0].ID,
		modeID: insertSmallTeamMode(t, ctx, tx, games[0].ID),
	}
}

// series creates a series owned by ownerID with one game per start offset from now.
func (f banFixture) series(t *testing.T, ownerID uuid.UUID, name string, offsets ...time.Duration) (uuid.UUID, []uuid.UUID) {
	t.Helper()
	now := time.Now().UTC()
	groupID, first := insertEventFixture(t, f.ctx, f.tx, ownerID, f.modeID, now.Add(offsets[0]))
	_, err := f.tx.Exec(f.ctx, `UPDATE event_groups SET name = $2 WHERE id = $1`, groupID, name)
	require.NoError(t, err)
	eventIDs := []uuid.UUID{first}
	for _, offset := range offsets[1:] {
		eventIDs = append(eventIDs, insertEventInGroupFixture(t, f.ctx, f.tx, groupID, f.modeID, now.Add(offset)))
	}
	return groupID, eventIDs
}

// register signs userID up for eventID with a complete game profile (idempotent per user).
func (f banFixture) register(t *testing.T, eventID, userID uuid.UUID, canSub, canHost bool) {
	t.Helper()
	var hasProfile bool
	require.NoError(t, f.tx.QueryRow(f.ctx, `SELECT EXISTS (SELECT 1 FROM user_games WHERE user_id = $1 AND game_id = $2)`, userID, f.gameID).Scan(&hasProfile))
	if !hasProfile {
		createCompleteUserGameForRegistration(t, f.ctx, f.tx, f.s, userID, f.gameID)
	}
	registerUserForEventWithFlags(t, f.ctx, f.tx, eventID, userID, canSub, canHost)
}

// teamLobby creates a lobby (no host) for eventID with the target placed per targetTeam (nil = sub)
// and four other volunteer-host players on teams 1 and 2. Returns the lobby and the other players.
func (f banFixture) teamLobby(t *testing.T, eventID uuid.UUID, targetTeam *int32) (uuid.UUID, []uuid.UUID) {
	t.Helper()
	lobbyID := insertLobbyForEvent(t, f.ctx, f.tx, eventID, nil)
	f.register(t, eventID, f.target.ID, targetTeam == nil, false)
	insertPlayerForLobby(t, f.ctx, f.tx, lobbyID, f.target.ID, targetTeam)

	others := make([]uuid.UUID, 0, 4)
	for i := 0; i < 4; i++ {
		if targetTeam != nil && i == 0 {
			continue // the target fills one team slot
		}
		u := createTestUser(t, f.ctx, f.s)
		f.register(t, eventID, u.ID, false, true)
		insertPlayerForLobby(t, f.ctx, f.tx, lobbyID, u.ID, teamNumberPtr(int32(i%2+1)))
		others = append(others, u.ID)
	}
	return lobbyID, others
}

func (f banFixture) registrationExists(t *testing.T, eventID, userID uuid.UUID) bool {
	t.Helper()
	var exists bool
	require.NoError(t, f.tx.QueryRow(f.ctx, `SELECT EXISTS (SELECT 1 FROM registrations WHERE event_id = $1 AND user_id = $2)`, eventID, userID).Scan(&exists))
	return exists
}

func (f banFixture) playerExists(t *testing.T, lobbyID, userID uuid.UUID) bool {
	t.Helper()
	var exists bool
	require.NoError(t, f.tx.QueryRow(f.ctx, `SELECT EXISTS (SELECT 1 FROM players WHERE lobby_id = $1 AND user_id = $2)`, lobbyID, userID).Scan(&exists))
	return exists
}

func (f banFixture) lobbyCount(t *testing.T, groupID uuid.UUID) int {
	t.Helper()
	var n int
	require.NoError(t, f.tx.QueryRow(f.ctx, `SELECT COUNT(*) FROM lobbies L JOIN events E ON E.id = L.event_id WHERE E.group_id = $1`, groupID).Scan(&n))
	return n
}

// banRows returns (count, banned_user_id, banned_discord_id) for the fixture host's bans.
func (f banFixture) banRows(t *testing.T) (int, *uuid.UUID, string) {
	t.Helper()
	var n int
	require.NoError(t, f.tx.QueryRow(f.ctx, `SELECT COUNT(*) FROM host_bans WHERE host_id = $1`, f.host.ID).Scan(&n))
	if n == 0 {
		return 0, nil, ""
	}
	var userID *uuid.UUID
	var discordID string
	require.NoError(t, f.tx.QueryRow(f.ctx, `SELECT banned_user_id, banned_discord_id FROM host_bans WHERE host_id = $1 LIMIT 1`, f.host.ID).Scan(&userID, &discordID))
	return n, userID, discordID
}

func (f banFixture) ban(groupID uuid.UUID) error {
	return f.s.BanUserFromHostEvents(f.ctx, groupID, f.host.ID, f.target.ID, defaultMatchmakingSettings())
}

// I1 / B1: banning from a finished game leaves that game untouched and still records the ban.
func TestHostBan_PastViewedGameOnly(t *testing.T) {
	f := newBanFixture(t)
	groupID, events := f.series(t, f.host.ID, "Last Week", -2*time.Hour)
	lobbyID, _ := f.teamLobby(t, events[0], teamNumberPtr(1))
	_, err := f.tx.Exec(f.ctx, `INSERT INTO no_shows (event_id, user_id, host_id) VALUES ($1, $2, $3)`, events[0], f.target.ID, f.host.ID)
	require.NoError(t, err)

	impact, err := f.s.GetBanImpact(f.ctx, groupID, f.host.ID, f.target.ID)
	require.NoError(t, err)
	assert.Empty(t, impact.Groups)
	assert.False(t, impact.Blocked)

	require.NoError(t, f.ban(groupID))

	n, bannedUserID, bannedDiscordID := f.banRows(t)
	assert.Equal(t, 1, n)
	require.NotNil(t, bannedUserID)
	assert.Equal(t, f.target.ID, *bannedUserID)
	require.NotNil(t, f.target.DiscordID)
	assert.Equal(t, *f.target.DiscordID, bannedDiscordID)
	assert.True(t, f.registrationExists(t, events[0], f.target.ID))
	assert.True(t, f.playerExists(t, lobbyID, f.target.ID))
	var noShows int
	require.NoError(t, f.tx.QueryRow(f.ctx, `SELECT COUNT(*) FROM no_shows WHERE event_id = $1 AND user_id = $2`, events[0], f.target.ID).Scan(&noShows))
	assert.Equal(t, 1, noShows)
}

// I2 / B2: unplaced in an upcoming series without teams.
func TestHostBan_UnplacedInUpcomingSeries(t *testing.T) {
	f := newBanFixture(t)
	groupID, events := f.series(t, f.host.ID, "Friday", 24*time.Hour, 25*time.Hour)
	f.register(t, events[0], f.target.ID, false, false)
	f.register(t, events[1], f.target.ID, false, false)

	impact, err := f.s.GetBanImpact(f.ctx, groupID, f.host.ID, f.target.ID)
	require.NoError(t, err)
	require.Len(t, impact.Groups, 1)
	g := impact.Groups[0]
	assert.Equal(t, groupID, g.GroupID)
	assert.Equal(t, "Friday", g.Name)
	assert.True(t, g.IsCurrentGroup)
	assert.Equal(t, 2, g.RegistrationCount)
	assert.False(t, g.TeamsWillBeDeleted)
	assert.False(t, g.BlockedByTeam)

	require.NoError(t, f.ban(groupID))
	assert.False(t, f.registrationExists(t, events[0], f.target.ID))
	assert.False(t, f.registrationExists(t, events[1], f.target.ID))
}

// I3 / B3: a sub is removed from the pool, the lobby is recomputed, and sub_min is not enforced.
func TestHostBan_SubInUpcomingGame(t *testing.T) {
	f := newBanFixture(t)
	groupID, events := f.series(t, f.host.ID, "Friday", 24*time.Hour)
	_, err := f.tx.Exec(f.ctx, `UPDATE event_groups SET sub_min = 1 WHERE id = $1`, groupID)
	require.NoError(t, err)
	lobbyID, others := f.teamLobby(t, events[0], nil)

	impact, err := f.s.GetBanImpact(f.ctx, groupID, f.host.ID, f.target.ID)
	require.NoError(t, err)
	require.Len(t, impact.Groups, 1)
	assert.False(t, impact.Groups[0].TeamsWillBeDeleted)
	assert.False(t, impact.Groups[0].BlockedByTeam)

	require.NoError(t, f.ban(groupID))

	assert.False(t, f.playerExists(t, lobbyID, f.target.ID))
	assert.False(t, f.registrationExists(t, events[0], f.target.ID))
	for _, other := range others {
		assert.True(t, f.playerExists(t, lobbyID, other))
	}
	// The lobby started with no host; recomputing it picks one of the volunteer team players.
	var host *uuid.UUID
	require.NoError(t, f.tx.QueryRow(f.ctx, `SELECT host FROM lobbies WHERE id = $1`, lobbyID).Scan(&host))
	require.NotNil(t, host)
	assert.Contains(t, others, *host)
}

// I4 / B4: on a team in a series that hasn't started deletes that series' teams only.
func TestHostBan_TeamInUnstartedSeriesDeletesTeams(t *testing.T) {
	f := newBanFixture(t)
	groupID, events := f.series(t, f.host.ID, "Friday", 24*time.Hour)
	_, err := f.tx.Exec(f.ctx, `UPDATE event_groups SET registration_open = false WHERE id = $1`, groupID)
	require.NoError(t, err)
	f.teamLobby(t, events[0], teamNumberPtr(1))

	otherGroup, otherEvents := f.series(t, f.host.ID, "Saturday", 48*time.Hour)
	otherLobby, _ := f.teamLobby(t, otherEvents[0], nil)

	impact, err := f.s.GetBanImpact(f.ctx, groupID, f.host.ID, f.target.ID)
	require.NoError(t, err)
	require.Len(t, impact.Groups, 2)
	assert.True(t, impact.Groups[0].TeamsWillBeDeleted)
	assert.False(t, impact.Groups[0].BlockedByTeam)
	assert.False(t, impact.Groups[1].TeamsWillBeDeleted)
	assert.False(t, impact.Blocked)

	require.NoError(t, f.ban(groupID))

	assert.Equal(t, 0, f.lobbyCount(t, groupID))
	assert.Equal(t, 1, f.lobbyCount(t, otherGroup))
	assert.False(t, f.playerExists(t, otherLobby, f.target.ID))
	assert.False(t, f.registrationExists(t, events[0], f.target.ID))
	var open bool
	require.NoError(t, f.tx.QueryRow(f.ctx, `SELECT registration_open FROM event_groups WHERE id = $1`, groupID).Scan(&open))
	assert.False(t, open)
}

// I5 / B5: on a team in an upcoming game of a partly started series blocks the ban entirely.
func TestHostBan_TeamInStartedSeriesBlocks(t *testing.T) {
	f := newBanFixture(t)
	groupID, events := f.series(t, f.host.ID, "Tonight", -time.Hour, time.Hour, 2*time.Hour)
	f.register(t, events[0], f.target.ID, false, false)
	lobbyID, _ := f.teamLobby(t, events[1], teamNumberPtr(2))
	f.register(t, events[2], f.target.ID, false, false)

	impact, err := f.s.GetBanImpact(f.ctx, groupID, f.host.ID, f.target.ID)
	require.NoError(t, err)
	require.Len(t, impact.Groups, 1)
	assert.True(t, impact.Groups[0].BlockedByTeam)
	assert.False(t, impact.Groups[0].TeamsWillBeDeleted)
	assert.Equal(t, []int{2}, impact.Groups[0].BlockingGameNumbers)
	assert.Equal(t, 2, impact.Groups[0].RegistrationCount)
	assert.True(t, impact.Blocked)

	err = f.ban(groupID)
	require.ErrorIs(t, err, store.ErrBanBlockedByTeam)

	n, _, _ := f.banRows(t)
	assert.Equal(t, 0, n)
	assert.True(t, f.playerExists(t, lobbyID, f.target.ID))
	for _, eventID := range events {
		assert.True(t, f.registrationExists(t, eventID, f.target.ID))
	}
	assert.Equal(t, 1, f.lobbyCount(t, groupID))
}

// I6 / B6: several upcoming series are each handled by their own case.
func TestHostBan_MultipleSeries(t *testing.T) {
	f := newBanFixture(t)
	viewed, viewedEvents := f.series(t, f.host.ID, "Viewed", -time.Hour)
	f.register(t, viewedEvents[0], f.target.ID, false, false)
	unplacedGroup, unplacedEvents := f.series(t, f.host.ID, "Unplaced", 24*time.Hour)
	f.register(t, unplacedEvents[0], f.target.ID, false, false)
	teamGroup, teamEvents := f.series(t, f.host.ID, "Team", 48*time.Hour)
	f.teamLobby(t, teamEvents[0], teamNumberPtr(1))
	subGroup, subEvents := f.series(t, f.host.ID, "Sub", 72*time.Hour)
	subLobby, _ := f.teamLobby(t, subEvents[0], nil)

	impact, err := f.s.GetBanImpact(f.ctx, viewed, f.host.ID, f.target.ID)
	require.NoError(t, err)
	require.Len(t, impact.Groups, 3)
	assert.Equal(t, []uuid.UUID{unplacedGroup, teamGroup, subGroup}, []uuid.UUID{impact.Groups[0].GroupID, impact.Groups[1].GroupID, impact.Groups[2].GroupID})
	for _, g := range impact.Groups {
		assert.False(t, g.IsCurrentGroup)
	}
	assert.True(t, impact.Groups[1].TeamsWillBeDeleted)

	require.NoError(t, f.ban(viewed))

	assert.True(t, f.registrationExists(t, viewedEvents[0], f.target.ID))
	assert.False(t, f.registrationExists(t, unplacedEvents[0], f.target.ID))
	assert.False(t, f.registrationExists(t, teamEvents[0], f.target.ID))
	assert.False(t, f.registrationExists(t, subEvents[0], f.target.ID))
	assert.Equal(t, 0, f.lobbyCount(t, teamGroup))
	assert.Equal(t, 1, f.lobbyCount(t, subGroup))
	assert.False(t, f.playerExists(t, subLobby, f.target.ID))
}

// I7: earlier games of the viewed series are excluded; later games are included.
func TestHostBan_ViewedSeriesOnlyCountsLaterGames(t *testing.T) {
	f := newBanFixture(t)
	groupID, events := f.series(t, f.host.ID, "Tonight", -time.Hour, time.Hour)
	f.register(t, events[0], f.target.ID, false, false)
	f.register(t, events[1], f.target.ID, false, false)

	impact, err := f.s.GetBanImpact(f.ctx, groupID, f.host.ID, f.target.ID)
	require.NoError(t, err)
	require.Len(t, impact.Groups, 1)
	assert.Equal(t, 1, impact.Groups[0].RegistrationCount)
	assert.True(t, impact.Groups[0].IsCurrentGroup)

	require.NoError(t, f.ban(groupID))
	assert.True(t, f.registrationExists(t, events[0], f.target.ID))
	assert.False(t, f.registrationExists(t, events[1], f.target.ID))
}

// I8 / B8: another host's events are neither previewed nor touched.
func TestHostBan_OtherHostsEventsUntouched(t *testing.T) {
	f := newBanFixture(t)
	groupID, _ := f.series(t, f.host.ID, "Mine", 24*time.Hour)
	otherHost := createTestUser(t, f.ctx, f.s)
	_, otherEvents := f.series(t, otherHost.ID, "Theirs", 24*time.Hour)
	f.register(t, otherEvents[0], f.target.ID, false, false)

	impact, err := f.s.GetBanImpact(f.ctx, groupID, f.host.ID, f.target.ID)
	require.NoError(t, err)
	assert.Empty(t, impact.Groups)

	require.NoError(t, f.ban(groupID))
	assert.True(t, f.registrationExists(t, otherEvents[0], f.target.ID))
}

// B7: banning again keeps a single row and refreshes banned_user_id.
func TestHostBan_Idempotent(t *testing.T) {
	f := newBanFixture(t)
	groupID, _ := f.series(t, f.host.ID, "Mine", 24*time.Hour)
	require.NoError(t, f.ban(groupID))
	_, err := f.tx.Exec(f.ctx, `UPDATE host_bans SET banned_user_id = NULL WHERE host_id = $1`, f.host.ID)
	require.NoError(t, err)

	require.NoError(t, f.ban(groupID))

	n, bannedUserID, _ := f.banRows(t)
	assert.Equal(t, 1, n)
	require.NotNil(t, bannedUserID)
	assert.Equal(t, f.target.ID, *bannedUserID)
}

// E1-E5 on both store methods.
func TestHostBan_Errors(t *testing.T) {
	f := newBanFixture(t)
	groupID, _ := f.series(t, f.host.ID, "Mine", 24*time.Hour)
	stranger := createTestUser(t, f.ctx, f.s)
	noDiscordID := uuid.New()
	_, err := f.tx.Exec(f.ctx, `INSERT INTO users (id, created_at, updated_at) VALUES ($1, NOW(), NOW())`, noDiscordID)
	require.NoError(t, err)

	cases := []struct {
		name    string
		groupID uuid.UUID
		actor   uuid.UUID
		target  uuid.UUID
		want    error
	}{
		{name: "non-owner", groupID: groupID, actor: stranger.ID, target: f.target.ID, want: store.ErrForbidden},
		{name: "self", groupID: groupID, actor: f.host.ID, target: f.host.ID, want: store.ErrCannotBanSelf},
		{name: "unknown target", groupID: groupID, actor: f.host.ID, target: uuid.New(), want: store.ErrBanTargetNotFound},
		{name: "target without discord id", groupID: groupID, actor: f.host.ID, target: noDiscordID, want: store.ErrBanTargetNotFound},
		{name: "unknown group", groupID: uuid.New(), actor: f.host.ID, target: f.target.ID, want: store.ErrEventGroupNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.s.GetBanImpact(f.ctx, tc.groupID, tc.actor, tc.target)
			require.ErrorIs(t, err, tc.want)
			err = f.s.BanUserFromHostEvents(f.ctx, tc.groupID, tc.actor, tc.target, defaultMatchmakingSettings())
			require.ErrorIs(t, err, tc.want)
		})
	}
	n, _, _ := f.banRows(t)
	assert.Equal(t, 0, n)
}

// R1-R5: registration upserts reject users banned by the event's host.
func TestHostBan_RegistrationEnforcement(t *testing.T) {
	setup := func(t *testing.T) (banFixture, uuid.UUID, uuid.UUID) {
		f := newBanFixture(t)
		groupID, events := f.series(t, f.host.ID, "Mine", 24*time.Hour)
		createCompleteUserGameForRegistration(t, f.ctx, f.tx, f.s, f.target.ID, f.gameID)
		return f, groupID, events[0]
	}
	items := func(eventID uuid.UUID) []store.RegistrationUpsertItem {
		return []store.RegistrationUpsertItem{{EventID: eventID}}
	}

	t.Run("banned by user id", func(t *testing.T) {
		f, groupID, eventID := setup(t)
		require.NoError(t, f.ban(groupID))
		require.ErrorIs(t, f.s.UpsertRegistrationForEvent(f.ctx, eventID, f.target.ID, false, false, nil), store.ErrBannedByHost)
		require.ErrorIs(t, f.s.UpsertRegistrationsForGroup(f.ctx, groupID, f.target.ID, items(eventID), nil), store.ErrBannedByHost)
		assert.False(t, f.registrationExists(t, eventID, f.target.ID))
	})

	t.Run("banned by discord id only", func(t *testing.T) {
		f, groupID, eventID := setup(t)
		require.NoError(t, f.ban(groupID))
		_, err := f.tx.Exec(f.ctx, `UPDATE host_bans SET banned_user_id = NULL WHERE host_id = $1`, f.host.ID)
		require.NoError(t, err)
		require.ErrorIs(t, f.s.UpsertRegistrationForEvent(f.ctx, eventID, f.target.ID, false, false, nil), store.ErrBannedByHost)
		require.ErrorIs(t, f.s.UpsertRegistrationsForGroup(f.ctx, groupID, f.target.ID, items(eventID), nil), store.ErrBannedByHost)
	})

	t.Run("banned by a different host", func(t *testing.T) {
		f, groupID, eventID := setup(t)
		otherHost := createTestUser(t, f.ctx, f.s)
		otherGroup, _ := f.series(t, otherHost.ID, "Theirs", 24*time.Hour)
		require.NoError(t, f.s.BanUserFromHostEvents(f.ctx, otherGroup, otherHost.ID, f.target.ID, defaultMatchmakingSettings()))
		require.NoError(t, f.s.UpsertRegistrationForEvent(f.ctx, eventID, f.target.ID, false, false, nil))
		require.NoError(t, f.s.UpsertRegistrationsForGroup(f.ctx, groupID, f.target.ID, items(eventID), nil))
		assert.True(t, f.registrationExists(t, eventID, f.target.ID))
	})

	t.Run("not banned", func(t *testing.T) {
		f, groupID, eventID := setup(t)
		require.NoError(t, f.s.UpsertRegistrationForEvent(f.ctx, eventID, f.target.ID, false, false, nil))
		require.NoError(t, f.s.UpsertRegistrationsForGroup(f.ctx, groupID, f.target.ID, items(eventID), nil))
	})

	t.Run("updating an existing registration is rejected", func(t *testing.T) {
		f, groupID, eventID := setup(t)
		registerUserForEvent(t, f.ctx, f.tx, eventID, f.target.ID)
		// Record the ban directly so the existing registration survives (a real ban would remove it).
		_, err := f.tx.Exec(f.ctx, `INSERT INTO host_bans (host_id, banned_user_id, banned_discord_id) VALUES ($1, $2, $3)`, f.host.ID, f.target.ID, *f.target.DiscordID)
		require.NoError(t, err)
		require.ErrorIs(t, f.s.UpsertRegistrationForEvent(f.ctx, eventID, f.target.ID, true, false, nil), store.ErrBannedByHost)
		require.ErrorIs(t, f.s.UpsertRegistrationsForGroup(f.ctx, groupID, f.target.ID, items(eventID), nil), store.ErrBannedByHost)
	})
}

// Migration constraints: user deletion keeps the ban (nulls the link), host deletion removes it,
// and a host can hold only one ban per Discord account.
func TestHostBan_TableConstraints(t *testing.T) {
	f := newBanFixture(t)
	groupID, _ := f.series(t, f.host.ID, "Mine", 24*time.Hour)
	require.NoError(t, f.ban(groupID))

	_, err := f.tx.Exec(f.ctx, `INSERT INTO host_bans (host_id, banned_discord_id) VALUES ($1, $2)`, f.host.ID, *f.target.DiscordID)
	require.Error(t, err, "duplicate (host, discord id) must violate the unique constraint")
}

func TestHostBan_TableConstraints_UserAndHostDeletion(t *testing.T) {
	f := newBanFixture(t)
	groupID, _ := f.series(t, f.host.ID, "Mine", 24*time.Hour)
	require.NoError(t, f.ban(groupID))

	_, err := f.tx.Exec(f.ctx, `DELETE FROM users WHERE id = $1`, f.target.ID)
	require.NoError(t, err)
	n, bannedUserID, discordID := f.banRows(t)
	assert.Equal(t, 1, n)
	assert.Nil(t, bannedUserID)
	assert.Equal(t, *f.target.DiscordID, discordID)

	_, err = f.tx.Exec(f.ctx, `DELETE FROM event_groups WHERE owner_id = $1`, f.host.ID)
	require.NoError(t, err)
	_, err = f.tx.Exec(f.ctx, `DELETE FROM users WHERE id = $1`, f.host.ID)
	require.NoError(t, err)
	n, _, _ = f.banRows(t)
	assert.Equal(t, 0, n)
}
