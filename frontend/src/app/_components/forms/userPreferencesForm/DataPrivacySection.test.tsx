// Tests for the settings "Data and Privacy" section: ban list (loading, empty, errors, paging)
// and banning by Discord username through the shared ban sheet.
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { axe } from "@/test/axe";
import { TEST_API_URL } from "@/test/constants";
import { buildBanImpact, buildBanImpactGroup, buildHostBan, buildHostBansPage, buildUser } from "@/test/fixtures";
import { server } from "@/test/msw/server";
import { renderWithProviders, screen, userEvent, waitFor, within } from "@/test/render";
import { DataPrivacySection } from "./DataPrivacySection";

const BANS_URL = `${TEST_API_URL}/users/me/bans`;
const IMPACT_URL = `${TEST_API_URL}/users/me/bans/impact`;

function renderSection(auth: { isAuthenticated?: boolean; isLoading?: boolean } = {}) {
  return renderWithProviders(<DataPrivacySection />, {
    user: buildUser({ id: "host-1" }),
    isAuthenticated: auth.isAuthenticated ?? true,
    isLoading: auth.isLoading ?? false,
  });
}

const usernameInput = () => screen.getByRole("textbox", { name: "Discord username" });
const submitButton = () => screen.getByRole("button", { name: "Ban" });
const sheetBanButton = () => within(screen.getByRole("dialog")).getByRole("button", { name: "Ban Player" });

/** Types a username and submits the form, opening the ban sheet. */
async function submitUsername(user: ReturnType<typeof userEvent.setup>, name: string) {
  await user.type(usernameInput(), name);
  await user.click(submitButton());
}

describe("DataPrivacySection", () => {
  describe("explanation", () => {
    it("titles the section and explains what a ban does and that the full username is needed", async () => {
      renderSection();
      expect(screen.getByRole("region", { name: "Data and Privacy" })).toBeInTheDocument();
      expect(screen.getByRole("heading", { name: "Banned players" })).toBeInTheDocument();
      expect(
        screen.getByText(
          "Banned players can't register for any events you host, and banning someone removes them from your upcoming events.",
        ),
      ).toBeInTheDocument();
      expect(usernameInput()).toHaveAccessibleDescription(
        "Enter the player's full Discord username, not their display name, or no one will be banned.",
      );
      await screen.findByText("You haven't banned anyone.");
    });
  });

  describe("ban list", () => {
    it("does not load the list until auth has resolved", async () => {
      let calls = 0;
      server.use(
        http.get(BANS_URL, () => {
          calls += 1;
          return HttpResponse.json(buildHostBansPage());
        }),
      );
      renderSection({ isLoading: true });
      renderSection({ isAuthenticated: false });
      await new Promise((resolve) => setTimeout(resolve, 20));
      expect(calls).toBe(0);
    });

    it("shows a loading status, then the empty state", async () => {
      renderSection();
      expect(screen.getByText("Loading banned players…")).toHaveAttribute("role", "status");
      expect(await screen.findByText("You haven't banned anyone.")).toBeInTheDocument();
    });

    it("lists banned players by display and Discord name, with deleted accounts labelled", async () => {
      server.use(
        http.get(BANS_URL, () =>
          HttpResponse.json(
            buildHostBansPage({
              bans: [
                buildHostBan({ display_name: "Ash", discord_name: "ash", created_at: "2026-11-01T12:00:00Z" }),
                buildHostBan({ display_name: null, discord_name: "misty" }),
                buildHostBan({ user_id: null, display_name: null, discord_name: null }),
              ],
            }),
          ),
        ),
      );
      renderSection();

      const list = await screen.findByRole("list", { name: "Banned players" });
      const items = within(list).getAllByRole("listitem");
      expect(items).toHaveLength(3);
      expect(items[0]).toHaveTextContent("Ash @ash");
      expect(items[0]).toHaveTextContent("Banned Nov 1, 2026");
      expect(within(items[0]).getByText("Nov 1, 2026")).toHaveAttribute("datetime", "2026-11-01T12:00:00Z");
      expect(items[1]).toHaveTextContent("@misty");
      expect(items[2]).toHaveTextContent("Deleted account");
      expect(screen.queryByRole("button", { name: "Show more" })).not.toBeInTheDocument();
    });

    it("does not show banned players' avatars", async () => {
      server.use(http.get(BANS_URL, () => HttpResponse.json(buildHostBansPage({ bans: [buildHostBan({ display_name: "Ash" })] }))));
      renderSection();

      const list = await screen.findByRole("list", { name: "Banned players" });
      // Decorative avatars had alt="" (role "presentation"), so check both roles.
      expect(within(list).queryAllByRole("img")).toHaveLength(0);
      expect(within(list).queryAllByRole("presentation")).toHaveLength(0);
    });

    it("shows an alert when the list fails to load", async () => {
      server.use(http.get(BANS_URL, () => new HttpResponse(null, { status: 500 })));
      renderSection();
      expect(await screen.findByRole("alert")).toHaveTextContent(
        "Could not load your banned players. Refresh the page to try again.",
      );
    });

    it("loads further pages with the opaque cursor and appends them", async () => {
      const cursors: (string | null)[] = [];
      server.use(
        http.get(BANS_URL, ({ request }) => {
          const cursor = new URL(request.url).searchParams.get("cursor");
          cursors.push(cursor);
          if (!cursor) {
            return HttpResponse.json(
              buildHostBansPage({ bans: [buildHostBan({ discord_name: "first" })], has_more: true, next_cursor: "page-2" }),
            );
          }
          return HttpResponse.json(buildHostBansPage({ bans: [buildHostBan({ discord_name: "second" })] }));
        }),
      );
      const user = userEvent.setup();
      renderSection();

      await user.click(await screen.findByRole("button", { name: "Show more" }));

      await waitFor(() => expect(screen.getAllByRole("listitem")).toHaveLength(2));
      expect(screen.getAllByRole("listitem")[1]).toHaveTextContent("@second");
      expect(cursors).toEqual([null, "page-2"]);
      expect(screen.queryByRole("button", { name: "Show more" })).not.toBeInTheDocument();
    });

    it("keeps the loaded page and shows an alert when loading more fails", async () => {
      server.use(
        http.get(BANS_URL, ({ request }) => {
          if (new URL(request.url).searchParams.get("cursor")) return new HttpResponse(null, { status: 500 });
          return HttpResponse.json(buildHostBansPage({ bans: [buildHostBan()], has_more: true, next_cursor: "page-2" }));
        }),
      );
      const user = userEvent.setup();
      renderSection();

      await user.click(await screen.findByRole("button", { name: "Show more" }));

      expect(await screen.findByRole("alert")).toHaveTextContent("Could not load more banned players. Please try again.");
      expect(screen.getAllByRole("listitem")).toHaveLength(1);
      expect(screen.getByRole("button", { name: "Show more" })).toBeEnabled();
    });
  });

  describe("banning by Discord username", () => {
    it("rejects a blank username inline without calling the API", async () => {
      let impactCalls = 0;
      server.use(
        http.get(IMPACT_URL, () => {
          impactCalls += 1;
          return HttpResponse.json(buildBanImpact());
        }),
      );
      const user = userEvent.setup();
      renderSection();

      await submitUsername(user, "   ");

      expect(screen.getByText("Enter a Discord username.")).toBeInTheDocument();
      expect(usernameInput()).toHaveAttribute("aria-invalid", "true");
      expect(usernameInput()).toHaveAccessibleDescription(
        "Enter the player's full Discord username, not their display name, or no one will be banned. Enter a Discord username.",
      );
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      expect(impactCalls).toBe(0);

      await user.type(usernameInput(), "a");
      expect(screen.queryByText("Enter a Discord username.")).not.toBeInTheDocument();
      expect(usernameInput()).not.toHaveAttribute("aria-invalid");
    });

    it("previews the trimmed username in the ban sheet", async () => {
      let requested: string | null = null;
      server.use(
        http.get(IMPACT_URL, ({ request }) => {
          requested = new URL(request.url).searchParams.get("discord_name");
          return HttpResponse.json(buildBanImpact({ groups: [buildBanImpactGroup({ name: "Friday Customs" })] }));
        }),
      );
      const user = userEvent.setup();
      renderSection();

      await submitUsername(user, "  ash  ");

      expect(screen.getByRole("dialog", { name: "Ban ash" })).toBeInTheDocument();
      expect(await screen.findByText("Friday Customs (1 game)")).toBeInTheDocument();
      expect(requested).toBe("ash");
      expect(sheetBanButton()).toBeEnabled();
    });

    it("bans on confirm, closes the sheet, clears the input, announces it and reloads the list", async () => {
      let body: unknown;
      let banned = false;
      server.use(
        http.get(BANS_URL, () =>
          HttpResponse.json(buildHostBansPage({ bans: banned ? [buildHostBan({ display_name: null, discord_name: "ash" })] : [] })),
        ),
        http.post(BANS_URL, async ({ request }) => {
          body = await request.json();
          banned = true;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      const user = userEvent.setup();
      renderSection();
      await screen.findByText("You haven't banned anyone.");

      await submitUsername(user, "ash");
      await waitFor(() => expect(sheetBanButton()).toBeEnabled());
      await user.click(sheetBanButton());

      await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
      expect(body).toEqual({ discord_name: "ash" });
      expect(usernameInput()).toHaveValue("");
      expect(screen.getByText("ash has been banned.")).toHaveAttribute("role", "status");
      expect(await screen.findByRole("list", { name: "Banned players" })).toHaveTextContent("@ash");
    });

    it("shows the not-found message in the sheet and blocks the ban when no username matches", async () => {
      server.use(
        http.get(IMPACT_URL, () =>
          HttpResponse.json({ status: "error", message: "No player found with that Discord username" }, { status: 404 }),
        ),
      );
      const user = userEvent.setup();
      renderSection();

      await submitUsername(user, "Ash");

      expect(await screen.findByRole("alert")).toHaveTextContent("No player found with that Discord username");
      expect(screen.queryByText(/will be removed from your upcoming events/)).not.toBeInTheDocument();
      expect(sheetBanButton()).toBeDisabled();
    });

    it("shows the self-ban error from the shared rules", async () => {
      server.use(
        http.get(IMPACT_URL, () => HttpResponse.json({ status: "error", message: "You can't ban yourself" }, { status: 400 })),
      );
      const user = userEvent.setup();
      renderSection();

      await submitUsername(user, "me");

      expect(await screen.findByRole("alert")).toHaveTextContent("You can't ban yourself");
      expect(sheetBanButton()).toBeDisabled();
    });

    it("warns when teams will be deleted, as on the event page", async () => {
      server.use(
        http.get(IMPACT_URL, () =>
          HttpResponse.json(buildBanImpact({ groups: [buildBanImpactGroup({ name: "Saturday Scrims", teams_will_be_deleted: true })] })),
        ),
      );
      const user = userEvent.setup();
      renderSection();

      await submitUsername(user, "ash");

      expect(await screen.findByText("Teams will be deleted")).toBeInTheDocument();
      expect(screen.getByText(/ash is on a team in Saturday Scrims/)).toBeInTheDocument();
      expect(sheetBanButton()).toBeEnabled();
    });

    it("blocks the ban while the player is on a team in a series that's underway", async () => {
      let posts = 0;
      server.use(
        http.get(IMPACT_URL, () =>
          HttpResponse.json(
            buildBanImpact({ groups: [buildBanImpactGroup({ blocked_by_team: true, blocking_game_numbers: [2] })] }),
          ),
        ),
        http.post(BANS_URL, () => {
          posts += 1;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      const user = userEvent.setup();
      renderSection();

      await submitUsername(user, "ash");

      expect(await screen.findByText("Can't ban yet")).toBeInTheDocument();
      expect(sheetBanButton()).toBeDisabled();
      await user.click(sheetBanButton());
      expect(posts).toBe(0);
    });

    it("keeps the sheet open with the error and refreshes the preview on a 409", async () => {
      let impactCalls = 0;
      server.use(
        http.get(IMPACT_URL, () => {
          impactCalls += 1;
          return HttpResponse.json(
            impactCalls === 1
              ? buildBanImpact()
              : buildBanImpact({ groups: [buildBanImpactGroup({ blocked_by_team: true, blocking_game_numbers: [3] })] }),
          );
        }),
        http.post(BANS_URL, () =>
          HttpResponse.json({ status: "error", message: "Swap this player with a substitute before banning" }, { status: 409 }),
        ),
      );
      const user = userEvent.setup();
      renderSection();

      await submitUsername(user, "ash");
      await waitFor(() => expect(sheetBanButton()).toBeEnabled());
      await user.click(sheetBanButton());

      expect(await screen.findByText("Swap this player with a substitute before banning")).toBeInTheDocument();
      expect(await screen.findByText("Can't ban yet")).toBeInTheDocument();
      expect(screen.getByRole("dialog")).toBeInTheDocument();
      expect(usernameInput()).toHaveValue("ash");
      expect(screen.queryByText("ash has been banned.")).not.toBeInTheDocument();
    });

    it("cancel closes the sheet without banning and returns focus to the Ban button", async () => {
      let posts = 0;
      server.use(
        http.post(BANS_URL, () => {
          posts += 1;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      const user = userEvent.setup();
      renderSection();

      await submitUsername(user, "ash");
      await user.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Cancel" }));

      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      expect(posts).toBe(0);
      expect(submitButton()).toHaveFocus();
      expect(usernameInput()).toHaveValue("ash");
    });
  });

  describe("unbanning", () => {
    const UNBAN_URL = `${BANS_URL}/:banId`;

    function stubTwoBans() {
      server.use(
        http.get(BANS_URL, () =>
          HttpResponse.json(
            buildHostBansPage({
              bans: [
                buildHostBan({ id: "ban-ash", display_name: "Ash", discord_name: "ash" }),
                buildHostBan({ id: "ban-gone", user_id: null, display_name: null, discord_name: null }),
              ],
            }),
          ),
        ),
      );
    }

    it("labels each Unban button with the player's name", async () => {
      stubTwoBans();
      renderSection();
      expect(await screen.findByRole("button", { name: "Unban Ash @ash" })).toBeInTheDocument();
      expect(screen.getByRole("button", { name: "Unban Deleted account" })).toBeInTheDocument();
    });

    it("confirms, removes the player from the list, announces it and moves focus to the list heading", async () => {
      let deletedId: string | undefined;
      stubTwoBans();
      server.use(
        http.delete(UNBAN_URL, ({ params }) => {
          deletedId = params.banId as string;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      const user = userEvent.setup();
      renderSection();

      await user.click(await screen.findByRole("button", { name: "Unban Ash @ash" }));
      expect(screen.getByRole("dialog", { name: "Unban Ash @ash" })).toBeInTheDocument();
      await user.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Unban" }));

      await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
      expect(deletedId).toBe("ban-ash");
      const items = screen.getAllByRole("listitem");
      expect(items).toHaveLength(1);
      expect(items[0]).toHaveTextContent("Deleted account");
      expect(screen.getByText("Ash @ash has been unbanned.")).toHaveAttribute("role", "status");
      expect(screen.getByRole("heading", { name: "Banned players" })).toHaveFocus();
    });

    it("shows the empty state after unbanning the last player", async () => {
      server.use(
        http.get(BANS_URL, () => HttpResponse.json(buildHostBansPage({ bans: [buildHostBan({ display_name: null, discord_name: "ash" })] }))),
      );
      const user = userEvent.setup();
      renderSection();

      await user.click(await screen.findByRole("button", { name: "Unban @ash" }));
      await user.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Unban" }));

      expect(await screen.findByText("You haven't banned anyone.")).toBeInTheDocument();
    });

    it("keeps the sheet open with the API error and leaves the list unchanged on failure", async () => {
      stubTwoBans();
      server.use(
        http.delete(UNBAN_URL, () => HttpResponse.json({ status: "error", message: "Ban not found" }, { status: 404 })),
      );
      const user = userEvent.setup();
      renderSection();

      await user.click(await screen.findByRole("button", { name: "Unban Ash @ash" }));
      await user.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Unban" }));

      expect(await within(screen.getByRole("dialog")).findByRole("alert")).toHaveTextContent("Ban not found");
      expect(screen.getAllByRole("listitem")).toHaveLength(2);
      expect(screen.queryByText(/has been unbanned/)).not.toBeInTheDocument();
    });

    it("falls back to a generic error when the API gives no message", async () => {
      stubTwoBans();
      server.use(http.delete(UNBAN_URL, () => new HttpResponse(null, { status: 500 })));
      const user = userEvent.setup();
      renderSection();

      await user.click(await screen.findByRole("button", { name: "Unban Ash @ash" }));
      await user.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Unban" }));

      expect(await within(screen.getByRole("dialog")).findByRole("alert")).toHaveTextContent(
        "Could not unban this player. Please try again.",
      );
    });

    it("cancel keeps the ban and returns focus to its Unban button", async () => {
      let deletes = 0;
      stubTwoBans();
      server.use(
        http.delete(UNBAN_URL, () => {
          deletes += 1;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      const user = userEvent.setup();
      renderSection();

      await user.click(await screen.findByRole("button", { name: "Unban Ash @ash" }));
      await user.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Cancel" }));

      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      expect(deletes).toBe(0);
      expect(screen.getAllByRole("listitem")).toHaveLength(2);
      expect(screen.getByRole("button", { name: "Unban Ash @ash" })).toHaveFocus();
    });
  });

  describe("accessibility", () => {
    it("has no violations with an empty list", async () => {
      const { container } = renderSection();
      await screen.findByText("You haven't banned anyone.");
      expect(await axe(container)).toHaveNoViolations();
    });

    it("has no violations with banned players and more to load", async () => {
      server.use(
        http.get(BANS_URL, () =>
          HttpResponse.json(
            buildHostBansPage({
              bans: [buildHostBan(), buildHostBan({ user_id: null, display_name: null, discord_name: null })],
              has_more: true,
              next_cursor: "x",
            }),
          ),
        ),
      );
      const { container } = renderSection();
      await screen.findByRole("list", { name: "Banned players" });
      expect(await axe(container)).toHaveNoViolations();
    });

    it("has no violations with an input error and a list error", async () => {
      server.use(http.get(BANS_URL, () => new HttpResponse(null, { status: 500 })));
      const user = userEvent.setup();
      const { container } = renderSection();
      await screen.findByRole("alert");
      await user.click(submitButton());
      expect(await axe(container)).toHaveNoViolations();
    });
  });
});
