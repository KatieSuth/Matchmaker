"use client";

// "Data and Privacy" settings: the players the current user has banned from their events (each
// with an Unban action), and a form to ban someone by exact Discord username. Banning runs through
// the same preview/confirm sheet and server-side rules as "Ban Player" on the event page.
import { FormEvent, useEffect, useId, useRef, useState } from "react";
import Image from "next/image";
import { BanPlayerSheet } from "@/app/_components/BanPlayerSheet";
import { SectionDivider } from "@/app/_components/SectionDivider";
import { useAuth } from "@/app/_context/AuthContext";
import { useBanConfirmation } from "@/app/_hooks/useBanConfirmation";
import { useCancelableFetch } from "@/app/_hooks/useCancelableFetch";
import { discordAvatarUrl } from "@/app/_lib/constants";
import { isCanceledError } from "@/app/_lib/http";
import { inputCls } from "@/app/_lib/styles";
import { formatUserDisplayLabel } from "@/app/_lib/userDisplayName";
import { extractApiError } from "@/app/_services/games";
import { banByDiscordName, fetchBanImpactByDiscordName, fetchMyBans, unbanPlayer } from "@/app/_services/users";
import { HostBan } from "@/app/_types/types";
import { UnbanPlayerSheet } from "./UnbanPlayerSheet";

const LIST_ERROR = "Could not load your banned players. Refresh the page to try again.";
const MORE_ERROR = "Could not load more banned players. Please try again.";
const UNBAN_ERROR = "Could not unban this player. Please try again.";

/** The username the host typed, which is the identity the ban sheet previews and applies. */
interface DiscordNameBan {
  discordName: string;
}

/** Name shown for a ban; bans outlive accounts, so the profile may be gone. */
function banLabel(ban: HostBan): string {
  if (!ban.discord_name && !ban.display_name) return "Deleted account";
  return formatUserDisplayLabel(ban.display_name, ban.discord_name);
}

/** "Nov 1, 2026" in the viewer's locale. */
function formatBanDate(iso: string): string {
  return new Date(iso).toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" });
}

export function DataPrivacySection() {
  const { isAuthenticated, isLoading: authLoading } = useAuth();
  const inputId = useId();
  const hintId = useId();
  const errorId = useId();

  const [bans, setBans] = useState<HostBan[] | null>(null);
  const [hasMore, setHasMore] = useState(false);
  const [nextCursor, setNextCursor] = useState("");
  const [listError, setListError] = useState<string | null>(null);
  const [loadingMore, setLoadingMore] = useState(false);
  const [moreError, setMoreError] = useState<string | null>(null);
  const [reloadKey, setReloadKey] = useState(0);

  const [discordName, setDiscordName] = useState("");
  const [inputError, setInputError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [working, setWorking] = useState(false);

  const [pendingUnban, setPendingUnban] = useState<HostBan | null>(null);
  const [unbanError, setUnbanError] = useState<string | null>(null);
  const [unbanning, setUnbanning] = useState(false);
  const listHeadingRef = useRef<HTMLHeadingElement>(null);
  const focusListAfterUnbanRef = useRef(false);

  // The unbanned row (and its button, the sheet's opener) is gone, so focus would fall to the page;
  // move it to the list heading instead. Runs after the sheet's own focus-restore effect.
  useEffect(() => {
    if (!focusListAfterUnbanRef.current || pendingUnban) return;
    focusListAfterUnbanRef.current = false;
    listHeadingRef.current?.focus();
  }, [pendingUnban]);

  const ban = useBanConfirmation<DiscordNameBan>({
    fetchImpact: (target, signal) => fetchBanImpactByDiscordName(target.discordName, signal),
    applyBan: (target) => banByDiscordName(target.discordName),
    onBanned: (target) => {
      setDiscordName("");
      setNotice(`${target.discordName} has been banned.`);
      setReloadKey((key) => key + 1);
    },
    setWorking,
  });

  // First page of bans; re-fetched from the top after each ban so the new one appears first.
  useCancelableFetch({
    fetcher: (signal) => fetchMyBans(undefined, signal),
    enabled: !authLoading && isAuthenticated,
    onSuccess: (page) => {
      setBans(page.bans);
      setHasMore(page.has_more);
      setNextCursor(page.next_cursor);
      setListError(null);
      setMoreError(null);
    },
    onError: () => setListError(LIST_ERROR),
    deps: [authLoading, isAuthenticated, reloadKey],
  });

  const loadMore = async () => {
    setLoadingMore(true);
    setMoreError(null);
    try {
      const page = await fetchMyBans(nextCursor);
      setBans((current) => [...(current ?? []), ...page.bans]);
      setHasMore(page.has_more);
      setNextCursor(page.next_cursor);
    } catch (err) {
      if (!isCanceledError(err)) setMoreError(extractApiError(err, MORE_ERROR));
    } finally {
      setLoadingMore(false);
    }
  };

  const openUnban = (target: HostBan) => {
    setUnbanError(null);
    setPendingUnban(target);
  };

  const closeUnban = () => {
    setPendingUnban(null);
    setUnbanError(null);
  };

  // Removes the ban locally on success; keyset cursors stay valid when an earlier row disappears.
  const confirmUnban = async () => {
    if (!pendingUnban) return;
    const target = pendingUnban;
    setUnbanError(null);
    setUnbanning(true);
    try {
      await unbanPlayer(target.id);
      setBans((current) => current?.filter((entry) => entry.id !== target.id) ?? null);
      setNotice(`${banLabel(target)} has been unbanned.`);
      focusListAfterUnbanRef.current = true;
      closeUnban();
    } catch (err) {
      setUnbanError(extractApiError(err, UNBAN_ERROR));
    } finally {
      setUnbanning(false);
    }
  };

  const onSubmit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    setNotice(null);
    const trimmed = discordName.trim();
    if (!trimmed) {
      setInputError("Enter a Discord username.");
      return;
    }
    setInputError(null);
    ban.open({ discordName: trimmed });
  };

  return (
    <section aria-labelledby={`${inputId}-heading`} className="flex flex-col gap-3">
      <div id={`${inputId}-heading`}>
        <SectionDivider title="Data and Privacy" />
      </div>

      <div className="card rounded-xl p-5 flex flex-col gap-5 relative overflow-hidden">
        <div className="absolute top-0 left-4 right-4 h-px bg-top-edge opacity-20 rounded-full" />

        <div className="flex flex-col gap-1">
          <h3 ref={listHeadingRef} tabIndex={-1} className="text-sm font-medium text-[var(--color-text)] focus:outline-none">
            Banned players
          </h3>
          <p className="text-sm text-[var(--color-text-muted)]">
            Banned players can&apos;t register for any events you host, and banning someone removes them from your
            upcoming events.
          </p>
        </div>

        <form onSubmit={onSubmit} noValidate className="flex flex-col gap-1.5">
          <label htmlFor={inputId} className="text-xs font-medium tracking-wide text-[var(--color-text-soft)]">
            Discord username
          </label>
          <p id={hintId} className="text-xs text-[var(--color-text-muted)] -mt-0.5">
            The username must match the player&apos;s Discord username exactly, or no one will be banned.
          </p>
          <div className="flex gap-2">
            <input
              id={inputId}
              type="text"
              value={discordName}
              onChange={(e) => {
                setDiscordName(e.target.value);
                if (inputError) setInputError(null);
              }}
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              placeholder="e.g. player_name"
              aria-describedby={inputError ? `${hintId} ${errorId}` : hintId}
              aria-invalid={inputError ? true : undefined}
              className={inputCls}
            />
            <button
              type="submit"
              disabled={working}
              className="shrink-0 px-4 py-2 rounded-lg text-sm font-medium border border-white/10 bg-white/[0.03]
                         text-[var(--color-text-danger)] hover:bg-[var(--color-text-danger)]/10
                         focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-text-danger)]/50
                         disabled:opacity-40 disabled:cursor-not-allowed transition-colors duration-150"
            >
              Ban
            </button>
          </div>
          {inputError && (
            <p id={errorId} className="text-xs text-[var(--color-text-danger)]">
              {inputError}
            </p>
          )}
          <p role="status" className="text-xs text-emerald-400 min-h-4">
            {notice}
          </p>
        </form>

        <BanList
          bans={bans}
          listError={listError}
          hasMore={hasMore}
          loadingMore={loadingMore}
          moreError={moreError}
          onLoadMore={() => void loadMore()}
          onUnban={openUnban}
        />
      </div>

      <BanPlayerSheet
        isOpen={ban.target !== null}
        onClose={ban.close}
        playerName={ban.target?.discordName ?? null}
        impact={ban.impact}
        impactLoading={ban.impactLoading}
        impactError={ban.impactError}
        confirmError={ban.confirmError}
        working={working}
        onConfirm={() => void ban.confirm()}
      />

      <UnbanPlayerSheet
        isOpen={pendingUnban !== null}
        onClose={closeUnban}
        playerName={pendingUnban ? banLabel(pendingUnban) : null}
        error={unbanError}
        working={unbanning}
        onConfirm={() => void confirmUnban()}
      />
    </section>
  );
}

interface BanListProps {
  bans: HostBan[] | null;
  listError: string | null;
  hasMore: boolean;
  loadingMore: boolean;
  moreError: string | null;
  onLoadMore: () => void;
  onUnban: (ban: HostBan) => void;
}

/** The ban list with its loading, error, empty and "load more" states, and an Unban action per entry. */
function BanList({ bans, listError, hasMore, loadingMore, moreError, onLoadMore, onUnban }: BanListProps) {
  if (listError) {
    return (
      <p role="alert" className="text-sm text-[var(--color-text-danger)]">
        {listError}
      </p>
    );
  }
  if (bans === null) {
    return (
      <p role="status" className="text-sm text-[var(--color-text-muted)]">
        Loading banned players…
      </p>
    );
  }
  if (bans.length === 0) {
    return <p className="text-sm text-[var(--color-text-muted)]">You haven&apos;t banned anyone.</p>;
  }

  return (
    <div className="flex flex-col gap-3">
      <ul aria-label="Banned players" className="flex flex-col divide-y divide-white/5">
        {bans.map((ban) => (
          <li key={ban.id} className="flex items-center gap-3 py-2.5">
            <Image
              src={discordAvatarUrl(ban.discord_id, ban.image_url, 64)}
              alt=""
              width={32}
              height={32}
              className="rounded-full flex-shrink-0 ring-1 ring-white/10"
            />
            <div className="min-w-0 flex-1">
              <p className="text-sm text-[var(--color-text)] truncate">{banLabel(ban)}</p>
              <p className="text-xs text-[var(--color-text-muted)]">
                Banned <time dateTime={ban.created_at}>{formatBanDate(ban.created_at)}</time>
              </p>
            </div>
            <button
              type="button"
              onClick={() => onUnban(ban)}
              aria-label={`Unban ${banLabel(ban)}`}
              className="shrink-0 px-3 py-1.5 rounded-lg text-xs border border-white/10 bg-white/[0.03]
                         text-[var(--color-text-soft)] hover:bg-white/[0.07] hover:text-[var(--color-text)]
                         focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-accent-blue)]/40
                         transition-colors duration-150"
            >
              Unban
            </button>
          </li>
        ))}
      </ul>
      {moreError && (
        <p role="alert" className="text-xs text-[var(--color-text-danger)]">
          {moreError}
        </p>
      )}
      {hasMore && (
        <button
          type="button"
          onClick={onLoadMore}
          disabled={loadingMore}
          className="self-start px-4 py-2 rounded-lg text-sm border border-white/10 bg-white/[0.03]
                     text-[var(--color-text-soft)] hover:bg-white/[0.07] hover:text-[var(--color-text)]
                     focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-accent-blue)]/40
                     disabled:opacity-40 disabled:cursor-not-allowed transition-colors duration-150"
        >
          {loadingMore ? "Loading…" : "Show more"}
        </button>
      )}
    </div>
  );
}
