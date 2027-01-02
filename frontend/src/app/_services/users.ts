import api from "@/app/_lib/axios";
import { BanImpact, HostBansPage, User, UserGame } from "@/app/_types/types";

export interface UpdateUserPreferencesPayload {
  display_name: string | null;
  pronouns: string | null;
  show_pronouns: boolean;
  region: string | null;
  games?: {
    game_id: string;
    in_game_name: string;
    current_rank: string | null;
    peak_rank: string | null;
    show_rank: boolean;
  }[];
}

export interface UpsertUserGamePayload {
  in_game_name: string;
  current_rank: string | null;
  peak_rank: string | null;
  show_rank: boolean;
}

export async function fetchCurrentUser(signal?: AbortSignal): Promise<User> {
  const res = await api.get<User>("/users/me", signal ? { signal } : undefined);
  return res.data;
}

export async function fetchCurrentUserGames(signal?: AbortSignal): Promise<UserGame[]> {
  const res = await api.get<UserGame[]>("/users/me/games", signal ? { signal } : undefined);
  return res.data;
}

export async function updateCurrentUserPreferences(payload: UpdateUserPreferencesPayload): Promise<void> {
  await api.put("/users/me", payload);
}

export async function upsertCurrentUserGame(gameId: string, payload: UpsertUserGamePayload): Promise<void> {
  await api.put(`/users/me/games/${gameId}`, payload);
}

export async function deleteCurrentUserGame(gameId: string): Promise<void> {
  await api.delete(`/users/me/games/${gameId}`);
}

export async function fetchMyDiscordGuilds(signal?: AbortSignal): Promise<{ id: string; name: string }[]> {
  const res = await api.get<{ guilds: { id: string; name: string }[] }>(
    "/users/me/discord/guilds",
    signal ? { signal } : undefined,
  );
  return res.data.guilds ?? [];
}

/** One page of the players the current user has banned, newest first; pass the previous next_cursor for more. */
export async function fetchMyBans(cursor?: string, signal?: AbortSignal): Promise<HostBansPage> {
  const res = await api.get<HostBansPage>("/users/me/bans", {
    params: cursor ? { cursor } : undefined,
    signal,
  });
  return res.data;
}

/** Previews banning the player whose Discord username is discordName (the server ignores case). */
export async function fetchBanImpactByDiscordName(discordName: string, signal?: AbortSignal): Promise<BanImpact> {
  const res = await api.get<BanImpact>("/users/me/bans/impact", {
    params: { discord_name: discordName },
    signal,
  });
  return res.data;
}

/** Bans the player with Discord username discordName (the server ignores case) from all of the current user's events. */
export async function banByDiscordName(discordName: string): Promise<void> {
  await api.post("/users/me/bans", { discord_name: discordName });
}

/** Lifts one of the current user's bans; the player isn't re-added to events the ban removed them from. */
export async function unbanPlayer(banId: string): Promise<void> {
  await api.delete(`/users/me/bans/${banId}`);
}
