package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/KatieSuth/MatchmakerAPI/internal/matchmaking"
	"github.com/KatieSuth/MatchmakerAPI/internal/model"
	"github.com/KatieSuth/MatchmakerAPI/internal/store"
	"github.com/KatieSuth/MatchmakerAPI/internal/test_util"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newListMyBansContext builds GET /users/me/bans with an optional cursor for actorID.
func newListMyBansContext(actorID uuid.UUID, cursor string) (*gin.Context, *httptest.ResponseRecorder) {
	path := "/users/me/bans"
	if cursor != "" {
		path += "?cursor=" + url.QueryEscape(cursor)
	}
	c, w := test_util.NewGinContext(http.MethodGet, path)
	test_util.WithUserIDString(c, actorID)
	return c, w
}

// newMyBanImpactContext builds GET /users/me/bans/impact?discord_name= for actorID.
func newMyBanImpactContext(actorID uuid.UUID, discordName string) (*gin.Context, *httptest.ResponseRecorder) {
	c, w := test_util.NewGinContext(http.MethodGet, "/users/me/bans/impact?discord_name="+url.QueryEscape(discordName))
	test_util.WithUserIDString(c, actorID)
	return c, w
}

// newBanByDiscordNameContext builds POST /users/me/bans with a raw JSON body for actorID.
func newBanByDiscordNameContext(actorID uuid.UUID, body string) (*gin.Context, *httptest.ResponseRecorder) {
	c, w := test_util.NewGinContext(http.MethodPost, "/users/me/bans")
	test_util.WithUserIDString(c, actorID)
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	return c, w
}

func TestListMyBansHandler_Success(t *testing.T) {
	hostID, banID, userID := uuid.New(), uuid.New(), uuid.New()
	createdAt := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	name, display := "ash", "Ash"
	logs := captureSlog(t)
	c, w := newListMyBansContext(hostID, "abc")
	h := newTestHandler(t, &store.MockStore{
		ListHostBansFn: func(_ context.Context, inHost uuid.UUID, cursor string) ([]model.HostBan, bool, string, error) {
			assert.Equal(t, hostID, inHost)
			assert.Equal(t, "abc", cursor)
			return []model.HostBan{
				{ID: banID, CreatedAt: createdAt, DiscordID: "4242", UserID: &userID, DiscordName: &name, DisplayName: &display},
				{ID: banID, CreatedAt: createdAt, DiscordID: "9999"},
			}, true, "next", nil
		},
	}, nil, "")

	h.ListMyBansHandler(c)

	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"has_more":true,"next_cursor":"next","bans":[
		{"id":"`+banID.String()+`","created_at":"2026-11-01T12:00:00Z","discord_id":"4242","user_id":"`+userID.String()+`","discord_name":"ash","display_name":"Ash"},
		{"id":"`+banID.String()+`","created_at":"2026-11-01T12:00:00Z","discord_id":"9999","user_id":null,"discord_name":null,"display_name":null}
	]}`, w.Body.String())
	assert.False(t, logs.hasLevel(slog.LevelWarn))
	assert.False(t, logs.hasLevel(slog.LevelError))
}

func TestListMyBansHandler_EmptyListIsArray(t *testing.T) {
	c, w := newListMyBansContext(uuid.New(), "")
	h := newTestHandler(t, &store.MockStore{
		ListHostBansFn: func(context.Context, uuid.UUID, string) ([]model.HostBan, bool, string, error) {
			return []model.HostBan{}, false, "", nil
		},
	}, nil, "")

	h.ListMyBansHandler(c)

	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"bans":[],"has_more":false,"next_cursor":""}`, w.Body.String())
}

func TestListMyBansHandler_Errors(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		status  int
		message string
		level   slog.Level
	}{
		{"invalid cursor", store.ErrInvalidCursor, http.StatusBadRequest, "invalid cursor", slog.LevelWarn},
		{"db failure", errors.New("boom"), http.StatusInternalServerError, "Failed to load banned players", slog.LevelError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureSlog(t)
			c, w := newListMyBansContext(uuid.New(), "x")
			h := newTestHandler(t, &store.MockStore{
				ListHostBansFn: func(context.Context, uuid.UUID, string) ([]model.HostBan, bool, string, error) {
					return nil, false, "", tc.err
				},
			}, nil, "")
			h.ListMyBansHandler(c)
			assert.Equal(t, tc.status, w.Code)
			assert.JSONEq(t, `{"status":"error","message":"`+tc.message+`"}`, w.Body.String())
			assert.True(t, logs.hasLevel(tc.level))
		})
	}
}

func TestGetMyBanImpactHandler_Success(t *testing.T) {
	hostID, groupID := uuid.New(), uuid.New()
	logs := captureSlog(t)
	c, w := newMyBanImpactContext(hostID, "  ash  ")
	h := newTestHandler(t, &store.MockStore{
		GetBanImpactByDiscordNameFn: func(_ context.Context, inHost uuid.UUID, discordName string) (model.BanImpact, error) {
			assert.Equal(t, hostID, inHost)
			assert.Equal(t, "ash", discordName, "surrounding whitespace is trimmed")
			return model.BanImpact{Groups: []model.BanImpactGroup{{
				GroupID: groupID, Name: "Friday", RegistrationCount: 1, TeamsWillBeDeleted: true, BlockingGameNumbers: []int{},
			}}}, nil
		},
	}, nil, "")

	h.GetMyBanImpactHandler(c)

	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"blocked":false,"groups":[{"group_id":"`+groupID.String()+`","name":"Friday","is_current_group":false,
		"registration_count":1,"teams_will_be_deleted":true,"blocked_by_team":false,"blocking_game_numbers":[]}]}`, w.Body.String())
	assert.False(t, logs.hasLevel(slog.LevelWarn))
}

func TestBanByDiscordNameHandler_Success(t *testing.T) {
	hostID, targetID := uuid.New(), uuid.New()
	logs := captureSlog(t)
	c, w := newBanByDiscordNameContext(hostID, `{"discord_name":" ash "}`)
	h := newTestHandler(t, &store.MockStore{
		BanUserByDiscordNameFn: func(_ context.Context, inHost uuid.UUID, discordName string, settings matchmaking.Settings) (uuid.UUID, error) {
			assert.Equal(t, hostID, inHost)
			assert.Equal(t, "ash", discordName)
			assert.NotZero(t, settings.FairnessReferenceTierCount, "handler must forward its matchmaking settings")
			return targetID, nil
		},
	}, nil, "")

	h.BanByDiscordNameHandler(c)

	assert.Equal(t, http.StatusNoContent, c.Writer.Status())
	assert.Empty(t, w.Body.String())
	assert.True(t, logs.hasLevel(slog.LevelInfo))
	assert.Contains(t, logs.messages, "user banned")
}

// The settings endpoints map store errors exactly like the event endpoints, except that an
// unknown player is reported in terms of the Discord username.
func TestBanByDiscordNameHandlers_StoreErrors(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		status  int
		message string
		level   slog.Level
	}{
		{"self", store.ErrCannotBanSelf, http.StatusBadRequest, "You can't ban yourself", slog.LevelWarn},
		{"blocked", store.ErrBanBlockedByTeam, http.StatusConflict, "Swap this player with a substitute before banning", slog.LevelWarn},
		{"target not found", store.ErrBanTargetNotFound, http.StatusNotFound, "No player found with that Discord username", slog.LevelWarn},
		{"db failure", errors.New("boom"), http.StatusInternalServerError, "", slog.LevelError},
	}
	for _, tc := range cases {
		impactMessage, banMessage := tc.message, tc.message
		if tc.status == http.StatusInternalServerError {
			impactMessage, banMessage = "Failed to preview ban", "Failed to ban player"
		}
		t.Run("impact/"+tc.name, func(t *testing.T) {
			logs := captureSlog(t)
			c, w := newMyBanImpactContext(uuid.New(), "ash")
			h := newTestHandler(t, &store.MockStore{
				GetBanImpactByDiscordNameFn: func(context.Context, uuid.UUID, string) (model.BanImpact, error) {
					return model.BanImpact{}, tc.err
				},
			}, nil, "")
			h.GetMyBanImpactHandler(c)
			assert.Equal(t, tc.status, w.Code)
			assert.JSONEq(t, `{"status":"error","message":"`+impactMessage+`"}`, w.Body.String())
			assert.True(t, logs.hasLevel(tc.level))
		})
		t.Run("ban/"+tc.name, func(t *testing.T) {
			logs := captureSlog(t)
			c, w := newBanByDiscordNameContext(uuid.New(), `{"discord_name":"ash"}`)
			h := newTestHandler(t, &store.MockStore{
				BanUserByDiscordNameFn: func(context.Context, uuid.UUID, string, matchmaking.Settings) (uuid.UUID, error) {
					return uuid.Nil, tc.err
				},
			}, nil, "")
			h.BanByDiscordNameHandler(c)
			assert.Equal(t, tc.status, w.Code)
			assert.JSONEq(t, `{"status":"error","message":"`+banMessage+`"}`, w.Body.String())
			assert.True(t, logs.hasLevel(tc.level))
			assert.False(t, logs.hasLevel(slog.LevelInfo), "no success log on failure")
		})
	}
}

// Missing or blank usernames and malformed bodies are rejected before the store (an empty
// MockStore panics if called).
func TestBanByDiscordNameHandlers_Validation(t *testing.T) {
	for _, name := range []string{"", "   "} {
		t.Run("impact/blank "+strings.ReplaceAll(name, " ", "_"), func(t *testing.T) {
			logs := captureSlog(t)
			c, w := newMyBanImpactContext(uuid.New(), name)
			newTestHandler(t, &store.MockStore{}, nil, "").GetMyBanImpactHandler(c)
			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.JSONEq(t, `{"status":"error","message":"discord_name is required"}`, w.Body.String())
			assert.True(t, logs.hasLevel(slog.LevelWarn))
		})
	}

	banCases := []struct{ name, body, message string }{
		{"malformed json", `not-json`, "Improper json or json value types"},
		{"wrong type", `{"discord_name":5}`, "Improper json or json value types"},
		{"missing", `{}`, "discord_name is required"},
		{"blank", `{"discord_name":"  "}`, "discord_name is required"},
	}
	for _, tc := range banCases {
		t.Run("ban/"+tc.name, func(t *testing.T) {
			logs := captureSlog(t)
			c, w := newBanByDiscordNameContext(uuid.New(), tc.body)
			newTestHandler(t, &store.MockStore{}, nil, "").BanByDiscordNameHandler(c)
			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.JSONEq(t, `{"status":"error","message":"`+tc.message+`"}`, w.Body.String())
			assert.True(t, logs.hasLevel(slog.LevelWarn))
		})
	}
}

// End to end: preview by username, ban, then the player shows in the list and can't register.
func TestBanByDiscordNameHandlers_Integration_BanListAndRegister(t *testing.T) {
	b := newBanIntegration(t)
	groupID, eventID := b.game(t, 24*time.Hour)
	b.placeTargetOnTeam(t, eventID)
	h := newTestHandler(t, b.s, nil, "")

	c, w := newMyBanImpactContext(b.host.ID, *b.target.DiscordName)
	h.GetMyBanImpactHandler(c)
	require.Equal(t, http.StatusOK, w.Code)
	var impact model.BanImpact
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &impact))
	require.Len(t, impact.Groups, 1)
	assert.True(t, impact.Groups[0].TeamsWillBeDeleted)
	assert.False(t, impact.Groups[0].IsCurrentGroup)

	c, _ = newBanByDiscordNameContext(b.host.ID, `{"discord_name":"`+*b.target.DiscordName+`"}`)
	h.BanByDiscordNameHandler(c)
	require.Equal(t, http.StatusNoContent, c.Writer.Status())
	assert.Equal(t, 0, b.count(t, `SELECT COUNT(*) FROM lobbies WHERE event_id = $1`, eventID))
	assert.Equal(t, 0, b.count(t, `SELECT COUNT(*) FROM registrations WHERE event_id = $1 AND user_id = $2`, eventID, b.target.ID))

	c, w = newListMyBansContext(b.host.ID, "")
	h.ListMyBansHandler(c)
	require.Equal(t, http.StatusOK, w.Code)
	var list struct {
		Bans    []model.HostBan `json:"bans"`
		HasMore bool            `json:"has_more"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	require.Len(t, list.Bans, 1)
	require.NotNil(t, list.Bans[0].UserID)
	assert.Equal(t, b.target.ID, *list.Bans[0].UserID)
	assert.False(t, list.HasMore)

	_, err := b.tx.Exec(context.Background(), `UPDATE event_groups SET registration_open = true WHERE id = $1`, groupID)
	require.NoError(t, err)
	c, w = test_util.NewGinContext(http.MethodPut, "/registrations/x/me")
	test_util.WithUserIDString(c, b.target.ID)
	c.Params = gin.Params{{Key: "eventId", Value: eventID.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"can_substitute":false,"can_lobby_host":false}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h.UpsertMyRegistrationHandler(c)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

// End to end: the started-series block, self-ban and unknown usernames behave as in the event flow,
// and capitals in the username don't matter.
func TestBanByDiscordNameHandlers_Integration_SameRules(t *testing.T) {
	b := newBanIntegration(t)
	groupID, _ := b.game(t, -time.Hour)
	upcoming := b.addEventToGroup(t, groupID, time.Hour)
	b.placeTargetOnTeam(t, upcoming)
	h := newTestHandler(t, b.s, nil, "")

	c, w := newBanByDiscordNameContext(b.host.ID, `{"discord_name":"`+*b.target.DiscordName+`"}`)
	h.BanByDiscordNameHandler(c)
	assert.Equal(t, http.StatusConflict, w.Code)

	c, w = newBanByDiscordNameContext(b.host.ID, `{"discord_name":"`+*b.host.DiscordName+`"}`)
	h.BanByDiscordNameHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)

	c, w = newMyBanImpactContext(b.host.ID, strings.ToUpper(*b.target.DiscordName))
	h.GetMyBanImpactHandler(c)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"blocked":true`)

	c, w = newMyBanImpactContext(b.host.ID, (*b.target.DiscordName)[:4])
	h.GetMyBanImpactHandler(c)
	assert.Equal(t, http.StatusNotFound, w.Code)

	assert.Equal(t, 0, b.count(t, `SELECT COUNT(*) FROM host_bans WHERE host_id = $1`, b.host.ID))
	assert.Equal(t, 1, b.count(t, `SELECT COUNT(*) FROM registrations WHERE event_id = $1 AND user_id = $2`, upcoming, b.target.ID))
}

// newUnbanContext builds DELETE /users/me/bans/:banId for actorID.
func newUnbanContext(actorID uuid.UUID, banID string) (*gin.Context, *httptest.ResponseRecorder) {
	c, w := test_util.NewGinContext(http.MethodDelete, "/users/me/bans/x")
	test_util.WithUserIDString(c, actorID)
	c.Params = gin.Params{{Key: "banId", Value: banID}}
	return c, w
}

func TestUnbanHandler_Success(t *testing.T) {
	hostID, banID := uuid.New(), uuid.New()
	logs := captureSlog(t)
	c, w := newUnbanContext(hostID, banID.String())
	h := newTestHandler(t, &store.MockStore{
		DeleteHostBanFn: func(_ context.Context, inHost, inBan uuid.UUID) error {
			assert.Equal(t, hostID, inHost)
			assert.Equal(t, banID, inBan)
			return nil
		},
	}, nil, "")

	h.UnbanHandler(c)

	assert.Equal(t, http.StatusNoContent, c.Writer.Status())
	assert.Empty(t, w.Body.String())
	assert.Contains(t, logs.messages, "user unbanned")
	assert.True(t, logs.hasLevel(slog.LevelInfo))
}

func TestUnbanHandler_Errors(t *testing.T) {
	cases := []struct {
		name    string
		banID   string
		err     error
		status  int
		message string
		level   slog.Level
	}{
		{"invalid ban id", "nope", nil, http.StatusBadRequest, "banId must be a valid UUID", slog.LevelWarn},
		{"not found", uuid.NewString(), store.ErrHostBanNotFound, http.StatusNotFound, "Ban not found", slog.LevelWarn},
		{"db failure", uuid.NewString(), errors.New("boom"), http.StatusInternalServerError, "Failed to unban player", slog.LevelError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureSlog(t)
			c, w := newUnbanContext(uuid.New(), tc.banID)
			mock := &store.MockStore{}
			if tc.err != nil {
				mock.DeleteHostBanFn = func(context.Context, uuid.UUID, uuid.UUID) error { return tc.err }
			}
			newTestHandler(t, mock, nil, "").UnbanHandler(c)
			assert.Equal(t, tc.status, w.Code)
			assert.JSONEq(t, `{"status":"error","message":"`+tc.message+`"}`, w.Body.String())
			assert.True(t, logs.hasLevel(tc.level))
			assert.NotContains(t, logs.messages, "user unbanned")
		})
	}
}

// End to end: a host can't lift another host's ban, and lifting their own restores the player's
// access to the host's events (the player is then only subject to the normal registration rules).
func TestUnbanHandler_Integration(t *testing.T) {
	b := newBanIntegration(t)
	groupID, eventID := b.game(t, 24*time.Hour)
	_, err := b.tx.Exec(context.Background(), `UPDATE event_groups SET registration_open = true WHERE id = $1`, groupID)
	require.NoError(t, err)
	_, err = b.s.BanUserByDiscordName(context.Background(), b.host.ID, *b.target.DiscordName, matchmaking.Settings{})
	require.NoError(t, err)
	var banID uuid.UUID
	require.NoError(t, b.tx.QueryRow(context.Background(), `SELECT id FROM host_bans WHERE host_id = $1`, b.host.ID).Scan(&banID))
	h := newTestHandler(t, b.s, nil, "")

	register := func() *httptest.ResponseRecorder {
		c, w := test_util.NewGinContext(http.MethodPut, "/registrations/x/me")
		test_util.WithUserIDString(c, b.target.ID)
		c.Params = gin.Params{{Key: "eventId", Value: eventID.String()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`{"can_substitute":false,"can_lobby_host":false}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h.UpsertMyRegistrationHandler(c)
		return w
	}
	const bannedBody = `{"status":"error","message":"You don't have access to this event.","details":{"code":"event_access_denied"}}`

	w := register()
	require.Equal(t, http.StatusForbidden, w.Code)
	assert.JSONEq(t, bannedBody, w.Body.String())

	stranger := createHandlerTestUser(t, b.s)
	c, w := newUnbanContext(stranger.ID, banID.String())
	h.UnbanHandler(c)
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Equal(t, 1, b.count(t, `SELECT COUNT(*) FROM host_bans WHERE id = $1`, banID))

	c, _ = newUnbanContext(b.host.ID, banID.String())
	h.UnbanHandler(c)
	require.Equal(t, http.StatusNoContent, c.Writer.Status())
	assert.Equal(t, 0, b.count(t, `SELECT COUNT(*) FROM host_bans WHERE id = $1`, banID))

	w = register()
	assert.NotEqual(t, http.StatusForbidden, w.Code)
	assert.NotContains(t, w.Body.String(), "event_access_denied")
}
