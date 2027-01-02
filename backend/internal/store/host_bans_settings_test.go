package store_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/KatieSuth/MatchmakerAPI/internal/store"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// banByName bans the fixture target by their exact Discord username, as the settings page does.
func (f banFixture) banByName(t *testing.T) (uuid.UUID, error) {
	t.Helper()
	return f.s.BanUserByDiscordName(f.ctx, f.host.ID, *f.target.DiscordName, defaultMatchmakingSettings())
}

// insertBan records a ban directly with a fixed created_at so list ordering is deterministic.
func (f banFixture) insertBan(t *testing.T, hostID uuid.UUID, bannedUserID *uuid.UUID, discordID string, createdAt time.Time) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, f.tx.QueryRow(f.ctx,
		`INSERT INTO host_bans (host_id, banned_user_id, banned_discord_id, created_at) VALUES ($1, $2, $3, $4) RETURNING id`,
		hostID, bannedUserID, discordID, createdAt).Scan(&id))
	return id
}

// The settings preview runs the same impact rules as the event flow, with no series marked current.
func TestHostBanByDiscordName_ImpactMatchesEventFlow(t *testing.T) {
	f := newBanFixture(t)
	_, pastEvents := f.series(t, f.host.ID, "Last Week", -2*time.Hour)
	f.register(t, pastEvents[0], f.target.ID, false, false)
	unplacedGroup, unplacedEvents := f.series(t, f.host.ID, "Unplaced", 24*time.Hour, 25*time.Hour)
	f.register(t, unplacedEvents[0], f.target.ID, false, false)
	f.register(t, unplacedEvents[1], f.target.ID, false, false)
	teamGroup, teamEvents := f.series(t, f.host.ID, "Team", 48*time.Hour)
	f.teamLobby(t, teamEvents[0], teamNumberPtr(1))
	subGroup, subEvents := f.series(t, f.host.ID, "Sub", 72*time.Hour)
	f.teamLobby(t, subEvents[0], nil)

	byName, err := f.s.GetBanImpactByDiscordName(f.ctx, f.host.ID, *f.target.DiscordName)
	require.NoError(t, err)
	byGroup, err := f.s.GetBanImpact(f.ctx, unplacedGroup, f.host.ID, f.target.ID)
	require.NoError(t, err)

	require.Len(t, byName.Groups, 3)
	assert.Equal(t, []uuid.UUID{unplacedGroup, teamGroup, subGroup},
		[]uuid.UUID{byName.Groups[0].GroupID, byName.Groups[1].GroupID, byName.Groups[2].GroupID})
	for i, g := range byName.Groups {
		assert.False(t, g.IsCurrentGroup, "no series is current from settings")
		// Apart from the current-series label, both entry points agree exactly.
		want := byGroup.Groups[i]
		want.IsCurrentGroup = false
		assert.Equal(t, want, g)
	}
	assert.Equal(t, 2, byName.Groups[0].RegistrationCount)
	assert.True(t, byName.Groups[1].TeamsWillBeDeleted)
	assert.False(t, byName.Groups[2].TeamsWillBeDeleted)
	assert.False(t, byName.Blocked)

	n, _, _ := f.banRows(t)
	assert.Equal(t, 0, n, "previewing writes nothing")
}

// Banning by name removes the player from upcoming games exactly as the event flow does.
func TestHostBanByDiscordName_AppliesSameEffects(t *testing.T) {
	f := newBanFixture(t)
	_, pastEvents := f.series(t, f.host.ID, "Last Week", -2*time.Hour)
	pastLobby, _ := f.teamLobby(t, pastEvents[0], teamNumberPtr(1))
	_, unplacedEvents := f.series(t, f.host.ID, "Unplaced", 24*time.Hour)
	f.register(t, unplacedEvents[0], f.target.ID, false, false)
	teamGroup, teamEvents := f.series(t, f.host.ID, "Team", 48*time.Hour)
	f.teamLobby(t, teamEvents[0], teamNumberPtr(1))
	subGroup, subEvents := f.series(t, f.host.ID, "Sub", 72*time.Hour)
	subLobby, subOthers := f.teamLobby(t, subEvents[0], nil)

	bannedID, err := f.banByName(t)
	require.NoError(t, err)
	assert.Equal(t, f.target.ID, bannedID)

	n, bannedUserID, discordID := f.banRows(t)
	assert.Equal(t, 1, n)
	require.NotNil(t, bannedUserID)
	assert.Equal(t, f.target.ID, *bannedUserID)
	assert.Equal(t, *f.target.DiscordID, discordID)

	// Finished games are a record and stay untouched.
	assert.True(t, f.registrationExists(t, pastEvents[0], f.target.ID))
	assert.True(t, f.playerExists(t, pastLobby, f.target.ID))
	assert.False(t, f.registrationExists(t, unplacedEvents[0], f.target.ID))
	assert.False(t, f.registrationExists(t, teamEvents[0], f.target.ID))
	assert.Equal(t, 0, f.lobbyCount(t, teamGroup))
	assert.False(t, f.registrationExists(t, subEvents[0], f.target.ID))
	assert.False(t, f.playerExists(t, subLobby, f.target.ID))
	assert.Equal(t, 1, f.lobbyCount(t, subGroup))
	for _, other := range subOthers {
		assert.True(t, f.playerExists(t, subLobby, other))
	}
}

// A player with no registrations at all can still be banned from settings.
func TestHostBanByDiscordName_NoRegistrationsStillRecordsBan(t *testing.T) {
	f := newBanFixture(t)

	impact, err := f.s.GetBanImpactByDiscordName(f.ctx, f.host.ID, *f.target.DiscordName)
	require.NoError(t, err)
	assert.Empty(t, impact.Groups)
	assert.False(t, impact.Blocked)

	_, err = f.banByName(t)
	require.NoError(t, err)
	n, _, _ := f.banRows(t)
	assert.Equal(t, 1, n)
}

// The same "swap first" block applies when banning from settings, and nothing is written.
func TestHostBanByDiscordName_TeamInStartedSeriesBlocks(t *testing.T) {
	f := newBanFixture(t)
	groupID, events := f.series(t, f.host.ID, "Tonight", -time.Hour, time.Hour)
	lobbyID, _ := f.teamLobby(t, events[1], teamNumberPtr(2))

	impact, err := f.s.GetBanImpactByDiscordName(f.ctx, f.host.ID, *f.target.DiscordName)
	require.NoError(t, err)
	assert.True(t, impact.Blocked)
	require.Len(t, impact.Groups, 1)
	assert.Equal(t, []int{2}, impact.Groups[0].BlockingGameNumbers)

	bannedID, err := f.banByName(t)
	require.ErrorIs(t, err, store.ErrBanBlockedByTeam)
	assert.Equal(t, uuid.Nil, bannedID)

	n, _, _ := f.banRows(t)
	assert.Equal(t, 0, n)
	assert.True(t, f.playerExists(t, lobbyID, f.target.ID))
	assert.True(t, f.registrationExists(t, events[1], f.target.ID))
	assert.Equal(t, 1, f.lobbyCount(t, groupID))
}

// Banning the same player twice (from either entry point) keeps one row.
func TestHostBanByDiscordName_Idempotent(t *testing.T) {
	f := newBanFixture(t)
	groupID, _ := f.series(t, f.host.ID, "Mine", 24*time.Hour)
	require.NoError(t, f.ban(groupID))

	_, err := f.banByName(t)
	require.NoError(t, err)

	n, _, _ := f.banRows(t)
	assert.Equal(t, 1, n)
}

// A player banned from settings can't register for the host's events.
func TestHostBanByDiscordName_BlocksRegistration(t *testing.T) {
	f := newBanFixture(t)
	groupID, events := f.series(t, f.host.ID, "Mine", 24*time.Hour)
	createCompleteUserGameForRegistration(t, f.ctx, f.tx, f.s, f.target.ID, f.gameID)
	_, err := f.banByName(t)
	require.NoError(t, err)

	require.ErrorIs(t, f.s.UpsertRegistrationForEvent(f.ctx, events[0], f.target.ID, false, false, nil), store.ErrBannedByHost)
	require.ErrorIs(t, f.s.UpsertRegistrationsForGroup(f.ctx, groupID, f.target.ID,
		[]store.RegistrationUpsertItem{{EventID: events[0]}}, nil), store.ErrBannedByHost)
}

// Lookup must match the whole username and the shared checks (self, missing Discord ID) still apply.
func TestHostBanByDiscordName_Errors(t *testing.T) {
	f := newBanFixture(t)
	noDiscordIDName := "no-discord-id-" + uuid.NewString()
	_, err := f.tx.Exec(f.ctx, `INSERT INTO users (id, created_at, updated_at, discord_name) VALUES ($1, NOW(), NOW(), $2)`, uuid.New(), noDiscordIDName)
	require.NoError(t, err)

	cases := []struct {
		name        string
		discordName string
		want        error
	}{
		{name: "unknown username", discordName: "nobody-" + uuid.NewString(), want: store.ErrBanTargetNotFound},
		{name: "partial match", discordName: (*f.target.DiscordName)[:6], want: store.ErrBanTargetNotFound},
		{name: "surrounding whitespace", discordName: " " + *f.target.DiscordName, want: store.ErrBanTargetNotFound},
		{name: "own username", discordName: *f.host.DiscordName, want: store.ErrCannotBanSelf},
		{name: "own username in capitals", discordName: strings.ToUpper(*f.host.DiscordName), want: store.ErrCannotBanSelf},
		{name: "account without discord id", discordName: noDiscordIDName, want: store.ErrBanTargetNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.s.GetBanImpactByDiscordName(f.ctx, f.host.ID, tc.discordName)
			require.ErrorIs(t, err, tc.want)
			bannedID, err := f.s.BanUserByDiscordName(f.ctx, f.host.ID, tc.discordName, defaultMatchmakingSettings())
			require.ErrorIs(t, err, tc.want)
			assert.Equal(t, uuid.Nil, bannedID)
		})
	}
	n, _, _ := f.banRows(t)
	assert.Equal(t, 0, n)
}

// Discord usernames are lowercase, so capitals in what the host types don't matter.
func TestHostBanByDiscordName_IgnoresCase(t *testing.T) {
	f := newBanFixture(t)
	_, events := f.series(t, f.host.ID, "Mine", 24*time.Hour)
	f.register(t, events[0], f.target.ID, false, false)
	upper := strings.ToUpper(*f.target.DiscordName)
	require.NotEqual(t, *f.target.DiscordName, upper, "fixture username must contain letters")

	impact, err := f.s.GetBanImpactByDiscordName(f.ctx, f.host.ID, upper)
	require.NoError(t, err)
	require.Len(t, impact.Groups, 1)

	bannedID, err := f.s.BanUserByDiscordName(f.ctx, f.host.ID, upper, defaultMatchmakingSettings())
	require.NoError(t, err)
	assert.Equal(t, f.target.ID, bannedID)
	n, _, _ := f.banRows(t)
	assert.Equal(t, 1, n)
}

func TestListHostBans_Empty(t *testing.T) {
	f := newBanFixture(t)

	bans, hasMore, next, err := f.s.ListHostBans(f.ctx, f.host.ID, "")
	require.NoError(t, err)
	assert.NotNil(t, bans)
	assert.Empty(t, bans)
	assert.False(t, hasMore)
	assert.Empty(t, next)
}

// Newest first, only this host's bans, with the profile joined on the durable Discord ID.
func TestListHostBans_OrderingAndProfiles(t *testing.T) {
	f := newBanFixture(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	older := f.insertBan(t, f.host.ID, &f.target.ID, *f.target.DiscordID, now.Add(-2*time.Hour))
	deletedDiscordID := "deleted-" + uuid.NewString()
	newer := f.insertBan(t, f.host.ID, nil, deletedDiscordID, now.Add(-time.Hour))
	otherHost := createTestUser(t, f.ctx, f.s)
	f.insertBan(t, otherHost.ID, &f.target.ID, *f.target.DiscordID, now)

	bans, hasMore, next, err := f.s.ListHostBans(f.ctx, f.host.ID, "")
	require.NoError(t, err)
	assert.False(t, hasMore)
	assert.Empty(t, next)
	require.Len(t, bans, 2)

	assert.Equal(t, newer, bans[0].ID)
	assert.Equal(t, deletedDiscordID, bans[0].DiscordID)
	assert.Nil(t, bans[0].UserID, "no account has this Discord ID any more")
	assert.Nil(t, bans[0].DiscordName)

	assert.Equal(t, older, bans[1].ID)
	assert.Equal(t, now.Add(-2*time.Hour), bans[1].CreatedAt.UTC())
	require.NotNil(t, bans[1].UserID)
	assert.Equal(t, f.target.ID, *bans[1].UserID)
	assert.Equal(t, *f.target.DiscordName, *bans[1].DiscordName)
}

// A banned player who deleted their account and signed in again shows their new account.
func TestListHostBans_RecreatedAccountShowsCurrentProfile(t *testing.T) {
	f := newBanFixture(t)
	_, err := f.banByName(t)
	require.NoError(t, err)
	_, err = f.tx.Exec(f.ctx, `DELETE FROM users WHERE id = $1`, f.target.ID)
	require.NoError(t, err)
	recreated := uuid.New()
	_, err = f.tx.Exec(f.ctx, `INSERT INTO users (id, created_at, updated_at, discord_id, discord_name, display_name) VALUES ($1, NOW(), NOW(), $2, $3, 'Back Again')`,
		recreated, *f.target.DiscordID, *f.target.DiscordName)
	require.NoError(t, err)

	bans, _, _, err := f.s.ListHostBans(f.ctx, f.host.ID, "")
	require.NoError(t, err)
	require.Len(t, bans, 1)
	require.NotNil(t, bans[0].UserID)
	assert.Equal(t, recreated, *bans[0].UserID)
	assert.Equal(t, "Back Again", *bans[0].DisplayName)
}

// Pages of 20, fetched with the opaque cursor, cover every ban exactly once.
func TestListHostBans_Pagination(t *testing.T) {
	f := newBanFixture(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	want := make([]uuid.UUID, 0, 21)
	for i := 0; i < 21; i++ {
		// Two bans share each timestamp so the id tiebreaker is exercised.
		want = append(want, f.insertBan(t, f.host.ID, nil, fmt.Sprintf("page-%d-%s", i, uuid.NewString()), now.Add(-time.Duration(i/2)*time.Minute)))
	}

	first, hasMore, next, err := f.s.ListHostBans(f.ctx, f.host.ID, "")
	require.NoError(t, err)
	assert.Len(t, first, 20)
	assert.True(t, hasMore)
	require.NotEmpty(t, next)

	second, hasMore, next2, err := f.s.ListHostBans(f.ctx, f.host.ID, next)
	require.NoError(t, err)
	assert.Len(t, second, 1)
	assert.False(t, hasMore)
	assert.Empty(t, next2)

	got := make([]uuid.UUID, 0, 21)
	for _, b := range append(first, second...) {
		got = append(got, b.ID)
	}
	assert.ElementsMatch(t, want, got)
}

func TestListHostBans_InvalidCursor(t *testing.T) {
	f := newBanFixture(t)
	for _, cursor := range []string{"not-base64!", "bm90LWpzb24", "e30"} { // garbage, "not-json", "{}"
		_, _, _, err := f.s.ListHostBans(f.ctx, f.host.ID, cursor)
		require.ErrorIs(t, err, store.ErrInvalidCursor, cursor)
	}
}

// Unbanning removes only that ban, lets the player register again, and leaves removed
// registrations removed.
func TestDeleteHostBan_LiftsBan(t *testing.T) {
	f := newBanFixture(t)
	groupID, events := f.series(t, f.host.ID, "Mine", 24*time.Hour)
	f.register(t, events[0], f.target.ID, false, false)
	_, err := f.banByName(t)
	require.NoError(t, err)
	other := createTestUser(t, f.ctx, f.s)
	otherBan := f.insertBan(t, f.host.ID, &other.ID, *other.DiscordID, time.Now().UTC())
	bans, _, _, err := f.s.ListHostBans(f.ctx, f.host.ID, "")
	require.NoError(t, err)
	var targetBan uuid.UUID
	for _, b := range bans {
		if b.ID != otherBan {
			targetBan = b.ID
		}
	}

	require.NoError(t, f.s.DeleteHostBan(f.ctx, f.host.ID, targetBan))

	bans, _, _, err = f.s.ListHostBans(f.ctx, f.host.ID, "")
	require.NoError(t, err)
	require.Len(t, bans, 1)
	assert.Equal(t, otherBan, bans[0].ID)
	assert.False(t, f.registrationExists(t, events[0], f.target.ID), "unbanning doesn't restore registrations")
	require.NoError(t, f.s.UpsertRegistrationForEvent(f.ctx, events[0], f.target.ID, false, false, nil))
	require.NoError(t, f.s.UpsertRegistrationsForGroup(f.ctx, groupID, f.target.ID,
		[]store.RegistrationUpsertItem{{EventID: events[0]}}, nil))
}

// Unknown bans, already-lifted bans and another host's bans all read as not found and change nothing.
func TestDeleteHostBan_NotFound(t *testing.T) {
	f := newBanFixture(t)
	otherHost := createTestUser(t, f.ctx, f.s)
	theirBan := f.insertBan(t, otherHost.ID, &f.target.ID, *f.target.DiscordID, time.Now().UTC())
	myBan := f.insertBan(t, f.host.ID, &f.target.ID, *f.target.DiscordID, time.Now().UTC())
	require.NoError(t, f.s.DeleteHostBan(f.ctx, f.host.ID, myBan))

	for name, banID := range map[string]uuid.UUID{"unknown": uuid.New(), "already lifted": myBan, "another host's": theirBan} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, f.s.DeleteHostBan(f.ctx, f.host.ID, banID), store.ErrHostBanNotFound)
		})
	}
	theirs, _, _, err := f.s.ListHostBans(f.ctx, otherHost.ID, "")
	require.NoError(t, err)
	assert.Len(t, theirs, 1)
}
