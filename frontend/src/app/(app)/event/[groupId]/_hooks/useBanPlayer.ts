"use client";

// State for the host's "Ban Player" flow: opening the sheet previews the ban's impact across the
// host's upcoming events, and confirming bans the player then reloads the group.
import { useCallback, useEffect, useRef, useState } from "react";
import { isCanceledError } from "@/app/_lib/http";
import { formatUserDisplayLabel } from "@/app/_lib/userDisplayName";
import { banPlayer, fetchBanImpact } from "@/app/_services/events";
import { extractApiError } from "@/app/_services/games";
import { BanImpact, EventGroupDetail, EventRegistration } from "@/app/_types/types";
import { PendingBan } from "@/app/(app)/event/[groupId]/_types";

const IMPACT_ERROR = "Could not check this player's upcoming events. Close this and try again.";
const BAN_ERROR = "Could not ban this player. Please try again.";

/** Manages the ban sheet: impact preview (abortable), confirmation, and error states. */
export function useBanPlayer(
  group: EventGroupDetail | null,
  loadGroup: () => Promise<void>,
  setWorking: (working: boolean) => void,
) {
  const [pendingBan, setPendingBan] = useState<PendingBan | null>(null);
  const [impact, setImpact] = useState<BanImpact | null>(null);
  const [impactLoading, setImpactLoading] = useState(false);
  const [impactError, setImpactError] = useState<string | null>(null);
  const [confirmError, setConfirmError] = useState<string | null>(null);
  const impactRequestRef = useRef<AbortController | null>(null);

  // Aborts any in-flight preview so a late response can't overwrite a newer one.
  const abortImpactRequest = () => {
    impactRequestRef.current?.abort();
    impactRequestRef.current = null;
  };

  // Fetches the preview for userId, replacing any earlier one; cancellations are ignored.
  const loadImpact = useCallback((groupId: string, userId: string) => {
    impactRequestRef.current?.abort();
    const ac = new AbortController();
    impactRequestRef.current = ac;
    setImpact(null);
    setImpactError(null);
    setImpactLoading(true);
    fetchBanImpact(groupId, userId, ac.signal)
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

  const openBanSheet = (registration: EventRegistration) => {
    if (!group) return;
    setConfirmError(null);
    setPendingBan({
      userId: registration.user_id,
      userName: formatUserDisplayLabel(registration.display_name, registration.discord_name),
    });
    loadImpact(group.id, registration.user_id);
  };

  const closeBanSheet = () => {
    abortImpactRequest();
    setPendingBan(null);
    setImpact(null);
    setImpactLoading(false);
    setImpactError(null);
    setConfirmError(null);
  };

  const confirmBan = async () => {
    if (!group || !pendingBan) return;
    setConfirmError(null);
    try {
      setWorking(true);
      await banPlayer(group.id, pendingBan.userId);
      closeBanSheet();
      await loadGroup();
    } catch (err) {
      setConfirmError(extractApiError(err, BAN_ERROR));
      // 409 means the roster changed since the preview (now blocked); refresh it so the sheet says why.
      if ((err as { response?: { status?: number } })?.response?.status === 409) {
        loadImpact(group.id, pendingBan.userId);
      }
    } finally {
      setWorking(false);
    }
  };

  return {
    banSheetOpen: pendingBan !== null,
    pendingBan,
    impact,
    impactLoading,
    impactError,
    confirmError,
    openBanSheet,
    closeBanSheet,
    confirmBan,
  };
}
