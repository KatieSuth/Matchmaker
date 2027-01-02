package handler_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KatieSuth/MatchmakerAPI/internal/handler"
	"github.com/KatieSuth/MatchmakerAPI/internal/matchmaking"
	"github.com/KatieSuth/MatchmakerAPI/internal/model"
	"github.com/KatieSuth/MatchmakerAPI/internal/store"
	"github.com/KatieSuth/MatchmakerAPI/internal/test_util"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// eventAccessDeniedBody is the full 403 body a banned viewer gets: no title, host or server names.
const eventAccessDeniedBody = `{"status":"error","message":"You don't have access to this event.","details":{"code":"event_access_denied"}}`

// banViewer records a ban of target by host through the real settings flow.
func banViewer(t *testing.T, s *store.PostgresStore, host, target model.User) {
	t.Helper()
	require.NotNil(t, target.DiscordName)
	_, err := s.BanUserByDiscordName(context.Background(), host.ID, *target.DiscordName, matchmaking.Settings{})
	require.NoError(t, err)
}

// getAccess calls GET /events/:groupId/access as viewer.
func getAccess(h *handler.Handler, groupID, viewer uuid.UUID) *httptest.ResponseRecorder {
	c, w := test_util.NewGinContext(http.MethodGet, "/events/"+groupID.String()+"/access")
	test_util.WithUserIDString(c, viewer)
	c.Params = gin.Params{{Key: "groupId", Value: groupID.String()}}
	h.GetEventGroupAccessHandler(c)
	return w
}

// A banned viewer of a Discord-locked event gets the generic denial, not the lock details, and
// Discord is never consulted.
func TestEventAccess_BannedViewerGetsGenericDenial(t *testing.T) {
	s := handlerTxStore(t)
	host := createHandlerTestUser(t, s)
	guest := createHandlerTestUser(t, s)
	groupID, _ := lockedGroup(t, s, host, []model.DiscordGuild{{ID: "g1", Name: "Alpha"}})
	banViewer(t, s, host, guest)
	logs := captureSlog(t)

	h := newTestHandlerWithDiscord(t, s, nil, "", "", &fakeDiscordAPI{listErr: errors.New("should not call discord")})
	w := getAccess(h, groupID, guest.ID)

	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.JSONEq(t, eventAccessDeniedBody, w.Body.String())
	assert.NotContains(t, w.Body.String(), "Locked Scrims")
	assert.NotContains(t, w.Body.String(), "Alpha")
	assert.True(t, logs.hasLevel(slog.LevelWarn))
	assert.False(t, logs.hasLevel(slog.LevelError))
	assert.Contains(t, logs.messages, "event access denied: viewer banned by host")
}

// The ban applies to unlocked events too, and to the event detail endpoint, not only the gate.
func TestEventAccess_BannedViewerDeniedOnUnlockedEventDetail(t *testing.T) {
	s := handlerTxStore(t)
	host := createHandlerTestUser(t, s)
	guest := createHandlerTestUser(t, s)
	groupID, _ := lockedGroup(t, s, host, nil)
	banViewer(t, s, host, guest)

	h := newTestHandler(t, s, nil, "")
	assert.Equal(t, http.StatusForbidden, getAccess(h, groupID, guest.ID).Code)

	c, w := test_util.NewGinContext(http.MethodGet, "/events/"+groupID.String())
	test_util.WithUserIDString(c, guest.ID)
	c.Params = gin.Params{{Key: "groupId", Value: groupID.String()}}
	h.GetEventGroupHandler(c)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.JSONEq(t, eventAccessDeniedBody, w.Body.String())
}

// A ban recorded only by Discord ID (the banned account was deleted and recreated) still denies access.
func TestEventAccess_BannedByDiscordIDOnly(t *testing.T) {
	b := newBanIntegration(t)
	groupID, _ := b.game(t, 24*time.Hour)
	banViewer(t, b.s, b.host, b.target)
	_, err := b.tx.Exec(context.Background(), `UPDATE host_bans SET banned_user_id = NULL WHERE host_id = $1`, b.host.ID)
	require.NoError(t, err)

	w := getAccess(newTestHandler(t, b.s, nil, ""), groupID, b.target.ID)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.JSONEq(t, eventAccessDeniedBody, w.Body.String())
}

// Bans are per host: another host's events stay open, and the host still opens their own event.
func TestEventAccess_BanScopedToHost(t *testing.T) {
	s := handlerTxStore(t)
	host := createHandlerTestUser(t, s)
	otherHost := createHandlerTestUser(t, s)
	guest := createHandlerTestUser(t, s)
	hostGroup, _ := lockedGroup(t, s, host, nil)
	otherGroup, _ := lockedGroup(t, s, otherHost, nil)
	banViewer(t, s, host, guest)

	h := newTestHandler(t, s, nil, "")
	assert.Equal(t, http.StatusOK, getAccess(h, otherGroup, guest.ID).Code)
	assert.Equal(t, http.StatusOK, getAccess(h, hostGroup, host.ID).Code)
	assert.Equal(t, http.StatusOK, getAccess(h, hostGroup, createHandlerTestUser(t, s).ID).Code)
}

// Both registration endpoints refuse a banned viewer with the same generic denial and write nothing.
func TestEventAccess_BannedViewerCannotRegister(t *testing.T) {
	s := handlerTxStore(t)
	host := createHandlerTestUser(t, s)
	guest := createHandlerTestUser(t, s)
	groupID, eventID := lockedGroup(t, s, host, nil)
	banViewer(t, s, host, guest)
	h := newTestHandler(t, s, nil, "")

	c, w := test_util.NewGinContext(http.MethodPut, "/registrations/"+eventID.String()+"/me")
	test_util.WithUserIDString(c, guest.ID)
	c.Params = gin.Params{{Key: "eventId", Value: eventID.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"can_substitute":true,"can_lobby_host":false,"duo_request":""}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h.UpsertMyRegistrationHandler(c)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.JSONEq(t, eventAccessDeniedBody, w.Body.String())

	c, w = test_util.NewGinContext(http.MethodPut, "/registrations/group/"+groupID.String()+"/me")
	test_util.WithUserIDString(c, guest.ID)
	c.Params = gin.Params{{Key: "groupId", Value: groupID.String()}}
	c.Request.Body = io.NopCloser(strings.NewReader(`{"duo_request":"","events":[{"event_id":"` + eventID.String() + `","can_substitute":true,"can_lobby_host":false}]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	h.UpsertMyGroupRegistrationsHandler(c)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.JSONEq(t, eventAccessDeniedBody, w.Body.String())

	detail, err := s.GetEventGroupDetail(context.Background(), groupID, host.ID)
	require.NoError(t, err)
	for _, ev := range detail.Events {
		assert.Empty(t, ev.Registrations)
	}
}

// The ban lookup runs with the group's owner ID, and a failure is a 500, not a silent allow.
func TestEventAccess_BanCheckStoreError(t *testing.T) {
	ownerID := uuid.New()
	viewerID := uuid.New()
	var gotHost, gotUser uuid.UUID
	logs := captureSlog(t)
	h := newTestHandler(t, &store.MockStore{
		GetEventGroupAccessMetaFn: func(context.Context, uuid.UUID) (uuid.UUID, string, bool, error) {
			return ownerID, "t", false, nil
		},
		IsUserBannedByHostFn: func(_ context.Context, hostID, userID uuid.UUID) (bool, error) {
			gotHost, gotUser = hostID, userID
			return false, errors.New("db down")
		},
	}, nil, "")

	w := getAccess(h, uuid.New(), viewerID)
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.JSONEq(t, `{"status":"error","message":"Failed to verify event access"}`, w.Body.String())
	assert.True(t, logs.hasLevel(slog.LevelError))
	assert.Equal(t, ownerID, gotHost)
	assert.Equal(t, viewerID, gotUser)
}

// The owner is never checked against bans (they can't be banned from their own events).
func TestEventAccess_OwnerSkipsBanCheck(t *testing.T) {
	ownerID := uuid.New()
	h := newTestHandler(t, &store.MockStore{
		GetEventGroupAccessMetaFn: func(context.Context, uuid.UUID) (uuid.UUID, string, bool, error) {
			return ownerID, "t", false, nil
		},
		IsUserBannedByHostFn: func(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
			t.Fatal("owner must not be checked against bans")
			return false, nil
		},
	}, nil, "")
	assert.Equal(t, http.StatusOK, getAccess(h, uuid.New(), ownerID).Code)
}
