package model_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/KatieSuth/MatchmakerAPI/internal/db"
	"github.com/KatieSuth/MatchmakerAPI/internal/model"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// banRow builds an upcoming-registration row; lobby/team nil means unplaced, team nil with a
// lobby means sub.
func banRow(groupID uuid.UUID, name string, gameNumber int32, started bool, lobbyID *uuid.UUID, team *int32) db.ListHostUpcomingRegistrationsForUserRow {
	return db.ListHostUpcomingRegistrationsForUserRow{
		EventID:      uuid.New(),
		GroupID:      groupID,
		GroupName:    name,
		StartTime:    time.Now().Add(time.Hour),
		GameModeID:   uuid.New(),
		GameNumber:   gameNumber,
		GroupStarted: started,
		LobbyID:      lobbyID,
		TeamNumber:   team,
	}
}

func TestBuildBanImpact_NilRowsIsEmptyAndUnblocked(t *testing.T) {
	impact := model.BuildBanImpact(nil, uuid.New())
	require.NotNil(t, impact.Groups)
	assert.Empty(t, impact.Groups)
	assert.False(t, impact.Blocked)

	raw, err := json.Marshal(impact)
	require.NoError(t, err)
	assert.JSONEq(t, `{"groups":[],"blocked":false}`, string(raw))
}

func TestBuildBanImpact_UnplacedAndSubDoNotTouchTeams(t *testing.T) {
	groupID := uuid.New()
	lobbyID := uuid.New()
	impact := model.BuildBanImpact([]db.ListHostUpcomingRegistrationsForUserRow{
		banRow(groupID, "Series", 1, false, nil, nil),
		banRow(groupID, "Series", 2, false, &lobbyID, nil),
	}, uuid.New())

	require.Len(t, impact.Groups, 1)
	g := impact.Groups[0]
	assert.Equal(t, groupID, g.GroupID)
	assert.Equal(t, "Series", g.Name)
	assert.False(t, g.IsCurrentGroup)
	assert.Equal(t, 2, g.RegistrationCount)
	assert.False(t, g.TeamsWillBeDeleted)
	assert.False(t, g.BlockedByTeam)
	assert.Empty(t, g.BlockingGameNumbers)
	assert.False(t, impact.Blocked)
}

func TestBuildBanImpact_TeamInUnstartedSeriesDeletesTeams(t *testing.T) {
	groupID := uuid.New()
	lobbyID := uuid.New()
	team := int32(1)
	impact := model.BuildBanImpact([]db.ListHostUpcomingRegistrationsForUserRow{
		banRow(groupID, "Series", 1, false, &lobbyID, &team),
	}, groupID)

	require.Len(t, impact.Groups, 1)
	assert.True(t, impact.Groups[0].IsCurrentGroup)
	assert.True(t, impact.Groups[0].TeamsWillBeDeleted)
	assert.False(t, impact.Groups[0].BlockedByTeam)
	assert.False(t, impact.Blocked)
}

func TestBuildBanImpact_TeamInStartedSeriesBlocks(t *testing.T) {
	groupID := uuid.New()
	lobbyA, lobbyB := uuid.New(), uuid.New()
	team := int32(2)
	impact := model.BuildBanImpact([]db.ListHostUpcomingRegistrationsForUserRow{
		banRow(groupID, "Series", 2, true, &lobbyA, &team),
		banRow(groupID, "Series", 3, true, &lobbyB, &team),
	}, uuid.New())

	require.Len(t, impact.Groups, 1)
	g := impact.Groups[0]
	assert.True(t, g.BlockedByTeam)
	assert.False(t, g.TeamsWillBeDeleted)
	assert.Equal(t, []int{2, 3}, g.BlockingGameNumbers)
	assert.True(t, impact.Blocked)
}

func TestBuildBanImpact_GroupsMultipleSeriesInOrder(t *testing.T) {
	first, second, third := uuid.New(), uuid.New(), uuid.New()
	lobbyID := uuid.New()
	team := int32(1)
	impact := model.BuildBanImpact([]db.ListHostUpcomingRegistrationsForUserRow{
		banRow(first, "First", 1, false, nil, nil),
		banRow(second, "Second", 1, false, &lobbyID, &team),
		banRow(first, "First", 2, false, nil, nil),
		banRow(third, "Third", 2, true, &lobbyID, &team),
	}, second)

	require.Len(t, impact.Groups, 3)
	assert.Equal(t, []uuid.UUID{first, second, third}, []uuid.UUID{impact.Groups[0].GroupID, impact.Groups[1].GroupID, impact.Groups[2].GroupID})
	assert.Equal(t, 2, impact.Groups[0].RegistrationCount)
	assert.False(t, impact.Groups[0].IsCurrentGroup)
	assert.True(t, impact.Groups[1].IsCurrentGroup)
	assert.True(t, impact.Groups[1].TeamsWillBeDeleted)
	assert.True(t, impact.Groups[2].BlockedByTeam)
	assert.True(t, impact.Blocked)
}

func TestBuildBanImpact_JSONTags(t *testing.T) {
	groupID := uuid.New()
	impact := model.BuildBanImpact([]db.ListHostUpcomingRegistrationsForUserRow{
		banRow(groupID, "Series", 1, false, nil, nil),
	}, groupID)

	raw, err := json.Marshal(impact)
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(raw, &decoded))
	group := decoded["groups"].([]any)[0].(map[string]any)
	for _, key := range []string{"group_id", "name", "is_current_group", "registration_count", "teams_will_be_deleted", "blocked_by_team", "blocking_game_numbers"} {
		assert.Contains(t, group, key)
	}
	assert.Equal(t, []any{}, group["blocking_game_numbers"])
}
