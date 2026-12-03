// DTOs mirroring the Go API’s JSON field names. Nullable fields use null where the server sends null.

export interface User {
    id: string;
    discord_id: string;
    discord_name: string | null;
    image_url: string | null;
    display_name: string | null;
    pronouns: string | null
    show_pronouns: boolean
    region: string | null
    new_user: boolean
}

export interface Game {
  id: string;
  name: string;
  owner_id: string | null;
  join_link_base: string | null;
  created_at: string;
  updated_at: string;
}

export interface GameMode {
  id: string;
  game_id: string;
  name: string;
  team_size: number;
  owner_id: string | null;
  duration: number;
  created_at: string;
  updated_at: string;
}

export interface GameRank {
  id: string;
  game_id: string | null;
  name: string;
  order: number;
  created_at: string;
  updated_at: string;
}

export interface UserGame {
  user_id: string;
  game_id: string;
  in_game_name: string;
  game_name?: string;
  current_rank: string | null;
  current_rank_name?: string;
  peak_rank: string | null;
  peak_rank_name?: string;
  avg_rank?: string | null;
  avg_rank_name?: string;
  show_rank: boolean;
  created_at: string;
  updated_at: string;
}

export interface EventRegistration {
  event_id: string;
  user_id: string;
  discord_name: string;
  display_name: string;
  in_game_name: string;
  pronouns: string;
  current_rank_name: string;
  peak_rank_name: string;
  avg_rank_name: string;
  can_substitute: boolean;
  can_lobby_host: boolean;
  duo_request: string | null;
  created_at: string;
  updated_at: string;
}

export interface LobbyPlayer {
  user_id: string;
  discord_name: string;
  display_name: string;
  in_game_name: string;
  pronouns: string;
  current_rank_name: string;
  current_rank_order: number;
  peak_rank_name: string;
  peak_rank_order: number;
  avg_rank_name: string;
  avg_rank_order: number;
  can_substitute: boolean;
  can_lobby_host: boolean;
  duo_request: string | null;
  created_at: string;
  updated_at: string;
}

export interface EventTeam {
  team_number: number;
  players: LobbyPlayer[];
}

export interface EventLobby {
  id: string;
  host_id: string | null;
  join_code: string | null;
  fairness_warning: boolean;
  /** True while the warning is still the lock-in one; cleared when a manual change fixes or changes it. */
  fairness_warning_at_lock: boolean;
  /** Live warning reasons; both false on a flagged lobby locked in before reasons were recorded. */
  fairness_outlier: boolean;
  fairness_team_separation: boolean;
  teams: EventTeam[];
  subs: LobbyPlayer[];
}

export interface EventGroupEvent {
  id: string;
  start_time: string;
  game_mode_id: string;
  game_mode_name: string;
  team_size: number;
  /** Expected length of one game in this mode, in minutes. */
  duration_minutes: number;
  registered_count: number;
  lobbies_count: number;
  player_registered: boolean;
  registrations: EventRegistration[];
  lobbies: EventLobby[];
  unplaced: EventRegistration[];
  /** No-show marks: every mark for the host; only the viewer's own ID (if marked) for anyone else. */
  absent_user_ids: string[];
}

export type EventSortLogic = "balanced" | "ranked";

export interface EventGroupDetail {
  id: string;
  name: string;
  owner_id: string;
  owner_name: string;
  owner_display_name: string;
  /** Non-empty when the host has enabled public pronouns; otherwise "". */
  owner_pronouns: string;
  game_mode_id: string;
  game_mode_name: string;
  game_id: string;
  game_name: string;
  join_link_base: string | null;
  team_size: number;
  sub_min: number;
  registration_open: boolean;
  region: string;
  sort_logic: EventSortLogic;
  deprioritize_noshows: boolean;
  /** No-show threshold for deprioritization; only meaningful while deprioritize_noshows is true. */
  max_noshows: number;
  created_at: string;
  updated_at: string;
  events: EventGroupEvent[];
  discord_guilds: DiscordGuild[];
  /** Host-only: user ID → no-show count (one per event) at this host in the last 6 months, for players at/above max_noshows. */
  excessive_no_shows: Record<string, number>;
  /** The viewer's own no-shows at this host in the last 6 months, one per event (earliest missed game's start time), oldest first. */
  viewer_no_show_dates: string[];
}

export interface DiscordGuild {
  id: string;
  name: string;
}

export interface GroupRegistrationEventInput {
  event_id: string;
  can_substitute: boolean;
  can_lobby_host: boolean;
}

export interface UpsertGroupRegistrationRequest {
  duo_request: string;
  events: GroupRegistrationEventInput[];
}

export interface Event {
  id: string;
  name: string;
  game_name: string;
  game_mode: string | null;
  region: string;
  event_date: string;
  host_name: string;
  host_display_name: string;
  host_id: string;
  registered_count: number;
  registration_open: boolean;
}

export interface EventsPage {
  event_groups: Event[];
  next_cursor: string | null;
  has_more: boolean;
}

export interface CreateTeamsResponse {
  sub_capacity_adjusted: boolean;
}

/** One of the host's upcoming series affected by banning a player (GET /events/:groupId/bans/:userId/impact). */
export interface BanImpactGroup {
  group_id: string;
  /** Empty when the series is unnamed. */
  name: string;
  /** True for the series the host is acting from. */
  is_current_group: boolean;
  registration_count: number;
  /** The player is on a team and no game in the series has started: all its teams will be deleted. */
  teams_will_be_deleted: boolean;
  /** The player is on a team in an upcoming game of a started series: the ban is blocked. */
  blocked_by_team: boolean;
  /** 1-based game numbers in the series where the player blocks the ban. */
  blocking_game_numbers: number[];
}

export interface BanImpact {
  groups: BanImpactGroup[];
  blocked: boolean;
}

/**
 * A player the current user has banned from their events. The ban is keyed on `discord_id`; the
 * profile fields are null when no account with that Discord ID exists any more.
 */
export interface HostBan {
  id: string;
  created_at: string;
  discord_id: string;
  user_id: string | null;
  discord_name: string | null;
  display_name: string | null;
  /** Discord avatar hash. */
  image_url: string | null;
}

export interface HostBansPage {
  bans: HostBan[];
  has_more: boolean;
  next_cursor: string;
}

export interface CompleteAuthResponse {
  access_token: string;
}