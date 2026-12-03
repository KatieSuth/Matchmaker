// Tests for the shared ban confirmation state machine (the event-page wrapper, useBanPlayer, has
// its own suite covering abort races and 409 handling end to end).
import { act, renderHook, waitFor } from "@testing-library/react";
import { describe, expect, it, Mock, vi } from "vitest";
import { buildBanImpact, buildBanImpactGroup } from "@/test/fixtures";
import { useBanConfirmation } from "@/app/_hooks/useBanConfirmation";

interface Target {
  name: string;
}

function setup(overrides: { fetchImpact?: Mock; applyBan?: Mock; onBanned?: Mock } = {}) {
  const options = {
    fetchImpact: overrides.fetchImpact ?? vi.fn().mockResolvedValue(buildBanImpact({ groups: [buildBanImpactGroup()] })),
    applyBan: overrides.applyBan ?? vi.fn().mockResolvedValue(undefined),
    onBanned: overrides.onBanned ?? vi.fn(),
    setWorking: vi.fn(),
  };
  const view = renderHook(() => useBanConfirmation<Target>(options));
  return { ...view, options };
}

describe("useBanConfirmation", () => {
  it("open sets the target and previews it with an abort signal", async () => {
    const { result, options } = setup();

    act(() => result.current.open({ name: "ash" }));

    expect(result.current.target).toEqual({ name: "ash" });
    expect(result.current.impactLoading).toBe(true);
    await waitFor(() => expect(result.current.impact).not.toBeNull());
    expect(options.fetchImpact).toHaveBeenCalledWith({ name: "ash" }, expect.any(AbortSignal));
    expect(result.current.impactLoading).toBe(false);
  });

  it("confirm applies the ban to the target, closes, then calls onBanned with it", async () => {
    const order: string[] = [];
    const { result, options } = setup({
      applyBan: vi.fn(async () => {
        order.push("apply");
      }),
      onBanned: vi.fn(() => {
        order.push("banned");
      }),
    });
    act(() => result.current.open({ name: "ash" }));
    await waitFor(() => expect(result.current.impact).not.toBeNull());

    await act(async () => {
      await result.current.confirm();
    });

    expect(options.applyBan).toHaveBeenCalledWith({ name: "ash" });
    expect(options.onBanned).toHaveBeenCalledWith({ name: "ash" });
    expect(order).toEqual(["apply", "banned"]);
    expect(result.current.target).toBeNull();
    expect(options.setWorking.mock.calls).toEqual([[true], [false]]);
  });

  it("uses the latest callbacks after a re-render", async () => {
    const first = vi.fn().mockResolvedValue(undefined);
    const second = vi.fn().mockResolvedValue(undefined);
    let applyBan = first;
    const { result, rerender } = renderHook(() =>
      useBanConfirmation<Target>({
        fetchImpact: () => Promise.resolve(buildBanImpact()),
        applyBan,
        onBanned: () => {},
        setWorking: () => {},
      }),
    );
    act(() => result.current.open({ name: "ash" }));
    applyBan = second;
    rerender();

    await act(async () => {
      await result.current.confirm();
    });

    expect(first).not.toHaveBeenCalled();
    expect(second).toHaveBeenCalledWith({ name: "ash" });
  });

  it("confirm is a no-op without a target", async () => {
    const { result, options } = setup();
    await act(async () => {
      await result.current.confirm();
    });
    expect(options.applyBan).not.toHaveBeenCalled();
    expect(options.setWorking).not.toHaveBeenCalled();
  });

  it("aborts an in-flight preview on unmount", () => {
    let signal: AbortSignal | undefined;
    const { result, unmount } = setup({
      fetchImpact: vi.fn((_target: Target, s: AbortSignal) => {
        signal = s;
        return new Promise<never>(() => {});
      }),
    });
    act(() => result.current.open({ name: "ash" }));

    unmount();

    expect(signal?.aborted).toBe(true);
  });
});
