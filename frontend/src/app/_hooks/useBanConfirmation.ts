"use client";

// Shared state machine for confirming a host ban, used by the event page (ban by player) and the
// settings page (ban by Discord username): opening previews the ban's impact (abortable), and
// confirming applies it, keeping the sheet open with the error when it fails.
import { useCallback, useEffect, useRef, useState } from "react";
import { isCanceledError } from "@/app/_lib/http";
import { extractApiError } from "@/app/_services/games";
import { BanImpact } from "@/app/_types/types";

const IMPACT_ERROR = "Could not check this player's upcoming events. Close this and try again.";
const BAN_ERROR = "Could not ban this player. Please try again.";

interface Options<T> {
  /** Loads the ban preview for target; must respect the signal. */
  fetchImpact: (target: T, signal: AbortSignal) => Promise<BanImpact>;
  /** Applies the ban to target. */
  applyBan: (target: T) => Promise<void>;
  /** Runs after a successful ban, once the sheet has closed (e.g. reload the page's data). */
  onBanned: (target: T) => Promise<void> | void;
  /** Mirrors the confirm request's in-flight state to the caller. */
  setWorking: (working: boolean) => void;
}

/** Manages a ban confirmation for a target of type T (null while no sheet is open). */
export function useBanConfirmation<T>({ fetchImpact, applyBan, onBanned, setWorking }: Options<T>) {
  const [target, setTarget] = useState<T | null>(null);
  const [impact, setImpact] = useState<BanImpact | null>(null);
  const [impactLoading, setImpactLoading] = useState(false);
  const [impactError, setImpactError] = useState<string | null>(null);
  const [confirmError, setConfirmError] = useState<string | null>(null);
  const impactRequestRef = useRef<AbortController | null>(null);
  // Latest callbacks, so the stable loadImpact never calls a stale closure.
  const optionsRef = useRef({ fetchImpact, applyBan, onBanned, setWorking });
  useEffect(() => {
    optionsRef.current = { fetchImpact, applyBan, onBanned, setWorking };
  });

  // Fetches the preview for next, replacing any earlier one; cancellations are ignored.
  const loadImpact = useCallback((next: T) => {
    impactRequestRef.current?.abort();
    const ac = new AbortController();
    impactRequestRef.current = ac;
    setImpact(null);
    setImpactError(null);
    setImpactLoading(true);
    optionsRef.current
      .fetchImpact(next, ac.signal)
      .then((result) => {
        if (!ac.signal.aborted) setImpact(result);
      })
      .catch((err: unknown) => {
        if (ac.signal.aborted || isCanceledError(err)) return;
        setImpactError(extractApiError(err, IMPACT_ERROR));
      })
      .finally(() => {
        if (impactRequestRef.current === ac) setImpactLoading(false);
      });
  }, []);

  useEffect(() => () => impactRequestRef.current?.abort(), []);

  /** Opens the sheet for next and starts its preview. */
  const open = (next: T) => {
    setConfirmError(null);
    setTarget(next);
    loadImpact(next);
  };

  /** Closes the sheet, aborting any in-flight preview and clearing all state. */
  const close = () => {
    impactRequestRef.current?.abort();
    impactRequestRef.current = null;
    setTarget(null);
    setImpact(null);
    setImpactLoading(false);
    setImpactError(null);
    setConfirmError(null);
  };

  /** Applies the ban; on success closes and runs onBanned, otherwise shows the error in the sheet. */
  const confirm = async () => {
    if (target === null) return;
    const { applyBan: apply, onBanned: banned, setWorking: working } = optionsRef.current;
    setConfirmError(null);
    try {
      working(true);
      await apply(target);
      close();
      await banned(target);
    } catch (err) {
      setConfirmError(extractApiError(err, BAN_ERROR));
      // 409 means the roster changed since the preview (now blocked); refresh it so the sheet says why.
      if ((err as { response?: { status?: number } })?.response?.status === 409) {
        loadImpact(target);
      }
    } finally {
      working(false);
    }
  };

  return { target, impact, impactLoading, impactError, confirmError, open, close, confirm };
}
