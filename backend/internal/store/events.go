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

const dashboardEventsPageSize = 20

var (
	ErrInvalidGameID               = errors.New("invalid game_id")
	ErrInvalidCursor               = errors.New("invalid cursor")
	ErrInvalidTimezone             = errors.New("invalid timezone")
	ErrForbidden                   = errors.New("forbidden")
	ErrRegistrationClosed          = errors.New("registration is closed")
	ErrTeamsAlreadyCreated         = errors.New("teams already created")
	ErrTeamsNotCreated             = errors.New("teams not created")
	ErrRegistrationNotFound        = errors.New("registration not found")
	ErrInvalidSubMin               = errors.New("invalid sub_min")
	ErrInvalidSortLogic            = errors.New("invalid sort_logic")
	ErrOpenRegistrationTeams       = errors.New("cannot open registration while teams exist")
	ErrEventGroupNotFound          = errors.New("event group not found")
	ErrEventNotFound               = errors.New("event not found")
	ErrInvalidRegistration         = errors.New("invalid registration payload")
	ErrGameModeNotFound            = errors.New("game mode not found")
	ErrGameModeWrongGame           = errors.New("game mode does not belong to this event game")
	ErrUserGameProfileIncomplete   = errors.New("user game profile is incomplete")
	ErrInvalidGroupEvents          = errors.New("events payload does not match this group's schedule")
	ErrEventStartInPast            = errors.New("event start time cannot be in the past")
	ErrRegistrationDeleteWithTeams = errors.New("registration delete blocked by teams")
	ErrInvalidNoShowThreshold      = errors.New("invalid no-show threshold")
)

// NoShowPolicy is the host's no-show deprioritization setting. Threshold is the 6-month
// no-show count that triggers deprioritization and is only read while Enabled is true.
type NoShowPolicy struct {
	Enabled   bool
	Threshold int32
}

// resolveNoShowPolicy returns the deprioritize_noshows / max_noshows values to persist.
// A nil policy keeps the stored values. A disabled policy keeps the stored threshold so
// re-enabling restores it. An enabled policy must carry a threshold of at least 1.
func resolveNoShowPolicy(policy *NoShowPolicy, currentEnabled bool, currentThreshold int32) (bool, int32, error) {
	if policy == nil {
		return currentEnabled, currentThreshold, nil
	}
	if !policy.Enabled {
		return false, currentThreshold, nil
	}
	if policy.Threshold < 1 {
		return false, 0, ErrInvalidNoShowThreshold
	}
	return true, policy.Threshold, nil
}

// GroupEventUpdate is one row in PATCH /events/:groupId (per-game schedule + mode).
type GroupEventUpdate struct {
	EventID    uuid.UUID
	StartTime  time.Time
	GameModeID uuid.UUID
}

type RegistrationUpsertItem struct {
	EventID       uuid.UUID
	CanSubstitute bool
	CanLobbyHost  bool
}

// dashboardCursor is encoded into the opaque "next page" string for the user events list.
type dashboardCursor struct {
	EventDate time.Time `json:"event_date"`
	ID        uuid.UUID `json:"id"`
}

// GetEventsForUser returns dashboard rows with optional date filters, game filter, and
// keyset pagination. When from/to are both absent, applyPastFilter drives "today" vs
// past tabs using the caller’s local-time midnight boundary in UTC.
func (s *PostgresStore) GetEventsForUser(ctx context.Context, userID uuid.UUID, hosting, past bool, from, to *time.Time, gameId, cursor, timezone string) ([]model.DashboardEvent, bool, string, error) {
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, false, "", fmt.Errorf("%w: %v", ErrInvalidTimezone, err)
	}

	nowInLocation := time.Now().In(location)
	dayStartInLocation := time.Date(nowInLocation.Year(), nowInLocation.Month(), nowInLocation.Day(), 0, 0, 0, 0, location)
	// "Today" for the user in their zone, as an instant in UTC, for the default past/upcoming filter.
	boundaryTime := dayStartInLocation.UTC()

	hasFrom := from != nil
	hasTo := to != nil
	applyPastFilter := !hasFrom && !hasTo

	var fromTime time.Time
	if hasFrom {
		fromTime = from.UTC()
	}

	var toTime time.Time
	if hasTo {
		// Inclusive end date: add one day and use a half-open [from, to) range in the query.
		toTime = to.AddDate(0, 0, 1).UTC()
	}

	hasGameID := gameId != ""
	gameUUID := uuid.Nil
	if hasGameID {
		parsedGameID, err := uuid.Parse(gameId)
		if err != nil {
			return nil, false, "", fmt.Errorf("%w: %v", ErrInvalidGameID, err)
		}
		gameUUID = parsedGameID
	}

	hasCursor := cursor != ""
	cursorTime := time.Time{}
	cursorID := uuid.Nil
	if hasCursor {
		parsedCursor, err := decodeDashboardCursor(cursor)
		if err != nil {
			return nil, false, "", fmt.Errorf("%w: %v", ErrInvalidCursor, err)
		}
		cursorTime = parsedCursor.EventDate.UTC()
		cursorID = parsedCursor.ID
	}

	rows, err := s.q.GetEventsForUser(ctx, db.GetEventsForUserParams{
		Hosting:         hosting,
		UserID:          userID,
		ApplyPastFilter: applyPastFilter,
		Past:            past,
		BoundaryTime:    boundaryTime,
		HasFrom:         hasFrom,
		FromTime:        fromTime,
		HasTo:           hasTo,
		ToTime:          toTime,
		HasGameID:       hasGameID,
		GameID:          gameUUID,
		HasCursor:       hasCursor,
		CursorTime:      cursorTime,
		CursorID:        cursorID,
		LimitCount:      dashboardEventsPageSize + 1,
	})
	if err != nil {
		return nil, false, "", fmt.Errorf("querying events for user: %w", err)
	}

	// Fetch one extra row to know whether a next page exists without a separate count query.
	hasMore := len(rows) > dashboardEventsPageSize
	if hasMore {
		rows = rows[:dashboardEventsPageSize]
	}

	events := make([]model.DashboardEvent, 0, len(rows))
	for _, row := range rows {
		events = append(events, model.MapDbGetEventsForUserRowToDashboardEvent(row))
	}

	if !hasMore || len(events) == 0 {
		return events, false, "", nil
	}

	nextCursor := encodeDashboardCursor(dashboardCursor{
		EventDate: events[len(events)-1].EventDate.UTC(),
		ID:        events[len(events)-1].ID,
	})

	return events, true, nextCursor, nil
}

func encodeDashboardCursor(cursor dashboardCursor) string {
	payload, _ := json.Marshal(cursor)
	return base64.RawURLEncoding.EncodeToString(payload)
}

func decodeDashboardCursor(cursor string) (dashboardCursor, error) {
	payload, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return dashboardCursor{}, err
	}

	var parsed dashboardCursor
	if err := json.Unmarshal(payload, &parsed); err != nil {
		return dashboardCursor{}, err
	}

	if parsed.ID == uuid.Nil || parsed.EventDate.IsZero() {
		return dashboardCursor{}, errors.New("cursor missing required fields")
	}

	return parsed, nil
}

func isValidSortLogic(s string) bool {
	return s == "balanced" || s == "ranked"
}

// CreateEventGroupWithEvents inserts a group, its scheduled games, the Discord lock snapshot,
// and the no-show deprioritization setting in one transaction.
func (s *PostgresStore) CreateEventGroupWithEvents(ctx context.Context, userID, gameModeID uuid.UUID, subMin int32, registrationOpen bool, region string, sortLogic string, name string, startTime time.Time, gamesToRun int32, discordGuilds []model.DiscordGuild, noShows NoShowPolicy) (uuid.UUID, error) {
	if !isValidSortLogic(sortLogic) {
		return uuid.Nil, ErrInvalidSortLogic
	}
	deprioritize, maxNoShows, err := resolveNoShowPolicy(&noShows, false, 0)
	if err != nil {
		return uuid.Nil, err
	}

	var groupID uuid.UUID
	var namePtr *string
	if name != "" {
		namePtr = &name
	}

	err = s.WithTx(ctx, func(tx Store) error {
		txStore, ok := tx.(*PostgresStore)
		if !ok {
			return fmt.Errorf("unexpected tx store type %T", tx)
		}

		gameMode, err := txStore.q.GetGameModeById(ctx, gameModeID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrGameModeNotFound
			}
			return fmt.Errorf("get game mode by id: %w", err)
		}

		group, err := txStore.q.CreateEventGroup(ctx, db.CreateEventGroupParams{
			OwnerID:             userID,
			SubMin:              subMin,
			RegistrationOpen:    registrationOpen,
			Region:              region,
			SortLogic:           sortLogic,
			Name:                namePtr,
			DeprioritizeNoshows: deprioritize,
			MaxNoshows:          maxNoShows,
		})
		if err != nil {
			return fmt.Errorf("create event group: %w", err)
		}
		groupID = group.ID

		nextStart := startTime
		for i := int32(0); i < gamesToRun; i++ {
			eventStart := nextStart
			err = txStore.q.CreateEvent(ctx, db.CreateEventParams{
				GroupID:    &groupID,
				StartTime:  eventStart,
				GameModeID: gameModeID,
			})
			if err != nil {
				return fmt.Errorf("create event #%d: %w", i+1, err)
			}

			nextStart = nextStart.Add(time.Duration(gameMode.Duration) * time.Minute)
		}

		if err := txStore.replaceEventGroupDiscordGuilds(ctx, groupID, discordGuilds); err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		return uuid.Nil, err
	}

	return groupID, nil
}

// GetEventGroupDetail loads a group header plus each scheduled game and, per game,
// the registration list the viewer may see (full detail for the host, limited otherwise)
// and the no-show marks visible to the viewer. When deprioritization is on, the viewer also gets
// their own recent no-show dates at this host, and the host gets each excessive registrant's count.
func (s *PostgresStore) GetEventGroupDetail(ctx context.Context, groupID, viewerID uuid.UUID) (model.EventGroupDetail, error) {
	groupRow, err := s.q.GetEventGroupDetailById(ctx, groupID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return model.EventGroupDetail{}, ErrEventGroupNotFound
		}
		return model.EventGroupDetail{}, fmt.Errorf("get event group detail: %w", err)
	}

	summaries, err := s.q.GetGroupEventsSummary(ctx, db.GetGroupEventsSummaryParams{
		GroupID:  &groupID,
		ViewerID: viewerID,
	})
	if err != nil {
		return model.EventGroupDetail{}, fmt.Errorf("get group events summary: %w", err)
	}

	viewerIsHost := groupRow.OwnerID == viewerID
	events := make([]model.EventGroupEvent, 0, len(summaries))
	for _, summary := range summaries {
		regRows, err := s.q.GetRegistrationDataByEventId(ctx, db.GetRegistrationDataByEventIdParams{
			EventID:      summary.ID,
			ViewerIsHost: viewerIsHost,
		})
		if err != nil {
			return model.EventGroupDetail{}, fmt.Errorf("get registration data for event %s: %w", summary.ID.String(), err)
		}

		registrations := model.MapDbGetRegistrationDataByEventIdRowsToEventRegistrations(regRows)

		eventOut := model.MapDbGetGroupEventsSummaryRowToEventGroupEvent(summary, registrations)
		if summary.LobbiesCount > 0 {
			lobbies, unplaced, err := s.loadEventLobbiesAndUnplaced(ctx, summary.ID, viewerIsHost, registrations)
			if err != nil {
				return model.EventGroupDetail{}, fmt.Errorf("load lobbies for event %s: %w", summary.ID.String(), err)
			}
			eventOut.Lobbies = lobbies
			eventOut.Unplaced = unplaced
		}
		// Loaded regardless of lock state: marks persist after teams are deleted.
		absentIDs, err := s.q.ListNoShowUserIdsForEvent(ctx, summary.ID)
		if err != nil {
			return model.EventGroupDetail{}, fmt.Errorf("list no-shows for event %s: %w", summary.ID.String(), err)
		}
		eventOut.AbsentUserIDs = visibleAbsentUserIDs(absentIDs, viewerID, viewerIsHost)
		events = append(events, eventOut)
	}

	detail := model.MapDbGetEventGroupDetailByIdRowToEventGroupDetail(groupRow, events)
	guilds, err := s.ListEventGroupDiscordGuilds(ctx, groupID)
	if err != nil {
		return model.EventGroupDetail{}, err
	}
	detail.DiscordGuilds = guilds

	if err := s.attachNoShowDetail(ctx, &detail, groupRow, viewerID, viewerIsHost, time.Now()); err != nil {
		return model.EventGroupDetail{}, err
	}
	return detail, nil
}

// attachNoShowDetail fills the no-show deprioritization fields of detail. While the event
// deprioritizes no-shows, the viewer gets their own recent no-show dates at this host and the
// host also gets each excessive registrant's count. Otherwise both stay empty and nothing is queried.
func (s *PostgresStore) attachNoShowDetail(ctx context.Context, detail *model.EventGroupDetail, groupRow db.GetEventGroupDetailByIdRow, viewerID uuid.UUID, viewerIsHost bool, now time.Time) error {
	if !groupRow.DeprioritizeNoshows {
		return nil
	}

	since, until := noShowWindow(now)
	viewerDates, err := s.q.ListRecentNoShowDatesForHostUser(ctx, db.ListRecentNoShowDatesForHostUserParams{
		HostID: groupRow.OwnerID,
		UserID: viewerID,
		Since:  since,
		Until:  until,
	})
	if err != nil {
		return fmt.Errorf("list viewer no-show dates: %w", err)
	}
	if viewerDates != nil {
		detail.ViewerNoShowDates = viewerDates
	}

	if !viewerIsHost {
		return nil
	}
	excessive, err := s.excessiveNoShowsForDetail(ctx, groupRow.OwnerID, int(groupRow.MaxNoshows), detail.Events, now)
	if err != nil {
		return err
	}
	detail.ExcessiveNoShows = excessive
	return nil
}

// excessiveNoShowsForDetail returns registrants across the group's games whose recent no-show
// count at this host meets threshold, so the host UI can flag them. Below-threshold counts are dropped.
func (s *PostgresStore) excessiveNoShowsForDetail(ctx context.Context, hostID uuid.UUID, threshold int, events []model.EventGroupEvent, now time.Time) (map[uuid.UUID]int, error) {
	out := map[uuid.UUID]int{}
	if threshold < 1 {
		return out, nil
	}
	seen := map[uuid.UUID]bool{}
	var userIDs []uuid.UUID
	for _, event := range events {
		for _, reg := range event.Registrations {
			if seen[reg.UserID] {
				continue
			}
			seen[reg.UserID] = true
			userIDs = append(userIDs, reg.UserID)
		}
	}
	if len(userIDs) == 0 {
		return out, nil
	}
	counts, err := s.recentNoShowCounts(ctx, hostID, userIDs, now)
	if err != nil {
		return nil, err
	}
	for id, count := range counts {
		if count >= threshold {
			out[id] = count
		}
	}
	return out, nil
}

// UpdateEventGroupSettings patches group settings, per-game schedule, Discord lock rows, and
// the no-show deprioritization setting (nil keeps the stored value) in one transaction.
func (s *PostgresStore) UpdateEventGroupSettings(ctx context.Context, groupID, ownerID uuid.UUID, region string, subMin int32, sortLogic string, registrationOpen bool, name string, eventUpdates []GroupEventUpdate, discordGuilds []model.DiscordGuild, noShows *NoShowPolicy) error {
	if len(eventUpdates) == 0 {
		return ErrInvalidGroupEvents
	}

	return s.WithTx(ctx, func(tx Store) error {
		txStore, ok := tx.(*PostgresStore)
		if !ok {
			return fmt.Errorf("unexpected tx store type %T", tx)
		}

		group, err := txStore.q.GetEventGroupById(ctx, groupID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrEventGroupNotFound
			}
			return fmt.Errorf("get event group: %w", err)
		}
		if group.OwnerID != ownerID {
			return ErrForbidden
		}
		if strings.TrimSpace(region) == "" || subMin < 0 {
			return ErrInvalidSubMin
		}

		deprioritize, maxNoShows, err := resolveNoShowPolicy(noShows, group.DeprioritizeNoshows, group.MaxNoshows)
		if err != nil {
			return err
		}

		effectiveSort := strings.TrimSpace(sortLogic)
		if effectiveSort == "" {
			effectiveSort = group.SortLogic
		}
		if !isValidSortLogic(effectiveSort) {
			return ErrInvalidSortLogic
		}

		if registrationOpen {
			lobbyCount, err := txStore.q.CountLobbiesByGroupId(ctx, &groupID)
			if err != nil {
				return fmt.Errorf("count lobbies by group: %w", err)
			}
			if lobbyCount > 0 {
				return ErrOpenRegistrationTeams
			}
		}

		groupDetail, err := txStore.q.GetEventGroupDetailById(ctx, groupID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrEventGroupNotFound
			}
			return fmt.Errorf("get event group detail: %w", err)
		}
		canonicalGameID := groupDetail.GameID

		dbEvents, err := txStore.q.GetEventsByGroupId(ctx, &groupID)
		if err != nil {
			return fmt.Errorf("get events by group: %w", err)
		}
		dbByID := make(map[uuid.UUID]db.Event, len(dbEvents))
		for _, e := range dbEvents {
			dbByID[e.ID] = e
		}
		if len(eventUpdates) != len(dbByID) {
			return ErrInvalidGroupEvents
		}

		seenUpdateIDs := make(map[uuid.UUID]struct{}, len(eventUpdates))
		for _, u := range eventUpdates {
			if _, dup := seenUpdateIDs[u.EventID]; dup {
				return ErrInvalidGroupEvents
			}
			seenUpdateIDs[u.EventID] = struct{}{}
		}

		now := time.Now()
		for _, u := range eventUpdates {
			if _, ok := dbByID[u.EventID]; !ok {
				return ErrInvalidGroupEvents
			}
			if u.StartTime.Before(now) {
				return ErrEventStartInPast
			}
			newMode, err := txStore.GetGameModeByID(ctx, u.GameModeID)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return ErrGameModeNotFound
				}
				return fmt.Errorf("get game mode %s: %w", u.GameModeID.String(), err)
			}
			if newMode.GameID != canonicalGameID {
				return ErrGameModeWrongGame
			}
		}

		var namePtr *string
		if name != "" {
			namePtr = &name
		}
		_, err = txStore.q.UpdateEventGroupSettings(ctx, db.UpdateEventGroupSettingsParams{
			ID:                  groupID,
			Region:              strings.TrimSpace(region),
			SubMin:              subMin,
			SortLogic:           effectiveSort,
			RegistrationOpen:    registrationOpen,
			Name:                namePtr,
			DeprioritizeNoshows: deprioritize,
			MaxNoshows:          maxNoShows,
		})
		if err != nil {
			return fmt.Errorf("update event group settings: %w", err)
		}

		gid := groupID
		for _, u := range eventUpdates {
			n, err := txStore.q.UpdateEventSchedule(ctx, db.UpdateEventScheduleParams{
				ID:         u.EventID,
				StartTime:  u.StartTime,
				GameModeID: u.GameModeID,
				GroupID:    &gid,
			})
			if err != nil {
				return fmt.Errorf("update event schedule %s: %w", u.EventID.String(), err)
			}
			if n != 1 {
				return ErrInvalidGroupEvents
			}
		}

		if err := txStore.replaceEventGroupDiscordGuilds(ctx, groupID, discordGuilds); err != nil {
			return err
		}

		return nil
	})
}

func (s *PostgresStore) DeleteEventGroup(ctx context.Context, groupID, ownerID uuid.UUID) error {
	group, err := s.q.GetEventGroupById(ctx, groupID)
	if err != nil {
		return fmt.Errorf("get event group: %w", err)
	}
	if group.OwnerID != ownerID {
		return ErrForbidden
	}

	rowsDeleted, err := s.q.DeleteEventGroupById(ctx, groupID)
	if err != nil {
		return fmt.Errorf("delete event group: %w", err)
	}
	if rowsDeleted == 0 {
		return ErrEventGroupNotFound
	}
	return nil
}

func (s *PostgresStore) SetEventGroupRegistrationOpen(ctx context.Context, groupID, ownerID uuid.UUID, open bool) error {
	group, err := s.q.GetEventGroupById(ctx, groupID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrEventGroupNotFound
		}
		return fmt.Errorf("get event group: %w", err)
	}
	if group.OwnerID != ownerID {
		return ErrForbidden
	}
	if open {
		lobbyCount, err := s.q.CountLobbiesByGroupId(ctx, &groupID)
		if err != nil {
			return fmt.Errorf("count lobbies by group: %w", err)
		}
		if lobbyCount > 0 {
			return ErrOpenRegistrationTeams
		}
	}

	_, err = s.q.SetEventGroupRegistrationOpen(ctx, db.SetEventGroupRegistrationOpenParams{
		ID:               groupID,
		RegistrationOpen: open,
	})
	if err != nil {
		return fmt.Errorf("set registration_open: %w", err)
	}
	return nil
}

// CreateTeamsForGroup validates matchmaking per game, then atomically closes registration and persists teams.
// The bool is true when any game had to swap rostered can-subs off teams so the substitute minimum could be met.
func (s *PostgresStore) CreateTeamsForGroup(ctx context.Context, groupID, ownerID uuid.UUID, settings matchmaking.Settings) (bool, error) {
	group, err := s.q.GetEventGroupById(ctx, groupID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, ErrEventGroupNotFound
		}
		return false, fmt.Errorf("get event group: %w", err)
	}
	if group.OwnerID != ownerID {
		return false, ErrForbidden
	}

	existingLobbies, err := s.q.CountLobbiesByGroupId(ctx, &groupID)
	if err != nil {
		return false, fmt.Errorf("count lobbies by group: %w", err)
	}
	if existingLobbies > 0 {
		return false, ErrTeamsAlreadyCreated
	}

	// Plan first with no writes so a validation failure cannot close registration.
	plans, err := s.planTeamsForGroup(ctx, group, settings)
	if err != nil {
		return false, err
	}

	// Host modal is group-level: any game that still needed a sub-min swap
	// (and stayed unfair) is enough to warn, even if other games are even.
	adjusted := false
	for _, plan := range plans {
		if plan.SubCapacityAdjusted {
			adjusted = true
			break
		}
	}

	// Close registration and persist lobbies together so a crash cannot leave
	// teams written with signups still open, or the reverse.
	err = s.WithTx(ctx, func(tx Store) error {
		txStore, ok := tx.(*PostgresStore)
		if !ok {
			return fmt.Errorf("unexpected tx store type %T", tx)
		}

		_, err := txStore.q.SetEventGroupRegistrationOpen(ctx, db.SetEventGroupRegistrationOpenParams{
			ID:               groupID,
			RegistrationOpen: false,
		})
		if err != nil {
			return fmt.Errorf("close registration for group: %w", err)
		}

		return txStore.persistTeamPlans(ctx, plans)
	})
	if err != nil {
		return false, err
	}
	return adjusted, nil
}

// DeleteTeamsForGroup removes all lobbies and assigned players for the group.
// Registration status is unchanged; the host can reopen registration via settings when ready.
func (s *PostgresStore) DeleteTeamsForGroup(ctx context.Context, groupID, ownerID uuid.UUID) error {
	group, err := s.q.GetEventGroupById(ctx, groupID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrEventGroupNotFound
		}
		return fmt.Errorf("get event group: %w", err)
	}
	if group.OwnerID != ownerID {
		return ErrForbidden
	}

	existingLobbies, err := s.q.CountLobbiesByGroupId(ctx, &groupID)
	if err != nil {
		return fmt.Errorf("count lobbies by group: %w", err)
	}
	if existingLobbies == 0 {
		return ErrTeamsNotCreated
	}

	return s.WithTx(ctx, func(tx Store) error {
		txStore, ok := tx.(*PostgresStore)
		if !ok {
			return fmt.Errorf("unexpected tx store type %T", tx)
		}

		if err := txStore.q.DeletePlayersByGroupId(ctx, &groupID); err != nil {
			return fmt.Errorf("delete players by group: %w", err)
		}
		if err := txStore.q.DeleteLobbiesByGroupId(ctx, &groupID); err != nil {
			return fmt.Errorf("delete lobbies by group: %w", err)
		}
		return nil
	})
}

// UpsertRegistrationForEvent creates or updates userID's registration for one game. It rejects
// users banned by the event's host (ErrBannedByHost), closed registration, and incomplete game
// profiles.
func (s *PostgresStore) UpsertRegistrationForEvent(ctx context.Context, eventID, userID uuid.UUID, canSubstitute, canLobbyHost bool, duoRequest *string) error {
	eventRow, err := s.q.GetEventWithGroupById(ctx, eventID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrEventNotFound
		}
		return fmt.Errorf("get event with group: %w", err)
	}
	// Checked before registration-open so a banned user gets the ban reason, not "closed".
	if err := requireNotBannedByHost(ctx, s.q, eventRow.OwnerID, userID); err != nil {
		return err
	}
	if !eventRow.RegistrationOpen {
		return ErrRegistrationClosed
	}
	if err := requireCompleteUserGame(ctx, s.q, userID, eventRow.GameID); err != nil {
		return err
	}

	_, err = s.q.GetRegistrationByEventAndUser(ctx, db.GetRegistrationByEventAndUserParams{
		EventID: eventID,
		UserID:  userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			_, err = s.q.CreateRegistration(ctx, db.CreateRegistrationParams{
				EventID:       eventID,
				UserID:        userID,
				CanSubstitute: canSubstitute,
				CanLobbyHost:  canLobbyHost,
				DuoRequest:    duoRequest,
			})
			if err != nil {
				return fmt.Errorf("create registration: %w", err)
			}
			return nil
		}
		return fmt.Errorf("get registration: %w", err)
	}

	_, err = s.q.UpdateRegistration(ctx, db.UpdateRegistrationParams{
		EventID:       eventID,
		UserID:        userID,
		CanSubstitute: canSubstitute,
		CanLobbyHost:  canLobbyHost,
		DuoRequest:    duoRequest,
	})
	if err != nil {
		return fmt.Errorf("update registration: %w", err)
	}
	return nil
}

// UpsertRegistrationsForGroup atomically sets userID's registrations across a series to the given
// games. It rejects users banned by the series' host (ErrBannedByHost), closed registration,
// incomplete game profiles, and events outside the series.
func (s *PostgresStore) UpsertRegistrationsForGroup(ctx context.Context, groupID, userID uuid.UUID, registrations []RegistrationUpsertItem, duoRequest *string) error {
	if len(registrations) == 0 {
		return ErrInvalidRegistration
	}

	return s.WithTx(ctx, func(tx Store) error {
		txStore, ok := tx.(*PostgresStore)
		if !ok {
			return fmt.Errorf("unexpected tx store type %T", tx)
		}

		groupRow, err := txStore.q.GetEventGroupDetailById(ctx, groupID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrEventGroupNotFound
			}
			return fmt.Errorf("get event group: %w", err)
		}
		if err := requireNotBannedByHost(ctx, txStore.q, groupRow.OwnerID, userID); err != nil {
			return err
		}
		if !groupRow.RegistrationOpen {
			return ErrRegistrationClosed
		}
		if err := requireCompleteUserGame(ctx, txStore.q, userID, groupRow.GameID); err != nil {
			return err
		}

		groupEvents, err := txStore.q.GetEventsByGroupId(ctx, &groupID)
		if err != nil {
			return fmt.Errorf("get group events: %w", err)
		}
		eventIDsInGroup := make(map[uuid.UUID]struct{}, len(groupEvents))
		for _, groupEvent := range groupEvents {
			eventIDsInGroup[groupEvent.ID] = struct{}{}
		}

		selectedEventIDs := make(map[uuid.UUID]RegistrationUpsertItem, len(registrations))
		for _, item := range registrations {
			if _, exists := eventIDsInGroup[item.EventID]; !exists {
				return ErrEventNotFound
			}
			selectedEventIDs[item.EventID] = item
		}

		for _, item := range registrations {
			_, err = txStore.q.GetRegistrationByEventAndUser(ctx, db.GetRegistrationByEventAndUserParams{
				EventID: item.EventID,
				UserID:  userID,
			})
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					_, err = txStore.q.CreateRegistration(ctx, db.CreateRegistrationParams{
						EventID:       item.EventID,
						UserID:        userID,
						CanSubstitute: item.CanSubstitute,
						CanLobbyHost:  item.CanLobbyHost,
						DuoRequest:    duoRequest,
					})
					if err != nil {
						return fmt.Errorf("create registration: %w", err)
					}
					continue
				}
				return fmt.Errorf("get registration: %w", err)
			}

			_, err = txStore.q.UpdateRegistration(ctx, db.UpdateRegistrationParams{
				EventID:       item.EventID,
				UserID:        userID,
				CanSubstitute: item.CanSubstitute,
				CanLobbyHost:  item.CanLobbyHost,
				DuoRequest:    duoRequest,
			})
			if err != nil {
				return fmt.Errorf("update registration: %w", err)
			}
		}

		for _, groupEvent := range groupEvents {
			if _, selected := selectedEventIDs[groupEvent.ID]; selected {
				continue
			}
			_, err = txStore.q.GetRegistrationByEventAndUser(ctx, db.GetRegistrationByEventAndUserParams{
				EventID: groupEvent.ID,
				UserID:  userID,
			})
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return fmt.Errorf("get registration before delete: %w", err)
			}
			lobbyCount, err := txStore.q.CountLobbiesForEvent(ctx, &groupEvent.ID)
			if err != nil {
				return fmt.Errorf("count lobbies for event %s: %w", groupEvent.ID.String(), err)
			}
			if lobbyCount > 0 {
				return ErrRegistrationDeleteWithTeams
			}
			if err := txStore.q.DeleteRegistration(ctx, db.DeleteRegistrationParams{
				EventID: groupEvent.ID,
				UserID:  userID,
			}); err != nil {
				return fmt.Errorf("delete unselected registration: %w", err)
			}
		}

		return nil
	})
}

func requireCompleteUserGame(ctx context.Context, q *db.Queries, userID, gameID uuid.UUID) error {
	userGame, err := q.GetGameForUserByIds(ctx, db.GetGameForUserByIdsParams{
		UserID: userID,
		GameID: gameID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUserGameProfileIncomplete
		}
		return fmt.Errorf("get user game for registration: %w", err)
	}

	if strings.TrimSpace(userGame.InGameName) == "" ||
		userGame.CurrentRank == nil || *userGame.CurrentRank == uuid.Nil ||
		userGame.PeakRank == nil || *userGame.PeakRank == uuid.Nil {
		return ErrUserGameProfileIncomplete
	}

	return nil
}

func (s *PostgresStore) DeleteRegistrationForEvent(ctx context.Context, eventID, targetUserID, actorUserID uuid.UUID) error {
	eventRow, err := s.q.GetEventWithGroupById(ctx, eventID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrEventNotFound
		}
		return fmt.Errorf("get event with group: %w", err)
	}
	isHost := eventRow.OwnerID == actorUserID
	isSelf := targetUserID == actorUserID
	if !isHost && !isSelf {
		return ErrForbidden
	}

	_, err = s.q.GetRegistrationByEventAndUser(ctx, db.GetRegistrationByEventAndUserParams{
		EventID: eventID,
		UserID:  targetUserID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRegistrationNotFound
		}
		return fmt.Errorf("get registration before delete: %w", err)
	}

	lobbyCount, err := s.q.CountLobbiesForEvent(ctx, &eventID)
	if err != nil {
		return fmt.Errorf("count lobbies for event: %w", err)
	}
	if lobbyCount > 0 {
		return ErrRegistrationDeleteWithTeams
	}
	if !isHost && !eventRow.RegistrationOpen {
		return ErrRegistrationClosed
	}

	if err := s.q.DeleteRegistration(ctx, db.DeleteRegistrationParams{
		EventID: eventID,
		UserID:  targetUserID,
	}); err != nil {
		return fmt.Errorf("delete registration: %w", err)
	}
	return nil
}
