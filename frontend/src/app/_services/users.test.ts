// Tests for the ban-list and ban-by-Discord-username client calls in the users service.
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { banByDiscordName, fetchBanImpactByDiscordName, fetchMyBans, unbanPlayer } from "@/app/_services/users";
import { isCanceledError } from "@/app/_lib/http";
import { TEST_API_URL } from "@/test/constants";
import { buildBanImpact, buildBanImpactGroup, buildHostBan, buildHostBansPage } from "@/test/fixtures";
import { server } from "@/test/msw/server";

describe("fetchMyBans", () => {
  it("GETs the first page without a cursor and returns the parsed body", async () => {
    const page = buildHostBansPage({ bans: [buildHostBan()], has_more: true, next_cursor: "abc" });
    let search = "x";
    server.use(
      http.get(`${TEST_API_URL}/users/me/bans`, ({ request }) => {
        search = new URL(request.url).search;
        return HttpResponse.json(page);
      }),
    );

    await expect(fetchMyBans()).resolves.toEqual(page);
    expect(search).toBe("");
  });

  it("passes the cursor through as a query param", async () => {
    let cursor: string | null = null;
    server.use(
      http.get(`${TEST_API_URL}/users/me/bans`, ({ request }) => {
        cursor = new URL(request.url).searchParams.get("cursor");
        return HttpResponse.json(buildHostBansPage());
      }),
    );

    await fetchMyBans("opaque==");
    expect(cursor).toBe("opaque==");
  });

  it("forwards the abort signal", async () => {
    server.use(
      http.get(`${TEST_API_URL}/users/me/bans`, async () => {
        await new Promise((resolve) => setTimeout(resolve, 50));
        return HttpResponse.json(buildHostBansPage());
      }),
    );
    const ac = new AbortController();
    const request = fetchMyBans(undefined, ac.signal);
    ac.abort();

    expect(isCanceledError(await request.catch((e: unknown) => e))).toBe(true);
  });

  it.each([400, 500])("rejects with the API error on %i", async (status) => {
    server.use(
      http.get(`${TEST_API_URL}/users/me/bans`, () => HttpResponse.json({ status: "error", message: "nope" }, { status })),
    );
    await expect(fetchMyBans()).rejects.toMatchObject({ response: { status } });
  });
});

describe("fetchBanImpactByDiscordName", () => {
  it("GETs the impact for the exact username and returns the parsed body", async () => {
    const impact = buildBanImpact({ groups: [buildBanImpactGroup({ teams_will_be_deleted: true })] });
    let name: string | null = null;
    server.use(
      http.get(`${TEST_API_URL}/users/me/bans/impact`, ({ request }) => {
        name = new URL(request.url).searchParams.get("discord_name");
        return HttpResponse.json(impact);
      }),
    );

    await expect(fetchBanImpactByDiscordName("Ash.Ketchum_1")).resolves.toEqual(impact);
    expect(name).toBe("Ash.Ketchum_1");
  });

  it("forwards the abort signal", async () => {
    server.use(
      http.get(`${TEST_API_URL}/users/me/bans/impact`, async () => {
        await new Promise((resolve) => setTimeout(resolve, 50));
        return HttpResponse.json(buildBanImpact());
      }),
    );
    const ac = new AbortController();
    const request = fetchBanImpactByDiscordName("ash", ac.signal);
    ac.abort();

    expect(isCanceledError(await request.catch((e: unknown) => e))).toBe(true);
  });

  it.each([400, 404, 500])("rejects with the API error on %i", async (status) => {
    server.use(
      http.get(`${TEST_API_URL}/users/me/bans/impact`, () =>
        HttpResponse.json({ status: "error", message: "nope" }, { status }),
      ),
    );
    await expect(fetchBanImpactByDiscordName("ash")).rejects.toMatchObject({ response: { status } });
  });
});

describe("banByDiscordName", () => {
  it("POSTs the username to the current user's bans", async () => {
    let body: unknown;
    server.use(
      http.post(`${TEST_API_URL}/users/me/bans`, async ({ request }) => {
        body = await request.json();
        return new HttpResponse(null, { status: 204 });
      }),
    );

    await expect(banByDiscordName("ash")).resolves.toBeUndefined();
    expect(body).toEqual({ discord_name: "ash" });
  });

  it.each([400, 404, 409, 500])("rejects with the API error on %i", async (status) => {
    server.use(
      http.post(`${TEST_API_URL}/users/me/bans`, () => HttpResponse.json({ status: "error", message: "blocked" }, { status })),
    );
    await expect(banByDiscordName("ash")).rejects.toMatchObject({ response: { status, data: { message: "blocked" } } });
  });
});

describe("unbanPlayer", () => {
  it("DELETEs the ban by id", async () => {
    let path = "";
    server.use(
      http.delete(`${TEST_API_URL}/users/me/bans/:banId`, ({ request }) => {
        path = new URL(request.url).pathname;
        return new HttpResponse(null, { status: 204 });
      }),
    );

    await expect(unbanPlayer("ban-7")).resolves.toBeUndefined();
    expect(path).toBe("/api/users/me/bans/ban-7");
  });

  it.each([404, 500])("rejects with the API error on %i", async (status) => {
    server.use(
      http.delete(`${TEST_API_URL}/users/me/bans/:banId`, () =>
        HttpResponse.json({ status: "error", message: "Ban not found" }, { status }),
      ),
    );
    await expect(unbanPlayer("ban-7")).rejects.toMatchObject({ response: { status } });
  });
});
