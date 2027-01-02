package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/KatieSuth/MatchmakerAPI/internal/db"
	"github.com/KatieSuth/MatchmakerAPI/internal/matchmaking"
	"github.com/KatieSuth/MatchmakerAPI/internal/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var (
	ErrCannotBanSelf     = errors.New("cannot ban yourself")
	ErrBannedByHost      = errors.New("user is banned by this host")
	ErrBanTargetNotFound = errors.New("ban target not found")
	// ErrBanBlockedByTeam: the player is on a team in an upcoming game of a series that has
	// already started, so the series' teams can't be deleted without erasing finished games.
	ErrBanBlockedByTeam = errors.New("ban blocked by team placement in a started series")
	// ErrHostBanNotFound: no ban with that ID belongs to the host (missing or another host's).
	ErrHostBanNotFound = errors.New("host ban not found")
)

// hostBansPageSize is the number of bans returned per page of a host's ban list.
const hostBansPageSize = 20

// banTarget is the validated input for previewing or applying a ban.
type banTarget struct {
	userID    uuid.UUID
	discordID string
	rows      []db.ListHostUpcomingRegistrationsForUserRow
}

// hostBansCursor is the keyset position (created_at DESC, id DESC) of the last ban on a page.
type hostBansCursor struct {
	CreatedAt time.Time `json:"created_at"`
	ID        uuid.UUID `json:"id"`
}

// requireGroupOwner returns ErrEventGroupNotFound when groupID doesn't exist and ErrForbidden
// when hostID doesn't own it.
func (s *PostgresStore) requireGroupOwner(ctx context.Context, groupID, hostID uuid.UUID) error {
	group, err := s.q.GetEventGroupById(ctx, groupID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrEventGroupNotFound
		}
		return fmt.Errorf("get event group: %w", err)
	}
	if group.OwnerID != hostID {
		return ErrForbidden
	}
	return nil
}

// loadBanTargetForHost applies the checks every ban goes through, however it was started: the
// host is not banning themselves and the target exists with a Discord ID. It then loads the
// target's registrations in the host's upcoming games.
func (s *PostgresStore) loadBanTargetForHost(ctx context.Context, hostID, targetUserID uuid.UUID) (banTarget, error) {
	if targetUserID == hostID {
		return banTarget{}, ErrCannotBanSelf
	}

	user, err := s.q.GetUserByID(ctx, targetUserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return banTarget{}, ErrBanTargetNotFound
		}
		return banTarget{}, fmt.Errorf("get ban target user: %w", err)
	}
	// The Discord ID is the durable ban key; without it the ban could not outlive the account.
	if user.DiscordID == nil || strings.TrimSpace(*user.DiscordID) == "" {
		return banTarget{}, ErrBanTargetNotFound
	}

	rows, err := s.q.ListHostUpcomingRegistrationsForUser(ctx, db.ListHostUpcomingRegistrationsForUserParams{
		HostID: hostID,
		UserID: targetUserID,
	})
	if err != nil {
		return banTarget{}, fmt.Errorf("list upcoming registrations for ban: %w", err)
	}
	return banTarget{userID: targetUserID, discordID: *user.DiscordID, rows: rows}, nil
}

// loadBanTarget checks that hostID owns groupID (the series the ban was started from), then
// applies the shared checks in loadBanTargetForHost.
func (s *PostgresStore) loadBanTarget(ctx context.Context, groupID, hostID, targetUserID uuid.UUID) (banTarget, error) {
	if err := s.requireGroupOwner(ctx, groupID, hostID); err != nil {
		return banTarget{}, err
	}
	return s.loadBanTargetForHost(ctx, hostID, targetUserID)
}

// resolveBanTargetByDiscordName finds the user with Discord username discordName, ignoring case,
// returning ErrBanTargetNotFound when there is none.
func (s *PostgresStore) resolveBanTargetByDiscordName(ctx context.Context, discordName string) (uuid.UUID, error) {
	// Discord usernames are always lowercase and are stored as Discord returns them, so lowercasing
	// the input makes the lookup case-insensitive while keeping the exact, indexed match.
	name := strings.ToLower(discordName)
	user, err := s.q.GetUserByName(ctx, &name)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, ErrBanTargetNotFound
		}
		return uuid.Nil, fmt.Errorf("get ban target by discord name: %w", err)
	}
	return user.ID, nil
}

// loadBanTargetByDiscordName resolves discordName to a user and applies the shared checks in
// loadBanTargetForHost.
func (s *PostgresStore) loadBanTargetByDiscordName(ctx context.Context, hostID uuid.UUID, discordName string) (banTarget, error) {
	targetUserID, err := s.resolveBanTargetByDiscordName(ctx, discordName)
	if err != nil {
		return banTarget{}, err
	}
	return s.loadBanTargetForHost(ctx, hostID, targetUserID)
}

// GetBanImpact previews what banning targetUserID from hostID's events would change, as seen
// from groupID (the series the host is viewing). It writes nothing.
func (s *PostgresStore) GetBanImpact(ctx context.Context, groupID, hostID, targetUserID uuid.UUID) (model.BanImpact, error) {
	target, err := s.loadBanTarget(ctx, groupID, hostID, targetUserID)
	if err != nil {
		return model.BanImpact{}, err
	}
	return model.BuildBanImpact(target.rows, groupID), nil
}

// GetBanImpactByDiscordName previews banning the user whose Discord username is exactly
// discordName from hostID's events, outside of any series (no group is marked current). It
// writes nothing.
func (s *PostgresStore) GetBanImpactByDiscordName(ctx context.Context, hostID uuid.UUID, discordName string) (model.BanImpact, error) {
	target, err := s.loadBanTargetByDiscordName(ctx, hostID, discordName)
	if err != nil {
		return model.BanImpact{}, err
	}
	return model.BuildBanImpact(target.rows, uuid.Nil), nil
}

// BanUserFromHostEvents bans targetUserID from hostID's events, started from the host's series
// groupID; see applyBan for what changes. Returns ErrBanBlockedByTeam, writing nothing, when the
// target is on a team in a series that has partly started.
func (s *PostgresStore) BanUserFromHostEvents(ctx context.Context, groupID, hostID, targetUserID uuid.UUID, settings matchmaking.Settings) error {
	return s.WithTx(ctx, func(tx Store) error {
		txStore, ok := tx.(*PostgresStore)
		if !ok {
			return fmt.Errorf("unexpected tx store type %T", tx)
		}
		// Loaded inside the transaction so a stale preview can't bypass the block.
		target, err := txStore.loadBanTarget(ctx, groupID, hostID, targetUserID)
		if err != nil {
			return err
		}
		return txStore.applyBan(ctx, hostID, target, groupID, settings)
	})
}

// BanUserByDiscordName bans the user whose Discord username is exactly discordName from hostID's
// events, with the same checks and effects as BanUserFromHostEvents but no originating series.
// Returns the banned user's ID.
func (s *PostgresStore) BanUserByDiscordName(ctx context.Context, hostID uuid.UUID, discordName string, settings matchmaking.Settings) (uuid.UUID, error) {
	var bannedUserID uuid.UUID
	err := s.WithTx(ctx, func(tx Store) error {
		txStore, ok := tx.(*PostgresStore)
		if !ok {
			return fmt.Errorf("unexpected tx store type %T", tx)
		}
		target, err := txStore.loadBanTargetByDiscordName(ctx, hostID, discordName)
		if err != nil {
			return err
		}
		if err := txStore.applyBan(ctx, hostID, target, uuid.Nil, settings); err != nil {
			return err
		}
		bannedUserID = target.userID
		return nil
	})
	if err != nil {
		return uuid.Nil, err
	}
	return bannedUserID, nil
}

// applyBan records hostID's ban of target and removes the target from the host's upcoming games:
// series where they are on a team (and nothing has started) lose their teams, sub placements are
// removed and their lobbies recomputed, and every upcoming registration is deleted. Games that
// already started are left untouched. currentGroupID only labels the impact. Returns
// ErrBanBlockedByTeam, writing nothing, when the target is on a team in a series that has partly
// started. Must run inside a transaction.
func (s *PostgresStore) applyBan(ctx context.Context, hostID uuid.UUID, target banTarget, currentGroupID uuid.UUID, settings matchmaking.Settings) error {
	impact := model.BuildBanImpact(target.rows, currentGroupID)
	if impact.Blocked {
		return ErrBanBlockedByTeam
	}

	targetUserID := target.userID
	if _, err := s.q.UpsertHostBan(ctx, db.UpsertHostBanParams{
		HostID:          hostID,
		BannedUserID:    &targetUserID,
		BannedDiscordID: target.discordID,
	}); err != nil {
		return fmt.Errorf("upsert host ban: %w", err)
	}

	teamsDeleted := make(map[uuid.UUID]bool)
	for _, group := range impact.Groups {
		if !group.TeamsWillBeDeleted {
			continue
		}
		groupID := group.GroupID
		if err := s.q.DeletePlayersByGroupId(ctx, &groupID); err != nil {
			return fmt.Errorf("delete players for banned player's series: %w", err)
		}
		if err := s.q.DeleteLobbiesByGroupId(ctx, &groupID); err != nil {
			return fmt.Errorf("delete lobbies for banned player's series: %w", err)
		}
		teamsDeleted[groupID] = true
	}

	for _, row := range target.rows {
		isSub := row.LobbyID != nil && row.TeamNumber == nil
		if isSub && !teamsDeleted[row.GroupID] {
			if err := s.q.DeletePlayer(ctx, db.DeletePlayerParams{
				LobbyID: *row.LobbyID,
				UserID:  targetUserID,
			}); err != nil {
				return fmt.Errorf("delete banned substitute: %w", err)
			}
			// Sub minimum is deliberately not enforced: a ban must always be able to go through.
			if err := s.recomputeLobbyAfterSwap(ctx, *row.LobbyID, settings, row.GameModeID); err != nil {
				return err
			}
		}
		if err := s.q.DeleteRegistration(ctx, db.DeleteRegistrationParams{
			EventID: row.EventID,
			UserID:  targetUserID,
		}); err != nil {
			return fmt.Errorf("delete banned player's registration: %w", err)
		}
	}
	return nil
}

// ListHostBans returns one page of hostID's bans, newest first. cursor is the opaque next_cursor
// from the previous page ("" for the first); a malformed cursor returns ErrInvalidCursor.
func (s *PostgresStore) ListHostBans(ctx context.Context, hostID uuid.UUID, cursor string) ([]model.HostBan, bool, string, error) {
	params := db.ListHostBansParams{HostID: hostID, LimitCount: hostBansPageSize + 1}
	if cursor != "" {
		parsed, err := decodeHostBansCursor(cursor)
		if err != nil {
			return nil, false, "", fmt.Errorf("%w: %v", ErrInvalidCursor, err)
		}
		params.HasCursor = true
		params.CursorTime = parsed.CreatedAt
		params.CursorID = parsed.ID
	}

	rows, err := s.q.ListHostBans(ctx, params)
	if err != nil {
		return nil, false, "", fmt.Errorf("list host bans: %w", err)
	}

	hasMore := len(rows) > hostBansPageSize
	if hasMore {
		rows = rows[:hostBansPageSize]
	}
	bans := model.MapDbListHostBansRowsToHostBans(rows)
	if !hasMore || len(bans) == 0 {
		return bans, false, "", nil
	}

	last := bans[len(bans)-1]
	return bans, true, encodeHostBansCursor(hostBansCursor{CreatedAt: last.CreatedAt, ID: last.ID}), nil
}

// DeleteHostBan lifts hostID's ban banID so the player can register for the host's events again.
// It does not restore registrations the ban removed. Returns ErrHostBanNotFound when the ban
// doesn't exist or belongs to another host, so other hosts' bans are indistinguishable from missing ones.
func (s *PostgresStore) DeleteHostBan(ctx context.Context, hostID, banID uuid.UUID) error {
	if _, err := s.q.DeleteHostBan(ctx, db.DeleteHostBanParams{ID: banID, HostID: hostID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrHostBanNotFound
		}
		return fmt.Errorf("delete host ban: %w", err)
	}
	return nil
}

// encodeHostBansCursor serializes a ban-list cursor as base64url JSON.
func encodeHostBansCursor(cursor hostBansCursor) string {
	payload, _ := json.Marshal(cursor)
	return base64.RawURLEncoding.EncodeToString(payload)
}

// decodeHostBansCursor parses a cursor from encodeHostBansCursor, rejecting missing fields.
func decodeHostBansCursor(cursor string) (hostBansCursor, error) {
	payload, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return hostBansCursor{}, err
	}
	var parsed hostBansCursor
	if err := json.Unmarshal(payload, &parsed); err != nil {
		return hostBansCursor{}, err
	}
	if parsed.ID == uuid.Nil || parsed.CreatedAt.IsZero() {
		return hostBansCursor{}, errors.New("cursor missing required fields")
	}
	return parsed, nil
}

// requireNotBannedByHost returns ErrBannedByHost when userID (or their Discord account) is banned
// from hostID's events.
func requireNotBannedByHost(ctx context.Context, q *db.Queries, hostID, userID uuid.UUID) error {
	user, err := q.GetUserByID(ctx, userID)
	// A missing user row can only match by user ID; it must not surface as ErrNoRows, which callers
	// would read as "event group not found".
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("get user for ban check: %w", err)
	}
	discordID := ""
	if err == nil && user.DiscordID != nil {
		discordID = *user.DiscordID
	}
	banned, err := q.IsUserBannedByHost(ctx, db.IsUserBannedByHostParams{
		HostID:    hostID,
		UserID:    userID,
		DiscordID: discordID,
	})
	if err != nil {
		return fmt.Errorf("check host ban: %w", err)
	}
	if banned {
		return ErrBannedByHost
	}
	return nil
}

// IsUserBannedByHost reports whether userID (or their Discord account) is banned from hostID's
// events, using the same rule that blocks registration.
func (s *PostgresStore) IsUserBannedByHost(ctx context.Context, hostID, userID uuid.UUID) (bool, error) {
	err := requireNotBannedByHost(ctx, s.q, hostID, userID)
	if errors.Is(err, ErrBannedByHost) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return false, nil
}
