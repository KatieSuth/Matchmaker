package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/KatieSuth/MatchmakerAPI/internal/model"
	"github.com/KatieSuth/MatchmakerAPI/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// bannedByHostMessage is the client-facing reason a banned user's registration is rejected.
const bannedByHostMessage = "You can't register for this host's events"

type banPlayerRequest struct {
	UserID string `json:"user_id"`
}

// banTargetNotFoundMessage is the 404 message when a ban started from an event names an unknown player.
const banTargetNotFoundMessage = "Player not found"

// banDiscordNameNotFoundMessage is the 404 message when no account has that Discord username.
const banDiscordNameNotFoundMessage = "No player found with that Discord username"

type banByDiscordNameRequest struct {
	DiscordName string `json:"discord_name"`
}

// writeBanStoreError maps host-ban store errors to HTTP responses and logs them; op names the
// operation in log messages and notFoundMessage is the client message for ErrBanTargetNotFound.
// groupID and targetUserID may be uuid.Nil when unknown (e.g. bans started from settings).
func writeBanStoreError(c *gin.Context, err error, op, notFoundMessage string, hostID, groupID, targetUserID uuid.UUID) {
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
		c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"status": "error", "message": notFoundMessage})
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
		writeBanStoreError(c, err, "preview ban", banTargetNotFoundMessage, hostID, groupID, targetUserID)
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
		writeBanStoreError(c, err, "ban player", banTargetNotFoundMessage, hostID, groupID, targetUserID)
		return
	}

	slog.InfoContext(ctx, "user banned", "host_id", hostID, "group_id", groupID, "banned_user_id", targetUserID)
	c.Status(http.StatusNoContent)
}

// GET /users/me/bans
// Lists the current user's bans (players barred from the events they host), newest first, with
// cursor pagination.
func (h *Handler) ListMyBansHandler(c *gin.Context) {
	type Response struct {
		Bans       []model.HostBan `json:"bans"`
		HasMore    bool            `json:"has_more"`
		NextCursor string          `json:"next_cursor"`
	}

	hostID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()

	bans, hasMore, nextCursor, err := h.store.ListHostBans(ctx, hostID, c.Query("cursor"))
	if err != nil {
		if errors.Is(err, store.ErrInvalidCursor) {
			slog.WarnContext(ctx, "invalid cursor in ListMyBansHandler", "host_id", hostID, "error", err)
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"status": "error", "message": "invalid cursor"})
			return
		}
		slog.ErrorContext(ctx, "failed to list bans", "host_id", hostID, "error", err)
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Failed to load banned players"})
		return
	}

	c.JSON(http.StatusOK, Response{Bans: bans, HasMore: hasMore, NextCursor: nextCursor})
}

// GET /users/me/bans/impact?discord_name=
// Previews banning the player with this Discord username (ignoring case) from all of the current
// user's events, using the same rules as GetBanImpactHandler. Surrounding whitespace is ignored.
func (h *Handler) GetMyBanImpactHandler(c *gin.Context) {
	hostID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	discordName, ok := requireBanDiscordName(c, hostID, c.Query("discord_name"), "GetMyBanImpactHandler")
	if !ok {
		return
	}

	impact, err := h.store.GetBanImpactByDiscordName(c.Request.Context(), hostID, discordName)
	if err != nil {
		writeBanStoreError(c, err, "preview ban", banDiscordNameNotFoundMessage, hostID, uuid.Nil, uuid.Nil)
		return
	}
	c.JSON(http.StatusOK, impact)
}

// POST /users/me/bans
// Bans the player with Discord username body.discord_name (ignoring case) from all of the current
// user's events, with the same checks and effects as BanPlayerHandler (see
// store.BanUserByDiscordName). 409 when they must be swapped off a team first.
func (h *Handler) BanByDiscordNameHandler(c *gin.Context) {
	hostID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()

	var body banByDiscordNameRequest
	if err := c.ShouldBindJSON(&body); err != nil {
		slog.WarnContext(ctx, "invalid request body in BanByDiscordNameHandler", banLogAttrs(hostID, uuid.Nil, uuid.Nil, err)...)
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"status": "error", "message": "Improper json or json value types"})
		return
	}
	discordName, ok := requireBanDiscordName(c, hostID, body.DiscordName, "BanByDiscordNameHandler")
	if !ok {
		return
	}

	bannedUserID, err := h.store.BanUserByDiscordName(ctx, hostID, discordName, h.matchmakingSettings)
	if err != nil {
		writeBanStoreError(c, err, "ban player", banDiscordNameNotFoundMessage, hostID, uuid.Nil, uuid.Nil)
		return
	}

	slog.InfoContext(ctx, "user banned", "host_id", hostID, "banned_user_id", bannedUserID)
	c.Status(http.StatusNoContent)
}

// DELETE /users/me/bans/:banId
// Lifts one of the current user's bans so the player can register for their events again. Players
// are not re-added to events the ban removed them from. 404 when the ban isn't the user's.
func (h *Handler) UnbanHandler(c *gin.Context) {
	hostID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()

	banID, err := uuid.Parse(c.Param("banId"))
	if err != nil {
		slog.WarnContext(ctx, "invalid banId in UnbanHandler", "host_id", hostID, "error", err)
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"status": "error", "message": "banId must be a valid UUID"})
		return
	}

	if err := h.store.DeleteHostBan(ctx, hostID, banID); err != nil {
		if errors.Is(err, store.ErrHostBanNotFound) {
			slog.WarnContext(ctx, "unban target not found", "host_id", hostID, "ban_id", banID, "error", err)
			c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"status": "error", "message": "Ban not found"})
			return
		}
		slog.ErrorContext(ctx, "failed to unban player", "host_id", hostID, "ban_id", banID, "error", err)
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Failed to unban player"})
		return
	}

	slog.InfoContext(ctx, "user unbanned", "host_id", hostID, "ban_id", banID)
	c.Status(http.StatusNoContent)
}

// requireBanDiscordName trims raw and writes a 400 (returning ok=false) when it is empty.
func requireBanDiscordName(c *gin.Context, hostID uuid.UUID, raw, handlerName string) (string, bool) {
	discordName := strings.TrimSpace(raw)
	if discordName == "" {
		slog.WarnContext(c.Request.Context(), "missing discord_name in "+handlerName, "host_id", hostID)
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"status": "error", "message": "discord_name is required"})
		return "", false
	}
	return discordName, true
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
