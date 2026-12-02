package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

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
)

// banTarget is the validated input for previewing or applying a ban.
type banTarget struct {
	discordID string
	rows      []db.ListHostUpcomingRegistrationsForUserRow
}

// loadBanTarget checks that hostID owns groupID and is not banning themselves, resolves the
// target's Discord ID, and loads the target's registrations in the host's upcoming games.
func (s *PostgresStore) loadBanTarget(ctx context.Context, groupID, hostID, targetUserID uuid.UUID) (banTarget, error) {
	group, err := s.q.GetEventGroupById(ctx, groupID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return banTarget{}, ErrEventGroupNotFound
		}
		return banTarget{}, fmt.Errorf("get event group: %w", err)
	}
	if group.OwnerID != hostID {
		return banTarget{}, ErrForbidden
	}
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
	return banTarget{discordID: *user.DiscordID, rows: rows}, nil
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

// BanUserFromHostEvents records a ban of targetUserID by hostID and removes the target from the
// host's upcoming games: series where they are on a team (and nothing has started) lose their
// teams, sub placements are removed and their lobbies recomputed, and every upcoming registration
// is deleted. Games that already started are left untouched. Returns ErrBanBlockedByTeam, writing
// nothing, when the target is on a team in a series that has partly started.
func (s *PostgresStore) BanUserFromHostEvents(ctx context.Context, groupID, hostID, targetUserID uuid.UUID, settings matchmaking.Settings) error {
	return s.WithTx(ctx, func(tx Store) error {
		txStore, ok := tx.(*PostgresStore)
		if !ok {
			return fmt.Errorf("unexpected tx store type %T", tx)
		}

		// Recomputed inside the transaction so a stale preview can't bypass the block.
		target, err := txStore.loadBanTarget(ctx, groupID, hostID, targetUserID)
		if err != nil {
			return err
		}
		impact := model.BuildBanImpact(target.rows, groupID)
		if impact.Blocked {
			return ErrBanBlockedByTeam
		}

		if _, err := txStore.q.UpsertHostBan(ctx, db.UpsertHostBanParams{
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
			if err := txStore.q.DeletePlayersByGroupId(ctx, &groupID); err != nil {
				return fmt.Errorf("delete players for banned player's series: %w", err)
			}
			if err := txStore.q.DeleteLobbiesByGroupId(ctx, &groupID); err != nil {
				return fmt.Errorf("delete lobbies for banned player's series: %w", err)
			}
			teamsDeleted[groupID] = true
		}

		for _, row := range target.rows {
			isSub := row.LobbyID != nil && row.TeamNumber == nil
			if isSub && !teamsDeleted[row.GroupID] {
				if err := txStore.q.DeletePlayer(ctx, db.DeletePlayerParams{
					LobbyID: *row.LobbyID,
					UserID:  targetUserID,
				}); err != nil {
					return fmt.Errorf("delete banned substitute: %w", err)
				}
				// Sub minimum is deliberately not enforced: a ban must always be able to go through.
				if err := txStore.recomputeLobbyAfterSwap(ctx, *row.LobbyID, settings, row.GameModeID); err != nil {
					return err
				}
			}
			if err := txStore.q.DeleteRegistration(ctx, db.DeleteRegistrationParams{
				EventID: row.EventID,
				UserID:  targetUserID,
			}); err != nil {
				return fmt.Errorf("delete banned player's registration: %w", err)
			}
		}
		return nil
	})
}

// requireNotBannedByHost returns ErrBannedByHost when userID (or their Discord account) is banned
// from hostID's events.
func requireNotBannedByHost(ctx context.Context, q *db.Queries, hostID, userID uuid.UUID) error {
	user, err := q.GetUserByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("get user for ban check: %w", err)
	}
	discordID := ""
	if user.DiscordID != nil {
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
