-- +goose Up
-- Host-scoped bans: a banned player cannot register for any event the host runs.
-- banned_discord_id is the durable identity (it survives account deletion and re-creation), so
-- banned_user_id is only a convenience link and is nulled rather than cascading the ban away.
CREATE TABLE host_bans (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    host_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE ON UPDATE CASCADE,
    banned_user_id UUID REFERENCES users(id) ON DELETE SET NULL ON UPDATE CASCADE,
    banned_discord_id TEXT NOT NULL,
    UNIQUE (host_id, banned_discord_id)
);

CREATE INDEX host_bans_host_id_banned_user_id_idx ON host_bans (host_id, banned_user_id);

-- +goose Down
DROP TABLE IF EXISTS host_bans;
