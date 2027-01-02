// Tests for the host-ban client calls in the events service (request shape, abort, errors).
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { banPlayer, fetchBanImpact } from "@/app/_services/events";
import { isCanceledError } from "@/app/_lib/http";
import { TEST_API_URL } from "@/test/constants";
import { buildBanImpact, buildBanImpactGroup } from "@/test/fixtures";
import { server } from "@/test/msw/server";

describe("fetchBanImpact", () => {
  it("GETs the impact for the group and player and returns the parsed body", async () => {
    const impact = buildBanImpact({ groups: [buildBanImpactGroup({ teams_will_be_deleted: true })] });
    let requestedPath = "";
    server.use(
      http.get(`${TEST_API_URL}/events/:groupId/bans/:userId/impact`, ({ request }) => {
        requestedPath = new URL(request.url).pathname;
        return HttpResponse.json(impact);
      }),
    );

    await expect(fetchBanImpact("group-1", "user-9")).resolves.toEqual(impact);
    expect(requestedPath).toBe("/api/events/group-1/bans/user-9/impact");
  });

  it("forwards the abort signal so callers can cancel", async () => {
    server.use(
      http.get(`${TEST_API_URL}/events/:groupId/bans/:userId/impact`, async () => {
        await new Promise((resolve) => setTimeout(resolve, 50));
        return HttpResponse.json(buildBanImpact());
      }),
    );
    const ac = new AbortController();
    const request = fetchBanImpact("group-1", "user-9", ac.signal);
    ac.abort();

    const err = await request.catch((e: unknown) => e);
    expect(isCanceledError(err)).toBe(true);
  });

  it.each([403, 500])("rejects with the API error on %i", async (status) => {
    server.use(
      http.get(`${TEST_API_URL}/events/:groupId/bans/:userId/impact`, () =>
        HttpResponse.json({ status: "error", message: "nope" }, { status }),
      ),
    );
    await expect(fetchBanImpact("group-1", "user-9")).rejects.toMatchObject({ response: { status } });
  });
});

describe("banPlayer", () => {
  it("POSTs the player's user_id to the group's bans endpoint", async () => {
    let requestedPath = "";
    let body: unknown;
    server.use(
      http.post(`${TEST_API_URL}/events/:groupId/bans`, async ({ request }) => {
        requestedPath = new URL(request.url).pathname;
        body = await request.json();
        return new HttpResponse(null, { status: 204 });
      }),
    );

    await expect(banPlayer("group-1", "user-9")).resolves.toBeUndefined();
    expect(requestedPath).toBe("/api/events/group-1/bans");
    expect(body).toEqual({ user_id: "user-9" });
  });

  it.each([409, 500])("rejects with the API error on %i", async (status) => {
    server.use(
      http.post(`${TEST_API_URL}/events/:groupId/bans`, () =>
        HttpResponse.json({ status: "error", message: "blocked" }, { status }),
      ),
    );
    await expect(banPlayer("group-1", "user-9")).rejects.toMatchObject({
      response: { status, data: { message: "blocked" } },
    });
  });
});
