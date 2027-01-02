"use client";

// Confirmation for lifting a ban from the settings ban list. Makes clear the player can register
// again but isn't put back into events the ban removed them from.
import { ResponsiveSheet } from "@/app/_components/ResponsiveSheet";

interface Props {
  isOpen: boolean;
  onClose: () => void;
  playerName: string | null;
  error: string | null;
  working: boolean;
  onConfirm: () => void;
}

export function UnbanPlayerSheet({ isOpen, onClose, playerName, error, working, onConfirm }: Props) {
  const name = playerName ?? "This player";
  return (
    <ResponsiveSheet isOpen={isOpen} onClose={onClose} title={`Unban ${name}`}>
      <div className="flex flex-col gap-4">
        <p className="text-sm text-[var(--color-text-soft)]">
          {name} will be able to register for your events again. They won&apos;t be added back to events they were
          removed from when you banned them.
        </p>

        {error && (
          <p role="alert" className="rounded-lg border border-red-400/40 bg-red-500/10 px-3 py-2 text-sm text-red-200">
            {error}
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
            disabled={working}
            className="rounded-lg border border-white/10 bg-white/[0.06] px-3 py-2 text-sm font-medium text-[var(--color-text)] hover:bg-white/[0.1] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-accent-blue)]/40 disabled:opacity-40"
          >
            {working ? "Unbanning…" : "Unban"}
          </button>
        </div>
      </div>
    </ResponsiveSheet>
  );
}
