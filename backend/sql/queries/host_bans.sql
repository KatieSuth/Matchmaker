-- name: UpsertHostBan :one
INSERT INTO host_bans (host_id, banned_user_id, banned_discord_id)
VALUES ($1, $2, $3)
ON CONFLICT (host_id, banned_discord_id)
DO UPDATE SET banned_user_id = EXCLUDED.banned_user_id, updated_at = NOW()
RETURNING *;

-- name: IsUserBannedByHost :one
SELECT EXISTS (
    SELECT 1
    FROM host_bans
    WHERE host_id = sqlc.arg(host_id)
      AND (banned_user_id = sqlc.arg(user_id)::uuid OR banned_discord_id = sqlc.arg(discord_id)::text)
)::BOOLEAN AS banned;

-- name: ListHostUpcomingRegistrationsForUser :many
-- The user's registrations in the host's not-yet-started games, with their placement and the
-- game's 1-based position in its series. group_started is true when any game in the series has
-- already started, which decides whether the series' teams may be deleted.
WITH group_games AS (
    SELECT E.id,
           E.group_id,
           E.start_time,
           E.game_mode_id,
           ROW_NUMBER() OVER (PARTITION BY E.group_id ORDER BY E.start_time ASC, E.id ASC)::INT AS game_number,
           BOOL_OR(E.start_time <= NOW()) OVER (PARTITION BY E.group_id)::BOOLEAN AS group_started
    FROM events AS E
    JOIN event_groups AS EG ON EG.id = E.group_id
    WHERE EG.owner_id = sqlc.arg(host_id)
)
SELECT GG.id AS event_id,
       GG.group_id::uuid AS group_id,
       COALESCE(EG.name, '')::TEXT AS group_name,
       GG.start_time,
       GG.game_mode_id,
       GG.game_number,
       GG.group_started,
       P.lobby_id,
       P.team_number
FROM group_games AS GG
JOIN event_groups AS EG ON EG.id = GG.group_id
JOIN registrations AS R ON R.event_id = GG.id AND R.user_id = sqlc.arg(user_id)
LEFT JOIN players AS P ON P.event_id = GG.id AND P.user_id = R.user_id
WHERE GG.start_time > NOW()
ORDER BY GG.start_time ASC, GG.id ASC;

