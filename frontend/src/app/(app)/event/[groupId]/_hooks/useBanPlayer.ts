"use client";

// State for the host's "Ban Player" flow on the event page: opening the sheet previews the ban's
// impact across the host's upcoming events, and confirming bans the player then reloads the group.
import { useBanConfirmation } from "@/app/_hooks/useBanConfirmation";
import { formatUserDisplayLabel } from "@/app/_lib/userDisplayName";
import { banPlayer, fetchBanImpact } from "@/app/_services/events";
import { EventGroupDetail, EventRegistration } from "@/app/_types/types";
import { PendingBan } from "@/app/(app)/event/[groupId]/_types";

/** Manages the ban sheet for a player in group: impact preview (abortable), confirmation, and errors. */
export function useBanPlayer(
  group: EventGroupDetail | null,
  loadGroup: () => Promise<void>,
  setWorking: (working: boolean) => void,
) {
  const groupId = group?.id ?? "";
  const ban = useBanConfirmation<PendingBan>({
    fetchImpact: (target, signal) => fetchBanImpact(groupId, target.userId, signal),
    applyBan: (target) => banPlayer(groupId, target.userId),
    onBanned: () => loadGroup(),
    setWorking,
  });

  const openBanSheet = (registration: EventRegistration) => {
    if (!group) return;
    ban.open({
      userId: registration.user_id,
      userName: formatUserDisplayLabel(registration.display_name, registration.discord_name),
    });
  };

  return {
    banSheetOpen: ban.target !== null,
    pendingBan: ban.target,
    impact: ban.impact,
    impactLoading: ban.impactLoading,
    impactError: ban.impactError,
    confirmError: ban.confirmError,
    openBanSheet,
    closeBanSheet: ban.close,
    confirmBan: ban.confirm,
  };
}
