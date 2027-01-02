// Game and game-mode fetches, plus a small helper to surface Gin JSON error `message` fields.
import api from "@/app/_lib/axios";
import { Game, GameMode, GameRank } from "@/app/_types/types";

export async function fetchGames(signal?: AbortSignal): Promise<Game[]> {
  const res = await api.get<Game[]>("/games", signal ? { signal } : undefined);
  return res.data;
}

export async function fetchGamesForUser(ownerId: string, signal?: AbortSignal): Promise<Game[]> {
  const res = await api.get<Game[]>(`/games/users/${ownerId}`, signal ? { signal } : undefined);
  return res.data;
}

export async function fetchGameModes(gameId: string, signal?: AbortSignal): Promise<GameMode[]> {
  const res = await api.get<GameMode[]>(`/games/${gameId}/modes`, signal ? { signal } : undefined);
  return res.data;
}

export async function fetchGameRanks(gameId: string, signal?: AbortSignal): Promise<GameRank[]> {
  const res = await api.get<GameRank[]>(`/games/${gameId}/ranks`, signal ? { signal } : undefined);
  return res.data.sort((a, b) => a.order - b.order);
}

// Extracts the `message` field from a Gin error response body, falling back
// to a generic message. Use this in catch blocks for any mutating API call.
export function extractApiError(err: unknown, fallback = "Something went wrong. Please try again."): string {
  return (
    (err as { response?: { data?: { message?: string } } })?.response?.data?.message ?? fallback
  );
}

export interface DiscordGuildRestrictionDetails {
  code: "discord_guild_restricted";
  event_title: string;
  event_named: boolean;
  discord_guilds: { id: string; name: string }[];
}

/** 403 for a viewer the host has banned. Carries no event or host details by design. */
export interface EventAccessDeniedDetails {
  code: "event_access_denied";
}

/** Why the event page refused to open the group; `code` tells the variants apart. */
export type EventAccessDenial = DiscordGuildRestrictionDetails | EventAccessDeniedDetails;

/**
 * Reads an event-access 403 `details` object from an axios error: a Discord lock (with event and
 * server names) or a host ban (no details). Returns null for any other failure.
 */
export function extractEventAccessDenial(err: unknown): EventAccessDenial | null {
  const response = (err as {
    response?: {
      status?: number;
      data?: { details?: Partial<DiscordGuildRestrictionDetails> | Partial<EventAccessDeniedDetails> };
    };
  })?.response;
  if (response?.status !== 403) return null;
  const details = response.data?.details;
  if (details?.code === "event_access_denied") return { code: "event_access_denied" };
  if (details?.code !== "discord_guild_restricted") return null;
  return {
    code: "discord_guild_restricted",
    event_title: details.event_title ?? "",
    event_named: Boolean(details.event_named),
    discord_guilds: Array.isArray(details.discord_guilds) ? details.discord_guilds : [],
  };
}
