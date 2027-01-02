package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

// newBanImpactContext builds GET /events/:groupId/bans/:userId/impact for actorID.
func newBanImpactContext(actorID uuid.UUID, groupID, userID string) (*gin.Context, *httptest.ResponseRecorder) {
	c, w := test_util.NewGinContext(http.MethodGet, "/events/x/bans/y/impact")
	test_util.WithUserIDString(c, actorID)
	c.Params = gin.Params{{Key: "groupId", Value: groupID}, {Key: "userId", Value: userID}}
	return c, w
}

// newBanPlayerContext builds POST /events/:groupId/bans with a raw JSON body for actorID.
func newBanPlayerContext(actorID uuid.UUID, groupID, body string) (*gin.Context, *httptest.ResponseRecorder) {
	c, w := test_util.NewGinContext(http.MethodPost, "/events/x/bans")
	test_util.WithUserIDString(c, actorID)
	c.Params = gin.Params{{Key: "groupId", Value: groupID}}
	c.Request.Body = io.NopCloser(strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	return c, w
}

func TestGetBanImpactHandler_Success(t *testing.T) {
	hostID, groupID, targetID, otherGroup := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	logs := captureSlog(t)
	c, w := newBanImpactContext(hostID, groupID.String(), targetID.String())
	h := newTestHandler(t, &store.MockStore{
		GetBanImpactFn: func(_ context.Context, inGroup, inHost, inTarget uuid.UUID) (model.BanImpact, error) {
			assert.Equal(t, groupID, inGroup)
			assert.Equal(t, hostID, inHost)
			assert.Equal(t, targetID, inTarget)
			return model.BanImpact{Blocked: true, Groups: []model.BanImpactGroup{{
				GroupID: otherGroup, Name: "Friday", RegistrationCount: 2,
				BlockedByTeam: true, BlockingGameNumbers: []int{2},
			}}}, nil
		},
	}, nil, "")

	h.GetBanImpactHandler(c)

	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"blocked":true,"groups":[{"group_id":"`+otherGroup.String()+`","name":"Friday","is_current_group":false,
		"registration_count":2,"teams_will_be_deleted":false,"blocked_by_team":true,"blocking_game_numbers":[2]}]}`, w.Body.String())
	assert.False(t, logs.hasLevel(slog.LevelWarn))
	assert.False(t, logs.hasLevel(slog.LevelError))
}

func TestBanPlayerHandler_Success(t *testing.T) {
	hostID, groupID, targetID := uuid.New(), uuid.New(), uuid.New()
	logs := captureSlog(t)
	c, w := newBanPlayerContext(hostID, groupID.String(), `{"user_id":"`+targetID.String()+`"}`)
	h := newTestHandler(t, &store.MockStore{
		BanUserFromHostEventsFn: func(_ context.Context, inGroup, inHost, inTarget uuid.UUID, settings matchmaking.Settings) error {
			assert.Equal(t, groupID, inGroup)
			assert.Equal(t, hostID, inHost)
			assert.Equal(t, targetID, inTarget)
			assert.NotZero(t, settings.FairnessReferenceTierCount, "handler must forward its matchmaking settings")
			return nil
		},
	}, nil, "")

	h.BanPlayerHandler(c)

	// c.Status without a body is not flushed to the recorder; read the writer's status instead.
	assert.Equal(t, http.StatusNoContent, c.Writer.Status())
	assert.Empty(t, w.Body.String())
	assert.True(t, logs.hasLevel(slog.LevelInfo))
	assert.Contains(t, logs.messages, "user banned")
}

// E1-E5, E8 and the 409 block, on both endpoints.
func TestBanHandlers_StoreErrors(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		status  int
		message string
		level   slog.Level
	}{
		{"forbidden", store.ErrForbidden, http.StatusForbidden, "Only the host can ban players", slog.LevelWarn},
		{"self", store.ErrCannotBanSelf, http.StatusBadRequest, "You can't ban yourself", slog.LevelWarn},
		{"blocked", store.ErrBanBlockedByTeam, http.StatusConflict, "Swap this player with a substitute before banning", slog.LevelWarn},
		{"target not found", store.ErrBanTargetNotFound, http.StatusNotFound, "Player not found", slog.LevelWarn},
		{"group not found", store.ErrEventGroupNotFound, http.StatusNotFound, "Event group not found", slog.LevelWarn},
		{"db failure preview", errors.New("boom"), http.StatusInternalServerError, "Failed to preview ban", slog.LevelError},
	}
	for _, tc := range cases {
		t.Run("impact/"+tc.name, func(t *testing.T) {
			logs := captureSlog(t)
			c, w := newBanImpactContext(uuid.New(), uuid.NewString(), uuid.NewString())
			h := newTestHandler(t, &store.MockStore{
				GetBanImpactFn: func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (model.BanImpact, error) {
					return model.BanImpact{}, tc.err
				},
			}, nil, "")
			h.GetBanImpactHandler(c)
			assert.Equal(t, tc.status, w.Code)
			assert.JSONEq(t, `{"status":"error","message":"`+tc.message+`"}`, w.Body.String())
			assert.True(t, logs.hasLevel(tc.level))
		})

		banMessage := tc.message
		if tc.status == http.StatusInternalServerError {
			banMessage = "Failed to ban player"
		}
		t.Run("ban/"+tc.name, func(t *testing.T) {
			logs := captureSlog(t)
			c, w := newBanPlayerContext(uuid.New(), uuid.NewString(), `{"user_id":"`+uuid.NewString()+`"}`)
			h := newTestHandler(t, &store.MockStore{
				BanUserFromHostEventsFn: func(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, matchmaking.Settings) error {
					return tc.err
				},
			}, nil, "")
			h.BanPlayerHandler(c)
			assert.Equal(t, tc.status, w.Code)
			assert.JSONEq(t, `{"status":"error","message":"`+banMessage+`"}`, w.Body.String())
			assert.True(t, logs.hasLevel(tc.level))
			assert.False(t, logs.hasLevel(slog.LevelInfo), "no success log on failure")
		})
	}
}

// E6/E7: malformed input is rejected before the store (an empty MockStore panics if called).
func TestBanHandlers_Validation(t *testing.T) {
	impactCases := []struct{ name, groupID, userID, message string }{
		{"bad group id", "nope", uuid.NewString(), "groupId must be a valid UUID"},
		{"bad user id", uuid.NewString(), "nope", "userId must be a valid UUID"},
	}
	for _, tc := range impactCases {
		t.Run("impact/"+tc.name, func(t *testing.T) {
			logs := captureSlog(t)
			c, w := newBanImpactContext(uuid.New(), tc.groupID, tc.userID)
			newTestHandler(t, &store.MockStore{}, nil, "").GetBanImpactHandler(c)
			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.JSONEq(t, `{"status":"error","message":"`+tc.message+`"}`, w.Body.String())
			assert.True(t, logs.hasLevel(slog.LevelWarn))
		})
	}

	banCases := []struct{ name, groupID, body, message string }{
		{"bad group id", "nope", `{"user_id":"` + uuid.NewString() + `"}`, "groupId must be a valid UUID"},
		{"malformed json", uuid.NewString(), `not-json`, "Improper json or json value types"},
		{"wrong user_id type", uuid.NewString(), `{"user_id":5}`, "Improper json or json value types"},
		{"missing user_id", uuid.NewString(), `{}`, "user_id must be a valid UUID"},
		{"bad user_id", uuid.NewString(), `{"user_id":"nope"}`, "user_id must be a valid UUID"},
	}
	for _, tc := range banCases {
		t.Run("ban/"+tc.name, func(t *testing.T) {
			logs := captureSlog(t)
			c, w := newBanPlayerContext(uuid.New(), tc.groupID, tc.body)
			newTestHandler(t, &store.MockStore{}, nil, "").BanPlayerHandler(c)
			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.JSONEq(t, `{"status":"error","message":"`+tc.message+`"}`, w.Body.String())
			assert.True(t, logs.hasLevel(slog.LevelWarn))
		})
	}
}

// R1 (handler level): both registration endpoints return the ban message at WARN.
func TestRegistrationHandlers_BannedByHostMessage(t *testing.T) {
	const want = `{"status":"error","message":"You can't register for this host's events"}`
	eventID, groupID := uuid.New(), uuid.New()

	t.Run("single game", func(t *testing.T) {
		logs := captureSlog(t)
		c, w := test_util.NewGinContext(http.MethodPut, "/registrations/x/me")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "eventId", Value: eventID.String()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`{"can_substitute":false,"can_lobby_host":false}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{
			UpsertRegistrationForEventFn: func(context.Context, uuid.UUID, uuid.UUID, bool, bool, *string) error {
				return store.ErrBannedByHost
			},
		}, nil, "")
		h.UpsertMyRegistrationHandler(c)
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.JSONEq(t, want, w.Body.String())
		assert.True(t, logs.hasLevel(slog.LevelWarn))
		assert.False(t, logs.hasLevel(slog.LevelError))
	})

	t.Run("series", func(t *testing.T) {
		logs := captureSlog(t)
		c, w := test_util.NewGinContext(http.MethodPut, "/registrations/group/x/me")
		test_util.WithUserIDString(c, uuid.New())
		c.Params = gin.Params{{Key: "groupId", Value: groupID.String()}}
		c.Request.Body = io.NopCloser(strings.NewReader(`{"events":[{"event_id":"` + eventID.String() + `","can_substitute":false,"can_lobby_host":false}]}`))
		c.Request.Header.Set("Content-Type", "application/json")
		h := newTestHandler(t, &store.MockStore{
			UpsertRegistrationsForGroupFn: func(context.Context, uuid.UUID, uuid.UUID, []store.RegistrationUpsertItem, *string) error {
				return store.ErrBannedByHost
			},
		}, nil, "")
		h.UpsertMyGroupRegistrationsHandler(c)
		assert.Equal(t, http.StatusForbidden, w.Code)
		assert.JSONEq(t, want, w.Body.String())
		assert.True(t, logs.hasLevel(slog.LevelWarn))
	})
}

// banIntegration is a transaction-backed store plus raw access for seeding and assertions.
type banIntegration struct {
	s      *store.PostgresStore
	tx     pgx.Tx
	host   model.User
	target model.User
	modeID uuid.UUID
}

func newBanIntegration(t *testing.T) banIntegration {
	t.Helper()
	pool := test_util.GetTestPool(t)
	t.Cleanup(func() { pool.Close() })
	tx, err := pool.Begin(context.Background())
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	s := store.NewPostgresStoreFromTx(tx)
	return banIntegration{
		s:      s,
		tx:     tx,
		host:   createHandlerTestUser(t, s),
		target: createHandlerTestUser(t, s),
		modeID: firstHandlerMode(t, s).ID,
	}
}

// game inserts a one-game series owned by the host starting at offset from now.
func (b banIntegration) game(t *testing.T, offset time.Duration) (uuid.UUID, uuid.UUID) {
	t.Helper()
	groupID, eventID := uuid.New(), uuid.New()
	ctx := context.Background()
	_, err := b.tx.Exec(ctx, `INSERT INTO event_groups (id, owner_id, sub_min, registration_open, region, sort_logic, name, created_at, updated_at)
		VALUES ($1, $2, 0, false, 'AMER', 'balanced', 'Scrims', NOW(), NOW())`, groupID, b.host.ID)
	require.NoError(t, err)
	_, err = b.tx.Exec(ctx, `INSERT INTO events (id, group_id, start_time, game_mode_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, NOW(), NOW())`, eventID, groupID, time.Now().UTC().Add(offset), b.modeID)
	require.NoError(t, err)
	return groupID, eventID
}

// addEventToGroup adds another game to groupID at offset from now.
func (b banIntegration) addEventToGroup(t *testing.T, groupID uuid.UUID, offset time.Duration) uuid.UUID {
	t.Helper()
	eventID := uuid.New()
	_, err := b.tx.Exec(context.Background(), `INSERT INTO events (id, group_id, start_time, game_mode_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, NOW(), NOW())`, eventID, groupID, time.Now().UTC().Add(offset), b.modeID)
	require.NoError(t, err)
	return eventID
}

// placeTargetOnTeam registers the target for eventID and puts them on team 1 of a new lobby.
func (b banIntegration) placeTargetOnTeam(t *testing.T, eventID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	_, err := b.tx.Exec(ctx, `INSERT INTO registrations (event_id, user_id, created_at, updated_at) VALUES ($1, $2, NOW(), NOW())`, eventID, b.target.ID)
	require.NoError(t, err)
	lobbyID := uuid.New()
	_, err = b.tx.Exec(ctx, `INSERT INTO lobbies (id, event_id, created_at, updated_at) VALUES ($1, $2, NOW(), NOW())`, lobbyID, eventID)
	require.NoError(t, err)
	_, err = b.tx.Exec(ctx, `INSERT INTO players (lobby_id, user_id, team_number, event_id, created_at, updated_at) VALUES ($1, $2, 1, $3, NOW(), NOW())`, lobbyID, b.target.ID, eventID)
	require.NoError(t, err)
}

func (b banIntegration) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, b.tx.QueryRow(context.Background(), query, args...).Scan(&n))
	return n
}

// I4 + B4 end to end: preview reports team deletion, then the ban deletes the teams.
func TestBanHandlers_Integration_TeamsDeleted(t *testing.T) {
	b := newBanIntegration(t)
	groupID, eventID := b.game(t, 24*time.Hour)
	b.placeTargetOnTeam(t, eventID)
	h := newTestHandler(t, b.s, nil, "")

	c, w := newBanImpactContext(b.host.ID, groupID.String(), b.target.ID.String())
	h.GetBanImpactHandler(c)
	require.Equal(t, http.StatusOK, w.Code)
	var impact model.BanImpact
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &impact))
	require.Len(t, impact.Groups, 1)
	assert.True(t, impact.Groups[0].TeamsWillBeDeleted)
	assert.True(t, impact.Groups[0].IsCurrentGroup)
	assert.False(t, impact.Blocked)

	c, w = newBanPlayerContext(b.host.ID, groupID.String(), `{"user_id":"`+b.target.ID.String()+`"}`)
	h.BanPlayerHandler(c)
	require.Equal(t, http.StatusNoContent, c.Writer.Status())
	assert.Empty(t, w.Body.String())

	assert.Equal(t, 1, b.count(t, `SELECT COUNT(*) FROM host_bans WHERE host_id = $1 AND banned_user_id = $2`, b.host.ID, b.target.ID))
	assert.Equal(t, 0, b.count(t, `SELECT COUNT(*) FROM lobbies WHERE event_id = $1`, eventID))
	assert.Equal(t, 0, b.count(t, `SELECT COUNT(*) FROM registrations WHERE event_id = $1 AND user_id = $2`, eventID, b.target.ID))
}

// I5 + B5 end to end: a started series blocks the ban with 409 and nothing is written.
func TestBanHandlers_Integration_BlockedWritesNothing(t *testing.T) {
	b := newBanIntegration(t)
	groupID, _ := b.game(t, -time.Hour)
	upcoming := b.addEventToGroup(t, groupID, time.Hour)
	b.placeTargetOnTeam(t, upcoming)
	h := newTestHandler(t, b.s, nil, "")

	c, w := newBanImpactContext(b.host.ID, groupID.String(), b.target.ID.String())
	h.GetBanImpactHandler(c)
	require.Equal(t, http.StatusOK, w.Code)
	var impact model.BanImpact
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &impact))
	assert.True(t, impact.Blocked)
	require.Len(t, impact.Groups, 1)
	assert.Equal(t, []int{2}, impact.Groups[0].BlockingGameNumbers)

	logs := captureSlog(t)
	c, w = newBanPlayerContext(b.host.ID, groupID.String(), `{"user_id":"`+b.target.ID.String()+`"}`)
	h.BanPlayerHandler(c)
	require.Equal(t, http.StatusConflict, w.Code)
	assert.True(t, logs.hasLevel(slog.LevelWarn))

	assert.Equal(t, 0, b.count(t, `SELECT COUNT(*) FROM host_bans WHERE host_id = $1`, b.host.ID))
	assert.Equal(t, 1, b.count(t, `SELECT COUNT(*) FROM lobbies WHERE event_id = $1`, upcoming))
	assert.Equal(t, 1, b.count(t, `SELECT COUNT(*) FROM registrations WHERE event_id = $1 AND user_id = $2`, upcoming, b.target.ID))
}

// E1/E2 end to end with real ownership checks.
func TestBanHandlers_Integration_ForbiddenAndSelf(t *testing.T) {
	b := newBanIntegration(t)
	groupID, _ := b.game(t, 24*time.Hour)
	stranger := createHandlerTestUser(t, b.s)
	h := newTestHandler(t, b.s, nil, "")

	c, w := newBanPlayerContext(stranger.ID, groupID.String(), `{"user_id":"`+b.target.ID.String()+`"}`)
	h.BanPlayerHandler(c)
	assert.Equal(t, http.StatusForbidden, w.Code)

	c, w = newBanImpactContext(b.host.ID, groupID.String(), b.host.ID.String())
	h.GetBanImpactHandler(c)
	assert.Equal(t, http.StatusBadRequest, w.Code)

	assert.Equal(t, 0, b.count(t, `SELECT COUNT(*) FROM host_bans`+` WHERE host_id IN ($1, $2)`, b.host.ID, stranger.ID))
}

// R1/R2 end to end: a banned player can't register, even when only their Discord ID is on file.
func TestBanHandlers_Integration_BannedPlayerCannotRegister(t *testing.T) {
	for _, discordOnly := range []bool{false, true} {
		name := "by user id"
		if discordOnly {
			name = "by discord id only"
		}
		t.Run(name, func(t *testing.T) {
			b := newBanIntegration(t)
			groupID, eventID := b.game(t, 24*time.Hour)
			_, err := b.tx.Exec(context.Background(), `UPDATE event_groups SET registration_open = true WHERE id = $1`, groupID)
			require.NoError(t, err)
			require.NoError(t, b.s.BanUserFromHostEvents(context.Background(), groupID, b.host.ID, b.target.ID, matchmaking.Settings{}))
			if discordOnly {
				_, err := b.tx.Exec(context.Background(), `UPDATE host_bans SET banned_user_id = NULL WHERE host_id = $1`, b.host.ID)
				require.NoError(t, err)
			}
			h := newTestHandler(t, b.s, nil, "")

			c, w := test_util.NewGinContext(http.MethodPut, "/registrations/x/me")
			test_util.WithUserIDString(c, b.target.ID)
			c.Params = gin.Params{{Key: "eventId", Value: eventID.String()}}
			c.Request.Body = io.NopCloser(strings.NewReader(`{"can_substitute":false,"can_lobby_host":false}`))
			c.Request.Header.Set("Content-Type", "application/json")
			h.UpsertMyRegistrationHandler(c)
			assert.Equal(t, http.StatusForbidden, w.Code)

			c, w = test_util.NewGinContext(http.MethodPut, "/registrations/group/x/me")
			test_util.WithUserIDString(c, b.target.ID)
			c.Params = gin.Params{{Key: "groupId", Value: groupID.String()}}
			c.Request.Body = io.NopCloser(strings.NewReader(`{"events":[{"event_id":"` + eventID.String() + `","can_substitute":false,"can_lobby_host":false}]}`))
			c.Request.Header.Set("Content-Type", "application/json")
			h.UpsertMyGroupRegistrationsHandler(c)
			assert.Equal(t, http.StatusForbidden, w.Code)

			assert.Equal(t, 0, b.count(t, `SELECT COUNT(*) FROM registrations WHERE event_id = $1 AND user_id = $2`, eventID, b.target.ID))
		})
	}
}
