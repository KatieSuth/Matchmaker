package model

import (
	"time"

	"github.com/KatieSuth/MatchmakerAPI/internal/db"
	"github.com/google/uuid"
)

// BanImpactGroup describes what banning a player does to one of the host's upcoming event series.
type BanImpactGroup struct {
	GroupID           uuid.UUID `json:"group_id"`
	Name              string    `json:"name"`
	IsCurrentGroup    bool      `json:"is_current_group"`
	RegistrationCount int       `json:"registration_count"`
	// TeamsWillBeDeleted is set when the player is on a team and no game in the series has started.
	TeamsWillBeDeleted bool `json:"teams_will_be_deleted"`
	// BlockedByTeam is set when the player is on a team in an upcoming game of a series that has
	// already started; deleting that series' teams would erase finished games, so the ban waits.
	BlockedByTeam       bool  `json:"blocked_by_team"`
	BlockingGameNumbers []int `json:"blocking_game_numbers"`
}

// BanImpact is the preview of a host ban across the host's upcoming games.
type BanImpact struct {
	Groups  []BanImpactGroup `json:"groups"`
	Blocked bool             `json:"blocked"`
}

// BuildBanImpact folds the banned player's upcoming registration rows (ordered by start time)
// into one entry per series, in first-appearance order. currentGroupID marks the series the host
// is viewing. Nil or empty input yields an empty, unblocked impact.
func BuildBanImpact(rows []db.ListHostUpcomingRegistrationsForUserRow, currentGroupID uuid.UUID) BanImpact {
	impact := BanImpact{Groups: make([]BanImpactGroup, 0)}
	indexByGroup := make(map[uuid.UUID]int)
	for _, row := range rows {
		idx, seen := indexByGroup[row.GroupID]
		if !seen {
			impact.Groups = append(impact.Groups, BanImpactGroup{
				GroupID:             row.GroupID,
				Name:                row.GroupName,
				IsCurrentGroup:      row.GroupID == currentGroupID,
				BlockingGameNumbers: make([]int, 0),
			})
			idx = len(impact.Groups) - 1
			indexByGroup[row.GroupID] = idx
		}
		group := &impact.Groups[idx]
		group.RegistrationCount++

		onTeam := row.LobbyID != nil && row.TeamNumber != nil
		if !onTeam {
			continue
		}
		if row.GroupStarted {
			group.BlockedByTeam = true
			group.BlockingGameNumbers = append(group.BlockingGameNumbers, int(row.GameNumber))
			impact.Blocked = true
			continue
		}
		group.TeamsWillBeDeleted = true
	}
	return impact
}

// HostBan is one entry in a host's ban list. DiscordID is the durable ban key; the profile fields
// (UserID, DiscordName, DisplayName) are nil when no account with that Discord ID exists. The
// banned player's avatar is deliberately not included: hosts don't get to see it.
type HostBan struct {
	ID          uuid.UUID  `json:"id"`
	CreatedAt   time.Time  `json:"created_at"`
	DiscordID   string     `json:"discord_id"`
	UserID      *uuid.UUID `json:"user_id"`
	DiscordName *string    `json:"discord_name"`
	DisplayName *string    `json:"display_name"`
}

// MapDbListHostBansRowToHostBan maps a ban-list row to the API model; nullable profile columns
// pass through as nil pointers.
func MapDbListHostBansRowToHostBan(row db.ListHostBansRow) HostBan {
	return HostBan{
		ID:          row.ID,
		CreatedAt:   row.CreatedAt,
		DiscordID:   row.BannedDiscordID,
		UserID:      row.UserID,
		DiscordName: row.DiscordName,
		DisplayName: row.DisplayName,
	}
}

// MapDbListHostBansRowsToHostBans maps ban-list rows, returning an empty (non-nil) slice for nil input.
func MapDbListHostBansRowsToHostBans(rows []db.ListHostBansRow) []HostBan {
	bans := make([]HostBan, 0, len(rows))
	for _, row := range rows {
		bans = append(bans, MapDbListHostBansRowToHostBan(row))
	}
	return bans
}
