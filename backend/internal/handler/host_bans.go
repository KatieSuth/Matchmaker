package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/KatieSuth/MatchmakerAPI/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// bannedByHostMessage is the client-facing reason a banned user's registration is rejected.
const bannedByHostMessage = "You can't register for this host's events"

type banPlayerRequest struct {
	UserID string `json:"user_id"`
}

// writeBanStoreError maps host-ban store errors to HTTP responses and logs them; op names the
// operation in log messages.
func writeBanStoreError(c *gin.Context, err error, op string, hostID, groupID, targetUserID uuid.UUID) {
	ctx := c.Request.Context()
	switch {
	case errors.Is(err, store.ErrForbidden):
		slog.WarnContext(ctx, "forbidden "+op+" attempt", banLogAttrs(hostID, groupID, targetUserID, err)...)
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"status": "error", "message": "Only the host can ban players"})
	case errors.Is(err, store.ErrCannotBanSelf):
		slog.WarnContext(ctx, op+" rejected: host targeted themselves", banLogAttrs(hostID, groupID, targetUserID, err)...)
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"status": "error", "message": "You can't ban yourself"})
	case errors.Is(err, store.ErrBanBlockedByTeam):
		slog.WarnContext(ctx, op+" blocked: player is on a team in a started series", banLogAttrs(hostID, groupID, targetUserID, err)...)
		c.AbortWithStatusJSON(http.StatusConflict, gin.H{"status": "error", "message": "Swap this player with a substitute before banning"})
	case errors.Is(err, store.ErrBanTargetNotFound):
		slog.WarnContext(ctx, op+" target not found", banLogAttrs(hostID, groupID, targetUserID, err)...)
		c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"status": "error", "message": "Player not found"})
	case errors.Is(err, store.ErrEventGroupNotFound):
		slog.WarnContext(ctx, op+" event group not found", banLogAttrs(hostID, groupID, targetUserID, err)...)
		c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"status": "error", "message": "Event group not found"})
	default:
		slog.ErrorContext(ctx, "failed to "+op, banLogAttrs(hostID, groupID, targetUserID, err)...)
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Failed to " + op})
	}
}

// GET /events/:groupId/bans/:userId/impact
// Host-only. Previews which of the host's upcoming games a ban would remove the player from,
// which series would lose their teams, and whether the ban is blocked.
func (h *Handler) GetBanImpactHandler(c *gin.Context) {
	hostID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	groupID, targetUserID, ok := parseBanPathIDs(c, hostID, "GetBanImpactHandler")
	if !ok {
		return
	}

	impact, err := h.store.GetBanImpact(c.Request.Context(), groupID, hostID, targetUserID)
	if err != nil {
		writeBanStoreError(c, err, "preview ban", hostID, groupID, targetUserID)
		return
	}
	c.JSON(http.StatusOK, impact)
}

// POST /events/:groupId/bans
// Host-only. Bans body.user_id from all of the host's events and removes them from the host's
// upcoming games (see store.BanUserFromHostEvents). 409 when they must be swapped off a team first.
func (h *Handler) BanPlayerHandler(c *gin.Context) {
	hostID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	groupID, err := uuid.Parse(c.Param("groupId"))
	if err != nil {
		slog.WarnContext(ctx, "invalid groupId in BanPlayerHandler", banLogAttrs(hostID, uuid.Nil, uuid.Nil, err)...)
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"status": "error", "message": "groupId must be a valid UUID"})
		return
	}

	var body banPlayerRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		slog.WarnContext(ctx, "invalid request body in BanPlayerHandler", banLogAttrs(hostID, groupID, uuid.Nil, err)...)
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Improper json or json value types"})
		return
	}
	targetUserID, err := uuid.Parse(body.UserID)
	if err != nil {
		slog.WarnContext(ctx, "invalid user_id in BanPlayerHandler", banLogAttrs(hostID, groupID, uuid.Nil, err)...)
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"status": "error", "message": "user_id must be a valid UUID"})
		return
	}

	if err := h.store.BanUserFromHostEvents(ctx, groupID, hostID, targetUserID, h.matchmakingSettings); err != nil {
		writeBanStoreError(c, err, "ban player", hostID, groupID, targetUserID)
		return
	}

	slog.InfoContext(ctx, "user banned", "host_id", hostID, "group_id", groupID, "banned_user_id", targetUserID)
	c.Status(http.StatusNoContent)
}

// parseBanPathIDs parses :groupId and :userId, writing a 400 and returning ok=false on failure.
func parseBanPathIDs(c *gin.Context, hostID uuid.UUID, handlerName string) (groupID, targetUserID uuid.UUID, ok bool) {
	ctx := c.Request.Context()
	groupID, err := uuid.Parse(c.Param("groupId"))
	if err != nil {
		slog.WarnContext(ctx, "invalid groupId in "+handlerName, banLogAttrs(hostID, uuid.Nil, uuid.Nil, err)...)
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"status": "error", "message": "groupId must be a valid UUID"})
		return uuid.Nil, uuid.Nil, false
	}
	targetUserID, err = uuid.Parse(c.Param("userId"))
	if err != nil {
		slog.WarnContext(ctx, "invalid userId in "+handlerName, banLogAttrs(hostID, groupID, uuid.Nil, err)...)
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"status": "error", "message": "userId must be a valid UUID"})
		return uuid.Nil, uuid.Nil, false
	}
	return groupID, targetUserID, true
}

// banLogAttrs builds the structured log fields shared by ban handlers; nil IDs are omitted.
func banLogAttrs(hostID, groupID, targetUserID uuid.UUID, err error) []any {
	attrs := []any{"host_id", hostID}
	if groupID != uuid.Nil {
		attrs = append(attrs, "group_id", groupID)
	}
	if targetUserID != uuid.Nil {
		attrs = append(attrs, "target_user_id", targetUserID)
	}
	return append(attrs, "error", err)
}
