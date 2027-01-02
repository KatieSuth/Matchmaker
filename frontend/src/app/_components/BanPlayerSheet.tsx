"use client";

// Confirmation for banning a player from all of the host's events, shared by the event page and the
// settings page. Shows which upcoming series the player will be removed from, warns when a series'
// teams will be deleted, and blocks the ban when the player is on a team in a series that is
// already underway.
import { useId } from "react";
import { ResponsiveSheet } from "@/app/_components/ResponsiveSheet";
import { BanImpact, BanImpactGroup } from "@/app/_types/types";

interface Props {
  isOpen: boolean;
  onClose: () => void;
  /** Name shown in the title and copy; null falls back to "This player". */
  playerName: string | null;
  impact: BanImpact | null;
  impactLoading: boolean;
  impactError: string | null;
  confirmError: string | null;
  working: boolean;
  onConfirm: () => void;
}

/** Human label for a series: its name, or a neutral fallback when unnamed. */
function seriesName(group: BanImpactGroup): string {
  return group.name.trim() || "an unnamed event";
}

/** "Game 2" / "Games 2 and 3" / "Games 2, 3 and 4". */
function formatGameNumbers(numbers: number[]): string {
  if (numbers.length === 1) return `Game ${numbers[0]}`;
  return `Games ${numbers.slice(0, -1).join(", ")} and ${numbers[numbers.length - 1]}`;
}

function WarningIcon() {
  return (
    <svg width="14" height="14" viewBox="0 0 14 14" fill="none" aria-hidden className="mt-0.5 shrink-0">
      <path d="M7 1.5l6 11H1l6-11z" stroke="currentColor" strokeWidth="1.3" strokeLinejoin="round" />
      <path d="M7 5.5v3M7 10.4v.1" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" />
    </svg>
  );
}

export function BanPlayerSheet({
  isOpen,
  onClose,
  playerName,
  impact,
  impactLoading,
  impactError,
  confirmError,
  working,
  onConfirm,
}: Props) {
  const teamsWarningId = useId();
  const blockedNoticeId = useId();
  const name = playerName ?? "This player";

  const teamDeletions = impact?.groups.filter((group) => group.teams_will_be_deleted) ?? [];
  const blockers = impact?.groups.filter((group) => group.blocked_by_team) ?? [];
  const blocked = impact?.blocked ?? false;
  const canConfirm = !!impact && !impactLoading && !impactError && !blocked && !working;
  const describedBy =
    [blockers.length > 0 ? blockedNoticeId : null, teamDeletions.length > 0 ? teamsWarningId : null]
      .filter(Boolean)
      .join(" ") || undefined;

  return (
    <ResponsiveSheet isOpen={isOpen} onClose={onClose} title={`Ban ${name}`}>
      <div className="flex flex-col gap-4">
        {!impactError && (
          <p className="text-sm text-[var(--color-text-soft)]">
            {name} will be removed from your upcoming events and won&apos;t be able to register for any events you
            run.
          </p>
        )}

        {impactLoading && (
          <p role="status" className="text-sm text-[var(--color-text-muted)]">
            Checking upcoming events…
          </p>
        )}

        {impactError && (
          <p role="alert" className="rounded-lg border border-red-400/40 bg-red-500/10 px-3 py-2 text-sm text-red-200">
            {impactError}
          </p>
        )}

        {impact && !impactLoading && (
          <>
            {impact.groups.length === 0 ? (
              <p className="text-sm text-[var(--color-text-soft)]">
                {name} isn&apos;t registered for any of your upcoming events.
              </p>
            ) : (
              <div className="flex flex-col gap-1.5">
                <p className="text-sm text-[var(--color-text-soft)]">They&apos;ll be removed from:</p>
                <ul className="list-disc pl-5 text-sm text-[var(--color-text-soft)]">
                  {impact.groups.map((group) => (
                    <li key={group.group_id}>
                      {group.is_current_group ? "This event" : seriesName(group)}
                      {` (${group.registration_count} ${group.registration_count === 1 ? "game" : "games"})`}
                    </li>
                  ))}
                </ul>
              </div>
            )}
            <p className="text-xs text-[var(--color-text-muted)]">Games that have already started won&apos;t change.</p>

            {blockers.length > 0 && (
              <div
                id={blockedNoticeId}
                className="flex gap-2 rounded-lg border border-red-400/40 bg-red-500/10 px-3 py-2.5 text-sm text-red-200"
              >
                <WarningIcon />
                <div className="flex flex-col gap-1">
                  <p className="font-semibold">Can&apos;t ban yet</p>
                  {blockers.map((group) => (
                    <p key={group.group_id}>
                      {name} is on a team in {formatGameNumbers(group.blocking_game_numbers)} of{" "}
                      {group.is_current_group ? "this event" : seriesName(group)}, which is already underway. Swap
                      them with a substitute first, then ban.
                    </p>
                  ))}
                </div>
              </div>
            )}

            {teamDeletions.length > 0 && (
              <div
                id={teamsWarningId}
                className="flex gap-2 rounded-lg border border-amber-400/40 bg-amber-500/10 px-3 py-2.5 text-sm text-amber-200"
              >
                <WarningIcon />
                <div className="flex flex-col gap-1">
                  <p className="font-semibold">Teams will be deleted</p>
                  {teamDeletions.map((group) =>
                    group.is_current_group ? (
                      <p key={group.group_id}>
                        {name} is on a team in this event, so all teams for this event will be deleted and need to be
                        remade. Any manual changes you&apos;ve made to teams will be lost.
                      </p>
                    ) : (
                      <p key={group.group_id}>
                        {name} is on a team in {seriesName(group)}, so all teams for that event will be deleted and
                        need to be remade. Any manual changes you&apos;ve made to teams will be lost.
                      </p>
                    ),
                  )}
                  <p>To avoid this, swap {name} with a substitute or unplaced player before banning.</p>
                </div>
              </div>
            )}
          </>
        )}

        {confirmError && (
          <p role="alert" className="rounded-lg border border-red-400/40 bg-red-500/10 px-3 py-2 text-sm text-red-200">
            {confirmError}
          </p>
        )}

        <div className="flex justify-end gap-2">
          <button
            type="button"
            data-autofocus
            onClick={onClose}
            className="rounded-lg border border-white/10 bg-white/[0.03] px-3 py-2 text-sm text-[var(--color-text-soft)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-text-soft)]"
          >
            Cancel
          </button>
          <button
            type="button"
            onClick={onConfirm}
            disabled={!canConfirm}
            aria-describedby={describedBy}
            className="rounded-lg border border-red-400/40 bg-red-500/15 px-3 py-2 text-sm font-medium text-red-200 hover:bg-red-500/25 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-red-200 disabled:opacity-40"
          >
            {working ? "Banning…" : "Ban Player"}
          </button>
        </div>
      </div>
    </ResponsiveSheet>
  );
}
