// Tests for the ban-player flow: impact preview (with abort), confirmation, and error handling.
import { act, renderHook, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { server } from "@/test/msw/server";
import { TEST_API_URL } from "@/test/constants";
import { buildBanImpact, buildBanImpactGroup, buildEventGroupDetail, buildEventRegistration } from "@/test/fixtures";
import { useBanPlayer } from "./useBanPlayer";

const IMPACT_URL = `${TEST_API_URL}/events/:groupId/bans/:userId/impact`;
const BAN_URL = `${TEST_API_URL}/events/:groupId/bans`;

const target = buildEventRegistration({ user_id: "target-1", display_name: "Target", discord_name: "target#0001" });

function setup(group = buildEventGroupDetail({ id: "group-1" })) {
  const loadGroup = vi.fn().mockResolvedValue(undefined);
  const setWorking = vi.fn();
  const view = renderHook(() => useBanPlayer(group, loadGroup, setWorking));
  return { ...view, loadGroup, setWorking };
}

/** Resolves an impact request only when the returned `release` is called. */
function deferredImpact(impact = buildBanImpact()) {
  let release: () => void = () => {};
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  return {
    handler: http.get(IMPACT_URL, async () => {
      await gate;
      return HttpResponse.json(impact);
    }),
    release: () => release(),
  };
}

describe("useBanPlayer", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("opening the sheet sets the pending player, shows loading, then the impact", async () => {
    const impact = buildBanImpact({ groups: [buildBanImpactGroup({ teams_will_be_deleted: true })] });
    const deferred = deferredImpact(impact);
    server.use(deferred.handler);
    const { result } = setup();

    act(() => result.current.openBanSheet(target));

    expect(result.current.banSheetOpen).toBe(true);
    expect(result.current.pendingBan).toEqual({ userId: "target-1", userName: "Target @target#0001" });
    expect(result.current.impactLoading).toBe(true);
    expect(result.current.impact).toBeNull();

    deferred.release();
    await waitFor(() => expect(result.current.impactLoading).toBe(false));
    expect(result.current.impact).toEqual(impact);
    expect(result.current.impactError).toBeNull();
  });

  it("requests the impact for the viewed group and chosen player", async () => {
    let path = "";
    server.use(
      http.get(IMPACT_URL, ({ request }) => {
        path = new URL(request.url).pathname;
        return HttpResponse.json(buildBanImpact());
      }),
    );
    const { result } = setup();

    act(() => result.current.openBanSheet(target));

    await waitFor(() => expect(result.current.impact).not.toBeNull());
    expect(path).toBe("/api/events/group-1/bans/target-1/impact");
  });

  it("sets impactError with the API message when the preview fails", async () => {
    server.use(http.get(IMPACT_URL, () => HttpResponse.json({ status: "error", message: "Player not found" }, { status: 404 })));
    const { result } = setup();

    act(() => result.current.openBanSheet(target));

    await waitFor(() => expect(result.current.impactError).toBe("Player not found"));
    expect(result.current.impact).toBeNull();
    expect(result.current.impactLoading).toBe(false);
  });

  it("falls back to a generic preview error when the API gives no message", async () => {
    server.use(http.get(IMPACT_URL, () => new HttpResponse(null, { status: 500 })));
    const { result } = setup();

    act(() => result.current.openBanSheet(target));

    await waitFor(() =>
      expect(result.current.impactError).toBe("Could not check this player's upcoming events. Close this and try again."),
    );
  });

  it("closing the sheet aborts the preview and ignores its late response", async () => {
    const deferred = deferredImpact(buildBanImpact({ groups: [buildBanImpactGroup()] }));
    server.use(deferred.handler);
    const abortSpy = vi.spyOn(AbortController.prototype, "abort");
    const { result } = setup();
    act(() => result.current.openBanSheet(target));

    act(() => result.current.closeBanSheet());
    expect(abortSpy).toHaveBeenCalled();

    deferred.release();
    await new Promise((resolve) => setTimeout(resolve, 20));

    expect(result.current.banSheetOpen).toBe(false);
    expect(result.current.pendingBan).toBeNull();
    expect(result.current.impact).toBeNull();
    expect(result.current.impactError).toBeNull();
    expect(result.current.impactLoading).toBe(false);
    abortSpy.mockRestore();
  });

  it("choosing another player aborts the first preview and applies only the second result", async () => {
    let releaseFirst: () => void = () => {};
    const firstGate = new Promise<void>((resolve) => {
      releaseFirst = resolve;
    });
    const firstImpact = buildBanImpact({ groups: [buildBanImpactGroup({ name: "First" })] });
    const secondImpact = buildBanImpact({ groups: [buildBanImpactGroup({ name: "Second" })] });
    server.use(
      http.get(IMPACT_URL, async ({ params }) => {
        if (params.userId === "target-1") {
          await firstGate;
          return HttpResponse.json(firstImpact);
        }
        return HttpResponse.json(secondImpact);
      }),
    );
    const other = buildEventRegistration({ user_id: "target-2", display_name: "Other", discord_name: "other#0002" });
    const { result } = setup();

    act(() => result.current.openBanSheet(target));
    act(() => result.current.openBanSheet(other));
    await waitFor(() => expect(result.current.impact).toEqual(secondImpact));

    releaseFirst();
    await new Promise((resolve) => setTimeout(resolve, 20));

    expect(result.current.impact).toEqual(secondImpact);
    expect(result.current.pendingBan?.userId).toBe("target-2");
    expect(result.current.impactError).toBeNull();
  });

  it("does nothing when the group hasn't loaded", () => {
    const loadGroup = vi.fn();
    const { result } = renderHook(() => useBanPlayer(null, loadGroup, vi.fn()));

    act(() => result.current.openBanSheet(target));

    expect(result.current.banSheetOpen).toBe(false);
  });

  it("a successful confirm bans the player, closes the sheet and reloads the group", async () => {
    let body: unknown;
    server.use(
      http.post(BAN_URL, async ({ request }) => {
        body = await request.json();
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const { result, loadGroup, setWorking } = setup();
    act(() => result.current.openBanSheet(target));
    await waitFor(() => expect(result.current.impact).not.toBeNull());

    await act(async () => {
      await result.current.confirmBan();
    });

    expect(body).toEqual({ user_id: "target-1" });
    expect(result.current.banSheetOpen).toBe(false);
    expect(loadGroup).toHaveBeenCalledTimes(1);
    expect(setWorking.mock.calls).toEqual([[true], [false]]);
  });

  it("a 409 keeps the sheet open, shows the backend message, and refreshes the preview", async () => {
    let impactCalls = 0;
    const blocked = buildBanImpact({
      groups: [buildBanImpactGroup({ blocked_by_team: true, blocking_game_numbers: [2] })],
    });
    server.use(
      http.get(IMPACT_URL, () => {
        impactCalls += 1;
        return HttpResponse.json(impactCalls === 1 ? buildBanImpact() : blocked);
      }),
      http.post(BAN_URL, () =>
        HttpResponse.json({ status: "error", message: "Swap this player with a substitute before banning" }, { status: 409 }),
      ),
    );
    const { result, loadGroup, setWorking } = setup();
    act(() => result.current.openBanSheet(target));
    await waitFor(() => expect(result.current.impact).not.toBeNull());

    await act(async () => {
      await result.current.confirmBan();
    });

    expect(result.current.banSheetOpen).toBe(true);
    expect(result.current.confirmError).toBe("Swap this player with a substitute before banning");
    expect(loadGroup).not.toHaveBeenCalled();
    await waitFor(() => expect(result.current.impact).toEqual(blocked));
    expect(impactCalls).toBe(2);
    expect(setWorking.mock.calls).toEqual([[true], [false]]);
  });

  it("a 500 shows a generic error without refreshing the preview", async () => {
    let impactCalls = 0;
    server.use(
      http.get(IMPACT_URL, () => {
        impactCalls += 1;
        return HttpResponse.json(buildBanImpact());
      }),
      http.post(BAN_URL, () => new HttpResponse(null, { status: 500 })),
    );
    const { result, loadGroup, setWorking } = setup();
    act(() => result.current.openBanSheet(target));
    await waitFor(() => expect(result.current.impact).not.toBeNull());

    await act(async () => {
      await result.current.confirmBan();
    });

    expect(result.current.confirmError).toBe("Could not ban this player. Please try again.");
    expect(result.current.banSheetOpen).toBe(true);
    expect(impactCalls).toBe(1);
    expect(loadGroup).not.toHaveBeenCalled();
    expect(setWorking.mock.calls).toEqual([[true], [false]]);
  });

  it("clears a previous confirm error when the sheet is reopened", async () => {
    server.use(http.post(BAN_URL, () => new HttpResponse(null, { status: 500 })));
    const { result } = setup();
    act(() => result.current.openBanSheet(target));
    await waitFor(() => expect(result.current.impact).not.toBeNull());
    await act(async () => {
      await result.current.confirmBan();
    });
    expect(result.current.confirmError).not.toBeNull();

    act(() => result.current.closeBanSheet());
    act(() => result.current.openBanSheet(target));

    expect(result.current.confirmError).toBeNull();
  });

  it("confirmBan is a no-op without a pending player", async () => {
    const { result, setWorking } = setup();
    await act(async () => {
      await result.current.confirmBan();
    });
    expect(setWorking).not.toHaveBeenCalled();
  });
});
