package handler_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KatieSuth/MatchmakerAPI/internal/lobbyjoin"
	"github.com/KatieSuth/MatchmakerAPI/internal/matchmaking"
	"github.com/KatieSuth/MatchmakerAPI/internal/model"
	"github.com/KatieSuth/MatchmakerAPI/internal/store"
	"github.com/KatieSuth/MatchmakerAPI/internal/test_util"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const validCreateEventBody = `{
  "game_mode_id": "%s",
  "region": "AMER",
  "start_time": "%s",
  "sub_min": 0,
  "games_to_run": 3,
  "registration_open": true
}`

func startTimeHoursFromNow(h int) string {
	return time.Now().UTC().Add(time.Duration(h) * time.Hour).Truncate(time.Second).Format(time.RFC3339)
}

func TestCreateEventHandler_Unauthorized(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestCreateEventHandler_InvalidUserID(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	c.Set("userID", "not-a-uuid")
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestCreateEventHandler_BadJSON(t *testing.T) {
	userID := uuid.New()
	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader("not-json"))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCreateEventHandler_ValidationFailure(t *testing.T) {
	userID := uuid.New()
	gameModeID := uuid.New()
	body := `{
	  "game_mode_id": "` + gameModeID.String() + `",
	  "region": "",
	  "start_time": "2026-04-20T18:00:00Z",
	  "sub_min": 0,
	  "games_to_run": 0,
	  "registration_open": true
	}`

	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCreateEventHandler_StoreError(t *testing.T) {
	userID := uuid.New()
	gameModeID := uuid.New()
	body := sprintf(validCreateEventBody, gameModeID.String(), startTimeHoursFromNow(48))

	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	ms := &store.MockStore{
		CreateEventGroupWithEventsFn: func(_ context.Context, _ uuid.UUID, _ uuid.UUID, _ int32, _ bool, _ string, _ string, _ string, _ time.Time, _ int32, _ []model.DiscordGuild, _ store.NoShowPolicy) (uuid.UUID, error) {
			return uuid.Nil, errors.New("db exploded")
		},
	}
	h := newTestHandler(t, ms, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestCreateEventHandler_GameModeNotFound(t *testing.T) {
	userID := uuid.New()
	gameModeID := uuid.New()
	body := sprintf(validCreateEventBody, gameModeID.String(), startTimeHoursFromNow(48))

	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	ms := &store.MockStore{
		CreateEventGroupWithEventsFn: func(_ context.Context, _ uuid.UUID, _ uuid.UUID, _ int32, _ bool, _ string, _ string, _ string, _ time.Time, _ int32, _ []model.DiscordGuild, _ store.NoShowPolicy) (uuid.UUID, error) {
			return uuid.Nil, pgx.ErrNoRows
		},
	}
	h := newTestHandler(t, ms, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCreateEventHandler_GamesToRunZero(t *testing.T) {
	userID := uuid.New()
	gameModeID := uuid.New()
	body := `{
	  "game_mode_id": "` + gameModeID.String() + `",
	  "region": "AMER",
	  "start_time": "` + startTimeHoursFromNow(48) + `",
	  "sub_min": 0,
	  "games_to_run": 0,
	  "registration_open": true
	}`

	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCreateEventHandler_SubMinNegative(t *testing.T) {
	userID := uuid.New()
	gameModeID := uuid.New()
	body := `{
	  "game_mode_id": "` + gameModeID.String() + `",
	  "region": "AMER",
	  "start_time": "` + startTimeHoursFromNow(48) + `",
	  "sub_min": -1,
	  "games_to_run": 3,
	  "registration_open": true
	}`

	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCreateEventHandler_StartTimeInPast(t *testing.T) {
	userID := uuid.New()
	gameModeID := uuid.New()
	body := `{
	  "game_mode_id": "` + gameModeID.String() + `",
	  "region": "AMER",
	  "start_time": "2000-01-01T00:00:00Z",
	  "sub_min": 0,
	  "games_to_run": 3,
	  "registration_open": true
	}`

	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCreateEventHandler_Success(t *testing.T) {
	userID := uuid.New()
	gameModeID := uuid.New()
	groupID := uuid.New()
	startAt := startTimeHoursFromNow(48)
	body := sprintf(validCreateEventBody, gameModeID.String(), startAt)

	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	ms := &store.MockStore{
		CreateEventGroupWithEventsFn: func(_ context.Context, inUserID, inGameModeID uuid.UUID, subMin int32, registrationOpen bool, region string, sortLogic string, name string, startTime time.Time, gamesToRun int32, discordGuilds []model.DiscordGuild, _ store.NoShowPolicy) (uuid.UUID, error) {
			assert.Equal(t, userID, inUserID)
			assert.Equal(t, gameModeID, inGameModeID)
			assert.Equal(t, int32(0), subMin)
			assert.True(t, registrationOpen)
			assert.Equal(t, "AMER", region)
			assert.Equal(t, "balanced", sortLogic)
			assert.Equal(t, "", name)
			assert.Equal(t, int32(3), gamesToRun)
			want, err := time.Parse(time.RFC3339, startAt)
			require.NoError(t, err)
			assert.Equal(t, want.UTC().Format(time.RFC3339), startTime.UTC().Format(time.RFC3339))
			return groupID, nil
		},
	}
	h := newTestHandler(t, ms, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusCreated, w.Code)

	type response struct {
		GroupID string `json:"group_id"`
	}
	got := test_util.DecodeJSON[response](t, w)
	require.Equal(t, groupID.String(), got.GroupID)
}

func TestCreateEventHandler_NameTooLong(t *testing.T) {
	userID := uuid.New()
	gameModeID := uuid.New()
	longName := strings.Repeat("a", 51)
	body := `{
	  "game_mode_id": "` + gameModeID.String() + `",
	  "region": "AMER",
	  "start_time": "` + startTimeHoursFromNow(48) + `",
	  "sub_min": 0,
	  "games_to_run": 3,
	  "registration_open": true,
	  "name": "` + longName + `"
	}`

	storeCalled := false
	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{
		CreateEventGroupWithEventsFn: func(_ context.Context, _ uuid.UUID, _ uuid.UUID, _ int32, _ bool, _ string, _ string, _ string, _ time.Time, _ int32, _ []model.DiscordGuild, _ store.NoShowPolicy) (uuid.UUID, error) {
			storeCalled = true
			return uuid.Nil, nil
		},
	}, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.False(t, storeCalled, "store must not be called when name is too long")
}

func TestCreateEventHandler_NameInvalidChars(t *testing.T) {
	userID := uuid.New()
	gameModeID := uuid.New()
	body := `{
	  "game_mode_id": "` + gameModeID.String() + `",
	  "region": "AMER",
	  "start_time": "` + startTimeHoursFromNow(48) + `",
	  "sub_min": 0,
	  "games_to_run": 3,
	  "registration_open": true,
	  "name": "bad\nname"
	}`

	storeCalled := false
	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{
		CreateEventGroupWithEventsFn: func(_ context.Context, _ uuid.UUID, _ uuid.UUID, _ int32, _ bool, _ string, _ string, _ string, _ time.Time, _ int32, _ []model.DiscordGuild, _ store.NoShowPolicy) (uuid.UUID, error) {
			storeCalled = true
			return uuid.Nil, nil
		},
	}, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.False(t, storeCalled)
}

func TestCreateEventHandler_NameRejectsHTML(t *testing.T) {
	userID := uuid.New()
	gameModeID := uuid.New()
	body := `{
	  "game_mode_id": "` + gameModeID.String() + `",
	  "region": "AMER",
	  "start_time": "` + startTimeHoursFromNow(48) + `",
	  "sub_min": 0,
	  "games_to_run": 3,
	  "registration_open": true,
	  "name": "<script>alert(1)</script>"
	}`

	storeCalled := false
	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{
		CreateEventGroupWithEventsFn: func(_ context.Context, _ uuid.UUID, _ uuid.UUID, _ int32, _ bool, _ string, _ string, _ string, _ time.Time, _ int32, _ []model.DiscordGuild, _ store.NoShowPolicy) (uuid.UUID, error) {
			storeCalled = true
			return uuid.Nil, nil
		},
	}, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.False(t, storeCalled)
}

func TestCreateEventHandler_SortLogicInvalid(t *testing.T) {
	userID := uuid.New()
	gameModeID := uuid.New()
	body := `{
	  "game_mode_id": "` + gameModeID.String() + `",
	  "region": "AMER",
	  "start_time": "` + startTimeHoursFromNow(48) + `",
	  "sub_min": 0,
	  "games_to_run": 3,
	  "registration_open": true,
	  "sort_logic": "x"
	}`

	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCreateEventHandler_SortLogicDefaultsToBalanced(t *testing.T) {
	userID := uuid.New()
	gameModeID := uuid.New()
	groupID := uuid.New()
	startAt := startTimeHoursFromNow(48)
	body := `{
	  "game_mode_id": "` + gameModeID.String() + `",
	  "region": "AMER",
	  "start_time": "` + startAt + `",
	  "sub_min": 0,
	  "games_to_run": 3,
	  "registration_open": true
	}`

	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	ms := &store.MockStore{
		CreateEventGroupWithEventsFn: func(_ context.Context, _, _ uuid.UUID, _ int32, _ bool, _ string, sortLogic string, _ string, _ time.Time, _ int32, _ []model.DiscordGuild, _ store.NoShowPolicy) (uuid.UUID, error) {
			assert.Equal(t, "balanced", sortLogic)
			return groupID, nil
		},
	}
	h := newTestHandler(t, ms, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusCreated, w.Code)
}

func TestCreateEventHandler_InvalidGameModeID(t *testing.T) {
	userID := uuid.New()
	body := `{
	  "game_mode_id": "not-a-uuid",
	  "region": "AMER",
	  "start_time": "` + startTimeHoursFromNow(48) + `",
	  "sub_min": 0,
	  "games_to_run": 3,
	  "registration_open": true
	}`

	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCreateEventHandler_InvalidStartTime(t *testing.T) {
	userID := uuid.New()
	gameModeID := uuid.New()
	body := `{
	  "game_mode_id": "` + gameModeID.String() + `",
	  "region": "AMER",
	  "start_time": "not-a-time",
	  "sub_min": 0,
	  "games_to_run": 3,
	  "registration_open": true
	}`

	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCreateEventHandler_StoreInvalidSortLogic(t *testing.T) {
	userID := uuid.New()
	gameModeID := uuid.New()
	body := sprintf(validCreateEventBody, gameModeID.String(), startTimeHoursFromNow(48))

	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	ms := &store.MockStore{
		CreateEventGroupWithEventsFn: func(_ context.Context, _ uuid.UUID, _ uuid.UUID, _ int32, _ bool, _ string, _ string, _ string, _ time.Time, _ int32, _ []model.DiscordGuild, _ store.NoShowPolicy) (uuid.UUID, error) {
			return uuid.Nil, store.ErrInvalidSortLogic
		},
	}
	h := newTestHandler(t, ms, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCreateEventHandler_UserIDAsUUID(t *testing.T) {
	userID := uuid.New()
	gameModeID := uuid.New()
	groupID := uuid.New()
	body := sprintf(validCreateEventBody, gameModeID.String(), startTimeHoursFromNow(48))

	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserID(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	ms := &store.MockStore{
		CreateEventGroupWithEventsFn: func(_ context.Context, inUserID, _ uuid.UUID, _ int32, _ bool, _ string, _ string, _ string, _ time.Time, _ int32, _ []model.DiscordGuild, _ store.NoShowPolicy) (uuid.UUID, error) {
			assert.Equal(t, userID, inUserID)
			return groupID, nil
		},
	}
	h := newTestHandler(t, ms, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusCreated, w.Code)
}

func TestCreateEventHandler_UnexpectedUserIDType(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	c.Set("userID", 42)
	c.Request.Body = io.NopCloser(strings.NewReader("{}"))
	c.Request.Header.Set("Content-Type", "application/json")

	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestCreateEventHandler_SortLogicRanked(t *testing.T) {
	userID := uuid.New()
	gameModeID := uuid.New()
	groupID := uuid.New()
	startAt := startTimeHoursFromNow(48)
	body := `{
	  "game_mode_id": "` + gameModeID.String() + `",
	  "region": "AMER",
	  "start_time": "` + startAt + `",
	  "sub_min": 0,
	  "games_to_run": 3,
	  "registration_open": true,
	  "sort_logic": "ranked"
	}`

	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, userID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	ms := &store.MockStore{
		CreateEventGroupWithEventsFn: func(_ context.Context, _, _ uuid.UUID, _ int32, _ bool, _ string, sortLogic string, _ string, _ time.Time, _ int32, _ []model.DiscordGuild, _ store.NoShowPolicy) (uuid.UUID, error) {
			assert.Equal(t, "ranked", sortLogic)
			return groupID, nil
		},
	}
	h := newTestHandler(t, ms, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusCreated, w.Code)
}

func TestUpdateEventGroupSettingsHandler_SortLogicInvalid(t *testing.T) {
	gid := uuid.New()
	uid := uuid.New()
	c, w := test_util.NewGinContext(http.MethodPatch, "/events/x")
	test_util.WithUserIDString(c, uid)
	c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"region":"AMER","sub_min":1,"sort_logic":"bogus","registration_open":true}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.UpdateEventGroupSettingsHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func sprintf(format string, args ...interface{}) string {
	return strings.TrimSpace(fmt.Sprintf(format, args...))
}

func TestGetEventGroupHandler_Unauthorized(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodGet, "/events/x")
	c.Params = gin.Params{{Key: "groupId", Value: uuid.NewString()}}
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.GetEventGroupHandler(c)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestGetEventGroupHandler_InvalidGroupID(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodGet, "/events/bad")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: "not-uuid"}}
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.GetEventGroupHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestGetEventGroupHandler_NotFound(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodGet, "/events/x")
	gid := uuid.New()
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
	h := newTestHandler(t, &store.MockStore{
		GetEventGroupDetailFn: func(_ context.Context, inGroup, _ uuid.UUID) (model.EventGroupDetail, error) {
			assert.Equal(t, gid, inGroup)
			return model.EventGroupDetail{}, pgx.ErrNoRows
		},
	}, nil, "")
	h.GetEventGroupHandler(c)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestGetEventGroupHandler_StoreError(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodGet, "/events/x")
	gid := uuid.New()
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
	h := newTestHandler(t, &store.MockStore{
		GetEventGroupDetailFn: func(_ context.Context, _, _ uuid.UUID) (model.EventGroupDetail, error) {
			return model.EventGroupDetail{}, errors.New("db error")
		},
	}, nil, "")
	h.GetEventGroupHandler(c)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestGetEventGroupHandler_Success(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodGet, "/events/x")
	gid := uuid.New()
	viewer := uuid.New()
	test_util.WithUserIDString(c, viewer)
	c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
	detail := model.EventGroupDetail{ID: gid, Region: "AMER"}
	h := newTestHandler(t, &store.MockStore{
		GetEventGroupDetailFn: func(_ context.Context, inGroup, inViewer uuid.UUID) (model.EventGroupDetail, error) {
			assert.Equal(t, gid, inGroup)
			assert.Equal(t, viewer, inViewer)
			return detail, nil
		},
	}, nil, "")
	h.GetEventGroupHandler(c)
	assert.Equal(t, http.StatusOK, w.Code)
	got := test_util.DecodeJSON[model.EventGroupDetail](t, w)
	assert.Equal(t, gid, got.ID)
	assert.Equal(t, "AMER", got.Region)
}

func TestUpdateEventGroupSettingsHandler_Unauthorized(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodPatch, "/events/x")
	c.Params = gin.Params{{Key: "groupId", Value: uuid.NewString()}}
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.UpdateEventGroupSettingsHandler(c)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestUpdateEventGroupSettingsHandler_InvalidGroupID(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodPatch, "/events/x")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: "bad"}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"region":"AMER","sub_min":0,"sort_logic":"balanced","registration_open":false}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.UpdateEventGroupSettingsHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUpdateEventGroupSettingsHandler_BadJSON(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodPatch, "/events/x")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: uuid.NewString()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.UpdateEventGroupSettingsHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUpdateEventGroupSettingsHandler_StoreErrors(t *testing.T) {
	gid := uuid.New()
	uid := uuid.New()
	evID := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	modeID := uuid.MustParse("aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee")
	body := `{"region":"AMER","sub_min":1,"sort_logic":"balanced","registration_open":true,"events":[{"event_id":"22222222-2222-2222-2222-222222222222","start_time":"2099-06-01T12:00:00Z","game_mode_id":"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"}]}`

	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"forbidden", store.ErrForbidden, http.StatusForbidden},
		{"invalid sub_min", store.ErrInvalidSubMin, http.StatusBadRequest},
		{"invalid sort_logic", store.ErrInvalidSortLogic, http.StatusBadRequest},
		{"open registration teams", store.ErrOpenRegistrationTeams, http.StatusBadRequest},
		{"game mode not found", store.ErrGameModeNotFound, http.StatusBadRequest},
		{"game mode wrong game", store.ErrGameModeWrongGame, http.StatusBadRequest},
		{"invalid events payload", store.ErrInvalidGroupEvents, http.StatusBadRequest},
		{"start in past", store.ErrEventStartInPast, http.StatusBadRequest},
		{"invalid no-show threshold", store.ErrInvalidNoShowThreshold, http.StatusBadRequest},
		{"not found", pgx.ErrNoRows, http.StatusNotFound},
		{"other", errors.New("fail"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, w := test_util.NewGinContext(http.MethodPatch, "/events/x")
			test_util.WithUserIDString(c, uid)
			c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
			c.Request.Body = io.NopCloser(strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			h := newTestHandler(t, &store.MockStore{
				UpdateEventGroupSettingsFn: func(_ context.Context, inG, inO uuid.UUID, _ string, _ int32, _ string, _ bool, _ string, updates []store.GroupEventUpdate, discordGuilds []model.DiscordGuild, _ *store.NoShowPolicy) error {
					assert.Equal(t, gid, inG)
					assert.Equal(t, uid, inO)
					require.Len(t, updates, 1)
					assert.Equal(t, evID, updates[0].EventID)
					assert.Equal(t, modeID, updates[0].GameModeID)
					return tc.err
				},
			}, nil, "")
			h.UpdateEventGroupSettingsHandler(c)
			assert.Equal(t, tc.status, w.Code, tc.name)
		})
	}
}

func TestUpdateEventGroupSettingsHandler_Success(t *testing.T) {
	gid := uuid.New()
	uid := uuid.New()
	evID := uuid.MustParse("33333333-3333-3333-3333-333333333333")
	modeID := uuid.MustParse("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb")
	c, _ := test_util.NewGinContext(http.MethodPatch, "/events/x")
	test_util.WithUserIDString(c, uid)
	c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"region":"EU","sub_min":2,"sort_logic":"ranked","registration_open":false,"events":[{"event_id":"33333333-3333-3333-3333-333333333333","start_time":"2099-03-01T15:30:00Z","game_mode_id":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"}]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{
		UpdateEventGroupSettingsFn: func(_ context.Context, inG, inO uuid.UUID, region string, sub int32, sortLogic string, registrationOpen bool, name string, updates []store.GroupEventUpdate, discordGuilds []model.DiscordGuild, _ *store.NoShowPolicy) error {
			assert.Equal(t, "EU", region)
			assert.Equal(t, int32(2), sub)
			assert.Equal(t, "ranked", sortLogic)
			assert.False(t, registrationOpen)
			assert.Equal(t, "", name)
			require.Len(t, updates, 1)
			assert.Equal(t, evID, updates[0].EventID)
			assert.Equal(t, modeID, updates[0].GameModeID)
			return nil
		},
	}, nil, "")
	h.UpdateEventGroupSettingsHandler(c)
	assert.Equal(t, http.StatusNoContent, c.Writer.Status())
}

// createEventWithNoShowsContext builds a valid POST /events request with extra JSON fields appended.
func createEventWithNoShowsContext(t *testing.T, extra string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	body := `{"game_mode_id":"` + uuid.NewString() + `","region":"AMER","start_time":"` + startTimeHoursFromNow(48) + `","sub_min":0,"games_to_run":1,"registration_open":true` + extra + `}`
	c, w := test_util.NewGinContext(http.MethodPost, "/events")
	test_util.WithUserIDString(c, uuid.New())
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	return c, w
}

func TestCreateEventHandler_NoShowPolicy(t *testing.T) {
	cases := []struct {
		name   string
		extra  string
		status int
		want   store.NoShowPolicy
	}{
		{"omitted is off", ``, http.StatusCreated, store.NoShowPolicy{}},
		{"enabled with threshold", `,"deprioritize_noshows":true,"max_noshows":3`, http.StatusCreated, store.NoShowPolicy{Enabled: true, Threshold: 3}},
		{"disabled ignores bad threshold", `,"deprioritize_noshows":false,"max_noshows":-2`, http.StatusCreated, store.NoShowPolicy{}},
		{"enabled missing threshold", `,"deprioritize_noshows":true`, http.StatusBadRequest, store.NoShowPolicy{}},
		{"enabled zero threshold", `,"deprioritize_noshows":true,"max_noshows":0`, http.StatusBadRequest, store.NoShowPolicy{}},
		{"enabled non-integer threshold", `,"deprioritize_noshows":true,"max_noshows":2.5`, http.StatusBadRequest, store.NoShowPolicy{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureSlog(t)
			c, w := createEventWithNoShowsContext(t, tc.extra)
			called := false
			h := newTestHandler(t, &store.MockStore{
				CreateEventGroupWithEventsFn: func(_ context.Context, _, _ uuid.UUID, _ int32, _ bool, _, _, _ string, _ time.Time, _ int32, _ []model.DiscordGuild, policy store.NoShowPolicy) (uuid.UUID, error) {
					called = true
					assert.Equal(t, tc.want, policy)
					return uuid.New(), nil
				},
			}, nil, "")
			h.CreateEventHandler(c)
			assert.Equal(t, tc.status, w.Code)
			assert.Equal(t, tc.status == http.StatusCreated, called)
			if tc.status == http.StatusBadRequest {
				assert.True(t, logs.hasLevel(slog.LevelWarn))
			}
		})
	}
}

func TestCreateEventHandler_NoShowThresholdMessage(t *testing.T) {
	c, w := createEventWithNoShowsContext(t, `,"deprioritize_noshows":true,"max_noshows":0`)
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.CreateEventHandler(c)
	require.Equal(t, http.StatusBadRequest, w.Code)
	assert.JSONEq(t, `{"status":"error","message":"Absence limit must be a whole number greater than 0"}`, w.Body.String())
}

func TestCreateEventHandler_StoreRejectsNoShowThreshold(t *testing.T) {
	c, w := createEventWithNoShowsContext(t, `,"deprioritize_noshows":true,"max_noshows":3`)
	h := newTestHandler(t, &store.MockStore{
		CreateEventGroupWithEventsFn: func(_ context.Context, _, _ uuid.UUID, _ int32, _ bool, _, _, _ string, _ time.Time, _ int32, _ []model.DiscordGuild, _ store.NoShowPolicy) (uuid.UUID, error) {
			return uuid.Nil, store.ErrInvalidNoShowThreshold
		},
	}, nil, "")
	h.CreateEventHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUpdateEventGroupSettingsHandler_NoShowPolicy(t *testing.T) {
	base := `{"region":"AMER","sub_min":0,"sort_logic":"balanced","registration_open":false,"events":[{"event_id":"` + uuid.NewString() + `","start_time":"2099-06-01T12:00:00Z","game_mode_id":"` + uuid.NewString() + `"}]`
	cases := []struct {
		name   string
		extra  string
		status int
		want   *store.NoShowPolicy
	}{
		{"omitted keeps stored", ``, http.StatusNoContent, nil},
		{"threshold without toggle keeps stored", `,"max_noshows":0`, http.StatusNoContent, nil},
		{"enabled", `,"deprioritize_noshows":true,"max_noshows":4`, http.StatusNoContent, &store.NoShowPolicy{Enabled: true, Threshold: 4}},
		{"disabled with any threshold", `,"deprioritize_noshows":false,"max_noshows":-1`, http.StatusNoContent, &store.NoShowPolicy{}},
		{"enabled missing threshold", `,"deprioritize_noshows":true`, http.StatusBadRequest, nil},
		{"enabled zero threshold", `,"deprioritize_noshows":true,"max_noshows":0`, http.StatusBadRequest, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := test_util.NewGinContext(http.MethodPatch, "/events/x")
			test_util.WithUserIDString(c, uuid.New())
			c.Params = gin.Params{{Key: "groupId", Value: uuid.NewString()}}
			c.Request.Body = io.NopCloser(strings.NewReader(base + tc.extra + `}`))
			c.Request.Header.Set("Content-Type", "application/json")
			called := false
			h := newTestHandler(t, &store.MockStore{
				UpdateEventGroupSettingsFn: func(_ context.Context, _, _ uuid.UUID, _ string, _ int32, _ string, _ bool, _ string, _ []store.GroupEventUpdate, _ []model.DiscordGuild, policy *store.NoShowPolicy) error {
					called = true
					assert.Equal(t, tc.want, policy)
					return nil
				},
			}, nil, "")
			h.UpdateEventGroupSettingsHandler(c)
			assert.Equal(t, tc.status, c.Writer.Status())
			assert.Equal(t, tc.status == http.StatusNoContent, called)
		})
	}
}

func TestUpdateEventGroupSettingsHandler_NameTooLong(t *testing.T) {
	gid := uuid.New()
	uid := uuid.New()
	longName := strings.Repeat("a", 51)
	storeCalled := false
	c, w := test_util.NewGinContext(http.MethodPatch, "/events/x")
	test_util.WithUserIDString(c, uid)
	c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"region":"EU","sub_min":2,"sort_logic":"ranked","registration_open":false,"name":"` + longName + `","events":[{"event_id":"33333333-3333-3333-3333-333333333333","start_time":"2099-03-01T15:30:00Z","game_mode_id":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"}]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{
		UpdateEventGroupSettingsFn: func(_ context.Context, _ uuid.UUID, _ uuid.UUID, _ string, _ int32, _ string, _ bool, _ string, _ []store.GroupEventUpdate, _ []model.DiscordGuild, _ *store.NoShowPolicy) error {
			storeCalled = true
			return nil
		},
	}, nil, "")
	h.UpdateEventGroupSettingsHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.False(t, storeCalled, "store must not be called when name is too long")
}

func TestUpdateEventGroupSettingsHandler_NameInvalidChars(t *testing.T) {
	gid := uuid.New()
	uid := uuid.New()
	storeCalled := false
	c, w := test_util.NewGinContext(http.MethodPatch, "/events/x")
	test_util.WithUserIDString(c, uid)
	c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"region":"EU","sub_min":2,"sort_logic":"ranked","registration_open":false,"name":"A < B >","events":[{"event_id":"33333333-3333-3333-3333-333333333333","start_time":"2099-03-01T15:30:00Z","game_mode_id":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"}]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{
		UpdateEventGroupSettingsFn: func(_ context.Context, _ uuid.UUID, _ uuid.UUID, _ string, _ int32, _ string, _ bool, _ string, _ []store.GroupEventUpdate, _ []model.DiscordGuild, _ *store.NoShowPolicy) error {
			storeCalled = true
			return nil
		},
	}, nil, "")
	h.UpdateEventGroupSettingsHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.False(t, storeCalled, "store must not be called when name has invalid characters")
}

func TestUpdateEventGroupSettingsHandler_InvalidEventID(t *testing.T) {
	gid := uuid.New()
	c, w := test_util.NewGinContext(http.MethodPatch, "/events/x")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"region":"AMER","sub_min":1,"sort_logic":"balanced","registration_open":true,"events":[{"event_id":"not-a-uuid","start_time":"2099-01-01T12:00:00Z","game_mode_id":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"}]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.UpdateEventGroupSettingsHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUpdateEventGroupSettingsHandler_InvalidEventIDNilUUID(t *testing.T) {
	gid := uuid.New()
	c, w := test_util.NewGinContext(http.MethodPatch, "/events/x")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"region":"AMER","sub_min":1,"sort_logic":"balanced","registration_open":true,"events":[{"event_id":"00000000-0000-0000-0000-000000000000","start_time":"2099-01-01T12:00:00Z","game_mode_id":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"}]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.UpdateEventGroupSettingsHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUpdateEventGroupSettingsHandler_InvalidStartTime(t *testing.T) {
	gid := uuid.New()
	c, w := test_util.NewGinContext(http.MethodPatch, "/events/x")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"region":"AMER","sub_min":1,"sort_logic":"balanced","registration_open":true,"events":[{"event_id":"44444444-4444-4444-4444-444444444444","start_time":"not-a-time","game_mode_id":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"}]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.UpdateEventGroupSettingsHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUpdateEventGroupSettingsHandler_MissingRegistrationOpen(t *testing.T) {
	gid := uuid.New()
	c, w := test_util.NewGinContext(http.MethodPatch, "/events/x")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"region":"AMER","sub_min":1,"sort_logic":"balanced"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.UpdateEventGroupSettingsHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUpdateEventGroupSettingsHandler_InvalidGameModeID(t *testing.T) {
	gid := uuid.New()
	c, w := test_util.NewGinContext(http.MethodPatch, "/events/x")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"region":"AMER","sub_min":1,"sort_logic":"balanced","registration_open":true,"events":[{"event_id":"44444444-4444-4444-4444-444444444444","start_time":"2099-01-01T12:00:00Z","game_mode_id":""}]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.UpdateEventGroupSettingsHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUpdateEventGroupSettingsHandler_InvalidGameModeIDMalformed(t *testing.T) {
	gid := uuid.New()
	c, w := test_util.NewGinContext(http.MethodPatch, "/events/x")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"region":"AMER","sub_min":1,"sort_logic":"balanced","registration_open":true,"events":[{"event_id":"44444444-4444-4444-4444-444444444444","start_time":"2099-01-01T12:00:00Z","game_mode_id":"not-a-uuid"}]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.UpdateEventGroupSettingsHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUpdateEventGroupSettingsHandler_InvalidGameModeIDNilUUID(t *testing.T) {
	gid := uuid.New()
	c, w := test_util.NewGinContext(http.MethodPatch, "/events/x")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"region":"AMER","sub_min":1,"sort_logic":"balanced","registration_open":true,"events":[{"event_id":"44444444-4444-4444-4444-444444444444","start_time":"2099-01-01T12:00:00Z","game_mode_id":"00000000-0000-0000-0000-000000000000"}]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.UpdateEventGroupSettingsHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUpdateEventGroupSettingsHandler_MissingEvents(t *testing.T) {
	gid := uuid.New()
	c, w := test_util.NewGinContext(http.MethodPatch, "/events/x")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"region":"AMER","sub_min":1,"sort_logic":"balanced","registration_open":true,"events":[]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.UpdateEventGroupSettingsHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestDeleteEventGroupHandler_InvalidGroupID(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodDelete, "/events/x")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: "not-a-uuid"}}
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.DeleteEventGroupHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestDeleteEventGroupHandler_StoreErrors(t *testing.T) {
	gid := uuid.New()
	uid := uuid.New()
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"forbidden", store.ErrForbidden, http.StatusForbidden},
		{"not found", pgx.ErrNoRows, http.StatusNotFound},
		{"other", errors.New("fail"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, w := test_util.NewGinContext(http.MethodDelete, "/events/x")
			test_util.WithUserIDString(c, uid)
			c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
			h := newTestHandler(t, &store.MockStore{
				DeleteEventGroupFn: func(_ context.Context, inG, inO uuid.UUID) error {
					return tc.err
				},
			}, nil, "")
			h.DeleteEventGroupHandler(c)
			assert.Equal(t, tc.status, w.Code)
		})
	}
}

func TestDeleteEventGroupHandler_Success(t *testing.T) {
	gid := uuid.New()
	uid := uuid.New()
	c, _ := test_util.NewGinContext(http.MethodDelete, "/events/x")
	test_util.WithUserIDString(c, uid)
	c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
	h := newTestHandler(t, &store.MockStore{
		DeleteEventGroupFn: func(_ context.Context, _, _ uuid.UUID) error { return nil },
	}, nil, "")
	h.DeleteEventGroupHandler(c)
	assert.Equal(t, http.StatusNoContent, c.Writer.Status())
}

func TestUpdateEventGroupRegistrationStatusHandler_StoreErrors(t *testing.T) {
	gid := uuid.New()
	uid := uuid.New()
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"forbidden", store.ErrForbidden, http.StatusForbidden},
		{"teams", store.ErrOpenRegistrationTeams, http.StatusBadRequest},
		{"not found", pgx.ErrNoRows, http.StatusNotFound},
		{"other", errors.New("fail"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, w := test_util.NewGinContext(http.MethodPatch, "/events/x/registration")
			test_util.WithUserIDString(c, uid)
			c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
			c.Request.Body = io.NopCloser(strings.NewReader(`{"registration_open":true}`))
			c.Request.Header.Set("Content-Type", "application/json")
			h := newTestHandler(t, &store.MockStore{
				SetEventGroupRegistrationOpenFn: func(_ context.Context, inG, inO uuid.UUID, open bool) error {
					assert.True(t, open)
					return tc.err
				},
			}, nil, "")
			h.UpdateEventGroupRegistrationStatusHandler(c)
			assert.Equal(t, tc.status, w.Code)
		})
	}
}

func TestUpdateEventGroupRegistrationStatusHandler_Unauthorized(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodPatch, "/events/x/registration")
	c.Params = gin.Params{{Key: "groupId", Value: uuid.NewString()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"registration_open":true}`))
	c.Request.Header.Set("Content-Type", "application/json")

	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.UpdateEventGroupRegistrationStatusHandler(c)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestUpdateEventGroupRegistrationStatusHandler_InvalidGroupID(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodPatch, "/events/bad/registration")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: "bad"}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"registration_open":true}`))
	c.Request.Header.Set("Content-Type", "application/json")

	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.UpdateEventGroupRegistrationStatusHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUpdateEventGroupRegistrationStatusHandler_BadJSON(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodPatch, "/events/x/registration")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: uuid.NewString()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{`))
	c.Request.Header.Set("Content-Type", "application/json")

	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.UpdateEventGroupRegistrationStatusHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestUpdateEventGroupRegistrationStatusHandler_Success(t *testing.T) {
	c, _ := test_util.NewGinContext(http.MethodPatch, "/events/x/registration")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: uuid.NewString()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"registration_open":false}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{
		SetEventGroupRegistrationOpenFn: func(_ context.Context, _, _ uuid.UUID, open bool) error {
			assert.False(t, open)
			return nil
		},
	}, nil, "")
	h.UpdateEventGroupRegistrationStatusHandler(c)
	assert.Equal(t, http.StatusNoContent, c.Writer.Status())
}

func TestCreateTeamsHandler_Unauthorized(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodPost, "/events/x/teams")
	c.Params = gin.Params{{Key: "groupId", Value: uuid.NewString()}}
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.CreateTeamsHandler(c)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestCreateTeamsHandler_InvalidGroupID(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodPost, "/events/x/teams")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: "bad-id"}}
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.CreateTeamsHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCreateTeamsHandler_StoreErrors(t *testing.T) {
	gid := uuid.New()
	uid := uuid.New()
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"forbidden", store.ErrForbidden, http.StatusForbidden},
		{"already", store.ErrTeamsAlreadyCreated, http.StatusBadRequest},
		{"insufficient", &store.TeamCreationError{Sentinel: store.ErrInsufficientPlayers, Message: "Game 1 needs at least 10 players"}, http.StatusBadRequest},
		{"insufficient subs", &store.TeamCreationError{Sentinel: store.ErrInsufficientSubstitutes, Message: "needs more subs"}, http.StatusBadRequest},
		{"not found", pgx.ErrNoRows, http.StatusNotFound},
		{"group not found", store.ErrEventGroupNotFound, http.StatusNotFound},
		{"other", errors.New("fail"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, w := test_util.NewGinContext(http.MethodPost, "/events/x/teams")
			test_util.WithUserIDString(c, uid)
			c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
			h := newTestHandler(t, &store.MockStore{
				CreateTeamsForGroupFn: func(_ context.Context, _, _ uuid.UUID, _ matchmaking.Settings) (bool, error) { return false, tc.err },
			}, nil, "")
			h.CreateTeamsHandler(c)
			assert.Equal(t, tc.status, w.Code)
		})
	}
}

func TestCreateTeamsHandler_Success(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodPost, "/events/x/teams")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: uuid.NewString()}}
	h := newTestHandler(t, &store.MockStore{
		CreateTeamsForGroupFn: func(_ context.Context, _, _ uuid.UUID, _ matchmaking.Settings) (bool, error) { return false, nil },
	}, nil, "")
	h.CreateTeamsHandler(c)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"sub_capacity_adjusted":false`)
}

func TestCreateTeamsHandler_SuccessSubCapacityAdjusted(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodPost, "/events/x/teams")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: uuid.NewString()}}
	h := newTestHandler(t, &store.MockStore{
		CreateTeamsForGroupFn: func(_ context.Context, _, _ uuid.UUID, _ matchmaking.Settings) (bool, error) { return true, nil },
	}, nil, "")
	h.CreateTeamsHandler(c)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"sub_capacity_adjusted":true`)
}

func TestDeleteTeamsHandler_Unauthorized(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodDelete, "/events/x/teams")
	c.Params = gin.Params{{Key: "groupId", Value: uuid.NewString()}}
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.DeleteTeamsHandler(c)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestDeleteTeamsHandler_InvalidGroupID(t *testing.T) {
	c, w := test_util.NewGinContext(http.MethodDelete, "/events/x/teams")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: "bad-id"}}
	h := newTestHandler(t, &store.MockStore{}, nil, "")
	h.DeleteTeamsHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestDeleteTeamsHandler_StoreErrors(t *testing.T) {
	gid := uuid.New()
	uid := uuid.New()
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"forbidden", store.ErrForbidden, http.StatusForbidden},
		{"no teams", store.ErrTeamsNotCreated, http.StatusBadRequest},
		{"not found", pgx.ErrNoRows, http.StatusNotFound},
		{"group not found", store.ErrEventGroupNotFound, http.StatusNotFound},
		{"other", errors.New("fail"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, w := test_util.NewGinContext(http.MethodDelete, "/events/x/teams")
			test_util.WithUserIDString(c, uid)
			c.Params = gin.Params{{Key: "groupId", Value: gid.String()}}
			h := newTestHandler(t, &store.MockStore{
				DeleteTeamsForGroupFn: func(_ context.Context, _, _ uuid.UUID) error { return tc.err },
			}, nil, "")
			h.DeleteTeamsHandler(c)
			assert.Equal(t, tc.status, w.Code)
		})
	}
}

func TestDeleteTeamsHandler_Success(t *testing.T) {
	c, _ := test_util.NewGinContext(http.MethodDelete, "/events/x/teams")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "groupId", Value: uuid.NewString()}}
	h := newTestHandler(t, &store.MockStore{
		DeleteTeamsForGroupFn: func(_ context.Context, _, _ uuid.UUID) error { return nil },
	}, nil, "")
	h.DeleteTeamsHandler(c)
	assert.Equal(t, http.StatusNoContent, c.Writer.Status())
}

func TestSwapPlayersHandler_StoreErrors(t *testing.T) {
	eventID := uuid.New()
	uid := uuid.New()
	userA := uuid.New()
	userB := uuid.New()
	body := `{"user_id_a":"` + userA.String() + `","user_id_b":"` + userB.String() + `"}`
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"forbidden", store.ErrForbidden, http.StatusForbidden},
		{"invalid swap", &store.SwapValidationError{Message: "Cannot swap players on the same team"}, http.StatusBadRequest},
		{"insufficient subs", &store.TeamCreationError{Sentinel: store.ErrInsufficientSubstitutes, Message: "This swap would leave fewer than the required substitutes in a lobby"}, http.StatusBadRequest},
		{"no teams", store.ErrTeamsNotCreated, http.StatusBadRequest},
		{"not found", store.ErrEventNotFound, http.StatusNotFound},
		{"other", errors.New("fail"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, w := test_util.NewGinContext(http.MethodPost, "/registrations/x/player-swap")
			test_util.WithUserIDString(c, uid)
			c.Params = gin.Params{{Key: "eventId", Value: eventID.String()}}
			c.Request.Body = io.NopCloser(strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			h := newTestHandler(t, &store.MockStore{
				SwapPlayersForEventFn: func(_ context.Context, _, _, _, _ uuid.UUID, _ matchmaking.Settings) error { return tc.err },
			}, nil, "")
			h.SwapPlayersHandler(c)
			assert.Equal(t, tc.status, w.Code)
		})
	}
}

func TestSwapPlayersHandler_Validation(t *testing.T) {
	validUserA := uuid.New()
	validUserB := uuid.New()
	validBody := `{"user_id_a":"` + validUserA.String() + `","user_id_b":"` + validUserB.String() + `"}`

	t.Run("invalid event id", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPost, "/registrations/bad/player-swap")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: "nope"}}
		c.Request.Body = io.NopCloser(strings.NewReader(validBody))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.SwapPlayersHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("bad json", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPost, "/registrations/x/player-swap")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: uuid.NewString()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`not-json`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.SwapPlayersHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid user_id_a", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPost, "/registrations/x/player-swap")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: uuid.NewString()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`{"user_id_a":"bad","user_id_b":"` + validUserB.String() + `"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.SwapPlayersHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid user_id_b", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPost, "/registrations/x/player-swap")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: uuid.NewString()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`{"user_id_a":"` + validUserA.String() + `","user_id_b":"bad"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.SwapPlayersHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestSetLobbyHostHandler_StoreErrors(t *testing.T) {
	eventID := uuid.New()
	uid := uuid.New()
	targetUser := uuid.New()
	body := `{"user_id":"` + targetUser.String() + `"}`
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"forbidden", store.ErrForbidden, http.StatusForbidden},
		{"invalid change", &store.LobbyHostValidationError{Message: "Player is already the lobby host"}, http.StatusBadRequest},
		{"no teams", store.ErrTeamsNotCreated, http.StatusBadRequest},
		{"not found", store.ErrEventNotFound, http.StatusNotFound},
		{"other", errors.New("fail"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, w := test_util.NewGinContext(http.MethodPost, "/registrations/x/lobby-host")
			test_util.WithUserIDString(c, uid)
			c.Params = gin.Params{{Key: "eventId", Value: eventID.String()}}
			c.Request.Body = io.NopCloser(strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			h := newTestHandler(t, &store.MockStore{
				SetLobbyHostForEventFn: func(_ context.Context, _, _, _ uuid.UUID) error { return tc.err },
			}, nil, "")
			h.SetLobbyHostHandler(c)
			assert.Equal(t, tc.status, w.Code)
		})
	}
}

func TestSetLobbyHostHandler_Validation(t *testing.T) {
	validUser := uuid.New()
	validBody := `{"user_id":"` + validUser.String() + `"}`

	t.Run("invalid event id", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPost, "/registrations/bad/lobby-host")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: "nope"}}
		c.Request.Body = io.NopCloser(strings.NewReader(validBody))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.SetLobbyHostHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("bad json", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPost, "/registrations/x/lobby-host")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: uuid.NewString()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`not-json`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.SetLobbyHostHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid user_id", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPost, "/registrations/x/lobby-host")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: uuid.NewString()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`{"user_id":"bad"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.SetLobbyHostHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestSetLobbyHostHandler_Success(t *testing.T) {
	eventID := uuid.New()
	targetUser := uuid.New()
	body := `{"user_id":"` + targetUser.String() + `"}`
	c, _ := test_util.NewGinContext(http.MethodPost, "/registrations/x/lobby-host")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "eventId", Value: eventID.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{
		SetLobbyHostForEventFn: func(_ context.Context, _, _, _ uuid.UUID) error { return nil },
	}, nil, "")
	h.SetLobbyHostHandler(c)
	assert.Equal(t, http.StatusNoContent, c.Writer.Status())
}

// newAbsenceContext builds a POST /registrations/:eventId/absence request context for the handler.
func newAbsenceContext(t *testing.T, eventID, body string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	c, w := test_util.NewGinContext(http.MethodPost, "/registrations/x/absence")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "eventId", Value: eventID}}
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	return c, w
}

func TestSetPlayerAbsenceHandler_StoreErrors(t *testing.T) {
	body := `{"user_id":"` + uuid.NewString() + `","absent":true}`
	cases := []struct {
		name   string
		err    error
		status int
		level  slog.Level
	}{
		{"forbidden", store.ErrForbidden, http.StatusForbidden, slog.LevelWarn},
		{"not on team", &store.AbsenceValidationError{Message: "Only players on a team can be marked absent"}, http.StatusBadRequest, slog.LevelWarn},
		{"no teams", store.ErrTeamsNotCreated, http.StatusBadRequest, slog.LevelWarn},
		{"not found", store.ErrEventNotFound, http.StatusNotFound, slog.LevelWarn},
		{"other", errors.New("fail"), http.StatusInternalServerError, slog.LevelError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureSlog(t)
			c, w := newAbsenceContext(t, uuid.NewString(), body)
			h := newTestHandler(t, &store.MockStore{
				SetPlayerAbsenceForEventFn: func(_ context.Context, _, _, _ uuid.UUID, _ bool) error { return tc.err },
			}, nil, "")
			h.SetPlayerAbsenceHandler(c)
			assert.Equal(t, tc.status, w.Code)
			assert.True(t, logs.hasLevel(tc.level))
			assert.False(t, logs.hasLevel(slog.LevelInfo))
		})
	}
}

func TestSetPlayerAbsenceHandler_ValidationMessage(t *testing.T) {
	c, w := newAbsenceContext(t, uuid.NewString(), `{"user_id":"`+uuid.NewString()+`","absent":true}`)
	h := newTestHandler(t, &store.MockStore{
		SetPlayerAbsenceForEventFn: func(_ context.Context, _, _, _ uuid.UUID, _ bool) error {
			return &store.AbsenceValidationError{Message: "Only players on a team can be marked absent"}
		},
	}, nil, "")
	h.SetPlayerAbsenceHandler(c)
	require.Equal(t, http.StatusBadRequest, w.Code)
	assert.JSONEq(t, `{"status":"error","message":"Only players on a team can be marked absent"}`, w.Body.String())
}

func TestSetPlayerAbsenceHandler_NonHostForbidden(t *testing.T) {
	// MockStore has no EventGroupIDByEventIDFn, so this would panic if a Discord lock lookup ran first.
	c, w := newAbsenceContext(t, uuid.NewString(), `{"user_id":"`+uuid.NewString()+`","absent":true}`)
	h := newTestHandler(t, &store.MockStore{
		SetPlayerAbsenceForEventFn: func(_ context.Context, _, _, _ uuid.UUID, _ bool) error { return store.ErrForbidden },
	}, nil, "")
	h.SetPlayerAbsenceHandler(c)
	require.Equal(t, http.StatusForbidden, w.Code)
	assert.JSONEq(t, `{"status":"error","message":"Only the host can mark attendance"}`, w.Body.String())
}

func TestSetPlayerAbsenceHandler_Validation(t *testing.T) {
	validUser := uuid.NewString()
	cases := []struct {
		name    string
		eventID string
		body    string
	}{
		{"invalid event id", "nope", `{"user_id":"` + validUser + `","absent":true}`},
		{"bad json", uuid.NewString(), `not-json`},
		{"wrong absent type", uuid.NewString(), `{"user_id":"` + validUser + `","absent":"yes"}`},
		{"missing absent", uuid.NewString(), `{"user_id":"` + validUser + `"}`},
		{"invalid user_id", uuid.NewString(), `{"user_id":"bad","absent":true}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureSlog(t)
			c, w := newAbsenceContext(t, tc.eventID, tc.body)
			h := newTestHandler(t, &store.MockStore{}, nil, "")
			h.SetPlayerAbsenceHandler(c)
			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.True(t, logs.hasLevel(slog.LevelWarn))
		})
	}
}

func TestSetPlayerAbsenceHandler_Success(t *testing.T) {
	for _, absent := range []bool{true, false} {
		t.Run(fmt.Sprintf("absent=%v", absent), func(t *testing.T) {
			logs := captureSlog(t)
			eventID := uuid.New()
			targetUser := uuid.New()
			body := fmt.Sprintf(`{"user_id":"%s","absent":%v}`, targetUser, absent)
			c, _ := newAbsenceContext(t, eventID.String(), body)

			var gotEvent, gotTarget uuid.UUID
			var gotAbsent bool
			h := newTestHandler(t, &store.MockStore{
				SetPlayerAbsenceForEventFn: func(_ context.Context, e, _, u uuid.UUID, a bool) error {
					gotEvent, gotTarget, gotAbsent = e, u, a
					return nil
				},
			}, nil, "")
			h.SetPlayerAbsenceHandler(c)
			assert.Equal(t, http.StatusNoContent, c.Writer.Status())
			assert.Equal(t, eventID, gotEvent)
			assert.Equal(t, targetUser, gotTarget)
			assert.Equal(t, absent, gotAbsent)
			assert.True(t, logs.hasLevel(slog.LevelInfo))
		})
	}
}

func TestSwapPlayersHandler_Success(t *testing.T) {
	eventID := uuid.New()
	userA := uuid.New()
	userB := uuid.New()
	body := `{"user_id_a":"` + userA.String() + `","user_id_b":"` + userB.String() + `"}`
	c, _ := test_util.NewGinContext(http.MethodPost, "/registrations/x/player-swap")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "eventId", Value: eventID.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{
		SwapPlayersForEventFn: func(_ context.Context, _, _, _, _ uuid.UUID, _ matchmaking.Settings) error { return nil },
	}, nil, "")
	h.SwapPlayersHandler(c)
	assert.Equal(t, http.StatusNoContent, c.Writer.Status())
}

func TestMoveSubToUnplacedHandler_StoreErrors(t *testing.T) {
	eventID := uuid.New()
	uid := uuid.New()
	targetUser := uuid.New()
	body := `{"user_id":"` + targetUser.String() + `"}`
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"forbidden", store.ErrForbidden, http.StatusForbidden},
		{"invalid move", &store.SwapValidationError{Message: "Player is not a substitute"}, http.StatusBadRequest},
		{"insufficient subs", store.ErrInsufficientSubstitutes, http.StatusBadRequest},
		{"no teams", store.ErrTeamsNotCreated, http.StatusBadRequest},
		{"not found", store.ErrEventNotFound, http.StatusNotFound},
		{"other", errors.New("fail"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, w := test_util.NewGinContext(http.MethodPost, "/registrations/x/sub-to-unplaced")
			test_util.WithUserIDString(c, uid)
			c.Params = gin.Params{{Key: "eventId", Value: eventID.String()}}
			c.Request.Body = io.NopCloser(strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			h := newTestHandler(t, &store.MockStore{
				MoveSubToUnplacedForEventFn: func(_ context.Context, _, _, _ uuid.UUID, _ matchmaking.Settings) error {
					return tc.err
				},
			}, nil, "")
			h.MoveSubToUnplacedHandler(c)
			assert.Equal(t, tc.status, w.Code)
		})
	}
}

func TestMoveSubToUnplacedHandler_Validation(t *testing.T) {
	validUser := uuid.New()
	validBody := `{"user_id":"` + validUser.String() + `"}`

	t.Run("invalid event id", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPost, "/registrations/bad/sub-to-unplaced")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: "nope"}}
		c.Request.Body = io.NopCloser(strings.NewReader(validBody))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.MoveSubToUnplacedHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("bad json", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPost, "/registrations/x/sub-to-unplaced")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: uuid.NewString()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`not-json`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.MoveSubToUnplacedHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid user_id", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPost, "/registrations/x/sub-to-unplaced")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: uuid.NewString()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`{"user_id":"bad"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.MoveSubToUnplacedHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestMoveSubToUnplacedHandler_Success(t *testing.T) {
	eventID := uuid.New()
	targetUser := uuid.New()
	body := `{"user_id":"` + targetUser.String() + `"}`
	c, _ := test_util.NewGinContext(http.MethodPost, "/registrations/x/sub-to-unplaced")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "eventId", Value: eventID.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{
		MoveSubToUnplacedForEventFn: func(_ context.Context, _, _, _ uuid.UUID, _ matchmaking.Settings) error { return nil },
	}, nil, "")
	h.MoveSubToUnplacedHandler(c)
	assert.Equal(t, http.StatusNoContent, c.Writer.Status())
}

func TestMoveUnplacedToSubsHandler_StoreErrors(t *testing.T) {
	eventID := uuid.New()
	uid := uuid.New()
	targetUser := uuid.New()
	lobbyID := uuid.New()
	body := `{"user_id":"` + targetUser.String() + `","lobby_id":"` + lobbyID.String() + `"}`
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"forbidden", store.ErrForbidden, http.StatusForbidden},
		{"invalid move", &store.SwapValidationError{Message: "Player is not unplaced"}, http.StatusBadRequest},
		{"insufficient subs", store.ErrInsufficientSubstitutes, http.StatusBadRequest},
		{"no teams", store.ErrTeamsNotCreated, http.StatusBadRequest},
		{"not found", store.ErrEventNotFound, http.StatusNotFound},
		{"other", errors.New("fail"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, w := test_util.NewGinContext(http.MethodPost, "/registrations/x/unplaced-to-subs")
			test_util.WithUserIDString(c, uid)
			c.Params = gin.Params{{Key: "eventId", Value: eventID.String()}}
			c.Request.Body = io.NopCloser(strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			h := newTestHandler(t, &store.MockStore{
				MoveUnplacedToSubsForEventFn: func(_ context.Context, _, _, _, _ uuid.UUID, _ matchmaking.Settings) error {
					return tc.err
				},
			}, nil, "")
			h.MoveUnplacedToSubsHandler(c)
			assert.Equal(t, tc.status, w.Code)
		})
	}
}

func TestMoveUnplacedToSubsHandler_Validation(t *testing.T) {
	validUser := uuid.New()
	validLobby := uuid.New()
	validBody := `{"user_id":"` + validUser.String() + `","lobby_id":"` + validLobby.String() + `"}`

	t.Run("invalid event id", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPost, "/registrations/bad/unplaced-to-subs")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: "nope"}}
		c.Request.Body = io.NopCloser(strings.NewReader(validBody))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.MoveUnplacedToSubsHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("bad json", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPost, "/registrations/x/unplaced-to-subs")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: uuid.NewString()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`not-json`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.MoveUnplacedToSubsHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid user_id", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPost, "/registrations/x/unplaced-to-subs")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: uuid.NewString()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`{"user_id":"bad","lobby_id":"` + validLobby.String() + `"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.MoveUnplacedToSubsHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid lobby_id", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPost, "/registrations/x/unplaced-to-subs")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: uuid.NewString()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`{"user_id":"` + validUser.String() + `","lobby_id":"bad"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.MoveUnplacedToSubsHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestMoveUnplacedToSubsHandler_Success(t *testing.T) {
	eventID := uuid.New()
	targetUser := uuid.New()
	lobbyID := uuid.New()
	body := `{"user_id":"` + targetUser.String() + `","lobby_id":"` + lobbyID.String() + `"}`
	c, _ := test_util.NewGinContext(http.MethodPost, "/registrations/x/unplaced-to-subs")
	test_util.WithUserIDString(c, uuid.New())
	c.Params = gin.Params{{Key: "eventId", Value: eventID.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{
		MoveUnplacedToSubsForEventFn: func(_ context.Context, _, _, _, _ uuid.UUID, _ matchmaking.Settings) error { return nil },
	}, nil, "")
	h.MoveUnplacedToSubsHandler(c)
	assert.Equal(t, http.StatusNoContent, c.Writer.Status())
}

func TestUpsertMyRegistrationHandler_Validation(t *testing.T) {
	t.Run("invalid event id", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPut, "/registrations/bad/me")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: "nope"}}
		c.Request.Body = io.NopCloser(strings.NewReader(`{"can_substitute":true,"can_lobby_host":false,"duo_request":""}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.UpsertMyRegistrationHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
	t.Run("bad json", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPut, "/registrations/x/me")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: uuid.NewString()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`x`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.UpsertMyRegistrationHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestUpsertMyRegistrationHandler_StoreErrors(t *testing.T) {
	eid := uuid.New()
	uid := uuid.New()
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"banned by host", store.ErrBannedByHost, http.StatusForbidden},
		{"closed", store.ErrRegistrationClosed, http.StatusBadRequest},
		{"incomplete profile", store.ErrUserGameProfileIncomplete, http.StatusBadRequest},
		{"not found", pgx.ErrNoRows, http.StatusNotFound},
		{"other", errors.New("fail"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, w := test_util.NewGinContext(http.MethodPut, "/registrations/x/me")
			test_util.WithUserIDString(c, uid)
			c.Params = gin.Params{{Key: "eventId", Value: eid.String()}}
			c.Request.Body = io.NopCloser(strings.NewReader(`{"can_substitute":false,"can_lobby_host":true,"duo_request":"x"}`))
			c.Request.Header.Set("Content-Type", "application/json")
			h := newTestHandler(t, &store.MockStore{
				UpsertRegistrationForEventFn: func(_ context.Context, inE, inU uuid.UUID, sub, host bool, duo *string) error {
					assert.Equal(t, eid, inE)
					assert.Equal(t, uid, inU)
					assert.False(t, sub)
					assert.True(t, host)
					require.NotNil(t, duo)
					assert.Equal(t, "x", *duo)
					return tc.err
				},
			}, nil, "")
			h.UpsertMyRegistrationHandler(c)
			assert.Equal(t, tc.status, w.Code)
		})
	}
}

func TestUpsertMyRegistrationHandler_SuccessTrimsDuo(t *testing.T) {
	eid := uuid.New()
	uid := uuid.New()
	c, _ := test_util.NewGinContext(http.MethodPut, "/registrations/x/me")
	test_util.WithUserIDString(c, uid)
	c.Params = gin.Params{{Key: "eventId", Value: eid.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"can_substitute":true,"can_lobby_host":false,"duo_request":"  "}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{
		UpsertRegistrationForEventFn: func(_ context.Context, _, _ uuid.UUID, _, _ bool, duo *string) error {
			assert.Nil(t, duo)
			return nil
		},
	}, nil, "")
	h.UpsertMyRegistrationHandler(c)
	assert.Equal(t, http.StatusNoContent, c.Writer.Status())
}

func TestUpsertMyGroupRegistrationsHandler_Validation(t *testing.T) {
	t.Run("invalid group id", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPut, "/registrations/group/bad/me")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "groupId", Value: "bad"}}
		c.Request.Body = io.NopCloser(strings.NewReader(`{"events":[{"event_id":"` + uuid.NewString() + `","can_substitute":true,"can_lobby_host":false}]}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.UpsertMyGroupRegistrationsHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("bad json", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPut, "/registrations/group/x/me")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "groupId", Value: uuid.NewString()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`not-json`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.UpsertMyGroupRegistrationsHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("empty events", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPut, "/registrations/group/x/me")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "groupId", Value: uuid.NewString()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`{"events":[]}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.UpsertMyGroupRegistrationsHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("invalid event id", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPut, "/registrations/group/x/me")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "groupId", Value: uuid.NewString()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`{"events":[{"event_id":"not-a-uuid","can_substitute":true,"can_lobby_host":false}]}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.UpsertMyGroupRegistrationsHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("duplicate event id", func(t *testing.T) {
		eventID := uuid.NewString()
		c, w := test_util.NewGinContext(http.MethodPut, "/registrations/group/x/me")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "groupId", Value: uuid.NewString()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`{"events":[{"event_id":"` + eventID + `","can_substitute":true,"can_lobby_host":false},{"event_id":"` + eventID + `","can_substitute":false,"can_lobby_host":true}]}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.UpsertMyGroupRegistrationsHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestUpsertMyGroupRegistrationsHandler_StoreErrors(t *testing.T) {
	groupID := uuid.New()
	userID := uuid.New()
	eventID := uuid.New()

	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"banned by host", store.ErrBannedByHost, http.StatusForbidden},
		{"invalid registration", store.ErrInvalidRegistration, http.StatusBadRequest},
		{"registration closed", store.ErrRegistrationClosed, http.StatusBadRequest},
		{"incomplete profile", store.ErrUserGameProfileIncomplete, http.StatusBadRequest},
		{"teams exist", store.ErrRegistrationDeleteWithTeams, http.StatusBadRequest},
		{"invalid event", store.ErrEventNotFound, http.StatusBadRequest},
		{"group not found", pgx.ErrNoRows, http.StatusNotFound},
		{"other", errors.New("fail"), http.StatusInternalServerError},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, w := test_util.NewGinContext(http.MethodPut, "/registrations/group/x/me")
			test_util.WithUserIDString(c, userID)
			c.Params = gin.Params{{Key: "groupId", Value: groupID.String()}}
			c.Request.Body = io.NopCloser(strings.NewReader(`{"duo_request":" duo ","events":[{"event_id":"` + eventID.String() + `","can_substitute":true,"can_lobby_host":false}]}`))
			c.Request.Header.Set("Content-Type", "application/json")

			h := newTestHandler(t, &store.MockStore{
				UpsertRegistrationsForGroupFn: func(_ context.Context, inGroup, inUser uuid.UUID, regs []store.RegistrationUpsertItem, duo *string) error {
					assert.Equal(t, groupID, inGroup)
					assert.Equal(t, userID, inUser)
					require.Len(t, regs, 1)
					assert.Equal(t, eventID, regs[0].EventID)
					assert.True(t, regs[0].CanSubstitute)
					assert.False(t, regs[0].CanLobbyHost)
					require.NotNil(t, duo)
					assert.Equal(t, "duo", *duo)
					return tc.err
				},
			}, nil, "")
			h.UpsertMyGroupRegistrationsHandler(c)
			assert.Equal(t, tc.status, w.Code)
		})
	}
}

func TestUpsertMyGroupRegistrationsHandler_Success(t *testing.T) {
	groupID := uuid.New()
	userID := uuid.New()
	eventID := uuid.New()

	c, _ := test_util.NewGinContext(http.MethodPut, "/registrations/group/x/me")
	test_util.WithUserIDString(c, userID)
	c.Params = gin.Params{{Key: "groupId", Value: groupID.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"duo_request":"  ","events":[{"event_id":"` + eventID.String() + `","can_substitute":false,"can_lobby_host":true}]}`))
	c.Request.Header.Set("Content-Type", "application/json")

	h := newTestHandler(t, &store.MockStore{
		UpsertRegistrationsForGroupFn: func(_ context.Context, inGroup, inUser uuid.UUID, regs []store.RegistrationUpsertItem, duo *string) error {
			assert.Equal(t, groupID, inGroup)
			assert.Equal(t, userID, inUser)
			require.Len(t, regs, 1)
			assert.Equal(t, eventID, regs[0].EventID)
			assert.False(t, regs[0].CanSubstitute)
			assert.True(t, regs[0].CanLobbyHost)
			assert.Nil(t, duo)
			return nil
		},
	}, nil, "")
	h.UpsertMyGroupRegistrationsHandler(c)
	assert.Equal(t, http.StatusNoContent, c.Writer.Status())
}

func TestDeleteRegistrationHandler_Validation(t *testing.T) {
	t.Run("invalid event id", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodDelete, "/registrations/bad/x")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: "bad"}, {Key: "userId", Value: uuid.NewString()}}
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.DeleteRegistrationHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
	t.Run("invalid user id param", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodDelete, "/registrations/x/baduser")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: uuid.NewString()}, {Key: "userId", Value: "nope"}}
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.DeleteRegistrationHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestDeleteRegistrationHandler_StoreErrors(t *testing.T) {
	eid := uuid.New()
	actor := uuid.New()
	target := uuid.New()
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"forbidden", store.ErrForbidden, http.StatusForbidden},
		{"closed", store.ErrRegistrationClosed, http.StatusBadRequest},
		{"teams exist", store.ErrRegistrationDeleteWithTeams, http.StatusBadRequest},
		{"reg missing", store.ErrRegistrationNotFound, http.StatusNotFound},
		{"event missing", pgx.ErrNoRows, http.StatusNotFound},
		{"other", errors.New("fail"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, w := test_util.NewGinContext(http.MethodDelete, "/registrations/x/y")
			test_util.WithUserIDString(c, actor)
			c.Params = gin.Params{{Key: "eventId", Value: eid.String()}, {Key: "userId", Value: target.String()}}
			h := newTestHandler(t, &store.MockStore{
				DeleteRegistrationForEventFn: func(_ context.Context, inE, inT, inA uuid.UUID) error {
					assert.Equal(t, eid, inE)
					assert.Equal(t, target, inT)
					assert.Equal(t, actor, inA)
					return tc.err
				},
			}, nil, "")
			h.DeleteRegistrationHandler(c)
			assert.Equal(t, tc.status, w.Code)
		})
	}
}

func TestDeleteRegistrationHandler_SelfWithNoUserIDParam(t *testing.T) {
	eid := uuid.New()
	uid := uuid.New()
	c, _ := test_util.NewGinContext(http.MethodDelete, "/registrations/x/me")
	test_util.WithUserIDString(c, uid)
	c.Params = gin.Params{{Key: "eventId", Value: eid.String()}}
	h := newTestHandler(t, &store.MockStore{
		DeleteRegistrationForEventFn: func(_ context.Context, inE, inT, inA uuid.UUID) error {
			assert.Equal(t, uid, inT)
			return nil
		},
	}, nil, "")
	h.DeleteRegistrationHandler(c)
	assert.Equal(t, http.StatusNoContent, c.Writer.Status())
}

func TestUpdateLobbyJoinCodeHandler_StoreErrors(t *testing.T) {
	lobbyID := uuid.New()
	uid := uuid.New()
	body := `{"join_code":"JHL829"}`
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"forbidden", store.ErrForbidden, http.StatusForbidden},
		{"invalid", &lobbyjoin.ValidationError{Message: "bad"}, http.StatusBadRequest},
		{"not found", store.ErrLobbyNotFound, http.StatusNotFound},
		{"other", errors.New("fail"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, w := test_util.NewGinContext(http.MethodPatch, "/lobbies/x/join-code")
			test_util.WithUserIDString(c, uid)
			c.Params = gin.Params{{Key: "lobbyId", Value: lobbyID.String()}}
			c.Request.Body = io.NopCloser(strings.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")
			h := newTestHandler(t, &store.MockStore{
				UpdateLobbyJoinCodeFn: func(_ context.Context, _, _ uuid.UUID, _ *string) error { return tc.err },
			}, nil, "")
			h.UpdateLobbyJoinCodeHandler(c)
			assert.Equal(t, tc.status, w.Code)
		})
	}
}

func TestUpdateLobbyJoinCodeHandler_Validation(t *testing.T) {
	t.Run("invalid lobby id", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPatch, "/lobbies/bad/join-code")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "lobbyId", Value: "nope"}}
		c.Request.Body = io.NopCloser(strings.NewReader(`{"join_code":"ABC"}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.UpdateLobbyJoinCodeHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("bad json", func(t *testing.T) {
		c, w := test_util.NewGinContext(http.MethodPatch, "/lobbies/x/join-code")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "lobbyId", Value: uuid.NewString()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`not-json`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{}, nil, "")
		h.UpdateLobbyJoinCodeHandler(c)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	})
}

func TestUpdateLobbyJoinCodeHandler_Success(t *testing.T) {
	lobbyID := uuid.New()
	uid := uuid.New()
	c, _ := test_util.NewGinContext(http.MethodPatch, "/lobbies/x/join-code")
	test_util.WithUserIDString(c, uid)
	c.Params = gin.Params{{Key: "lobbyId", Value: lobbyID.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"join_code":"JHL829"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h := newTestHandler(t, &store.MockStore{
		UpdateLobbyJoinCodeFn: func(_ context.Context, inLobby, inActor uuid.UUID, code *string) error {
			assert.Equal(t, lobbyID, inLobby)
			assert.Equal(t, uid, inActor)
			require.NotNil(t, code)
			assert.Equal(t, "JHL829", *code)
			return nil
		},
	}, nil, "")
	h.UpdateLobbyJoinCodeHandler(c)
	assert.Equal(t, http.StatusNoContent, c.Writer.Status())
}
