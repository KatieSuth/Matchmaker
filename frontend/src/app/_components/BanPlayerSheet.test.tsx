// Tests for the ban confirmation sheet: impact list, team-deletion warning, blocked state, and a11y.
import { describe, expect, it, vi } from "vitest";
import { axe } from "@/test/axe";
import { buildBanImpact, buildBanImpactGroup } from "@/test/fixtures";
import { render, screen, userEvent } from "@/test/render";
import { BanImpact } from "@/app/_types/types";
import { BanPlayerSheet } from "./BanPlayerSheet";


function renderSheet(overrides: Partial<Parameters<typeof BanPlayerSheet>[0]> = {}) {
  const props = {
    isOpen: true,
    onClose: vi.fn(),
    playerName: "Ash" as string | null,
    impact: buildBanImpact() as BanImpact | null,
    impactLoading: false,
    impactError: null as string | null,
    confirmError: null as string | null,
    working: false,
    onConfirm: vi.fn(),
    ...overrides,
  };
  const view = render(<BanPlayerSheet {...props} />);
  return { ...view, props };
}

const banButton = () => screen.getByRole("button", { name: "Ban Player" });

describe("BanPlayerSheet", () => {
  it("explains the ban and titles the sheet with the player's name", () => {
    renderSheet();
    expect(screen.getByRole("dialog", { name: "Ban Ash" })).toBeInTheDocument();
    expect(
      screen.getByText("Ash will be removed from your upcoming events and won't be able to register for any events you run."),
    ).toBeInTheDocument();
  });

  it("shows a status message and disables the ban while the preview loads", () => {
    renderSheet({ impact: null, impactLoading: true });
    expect(screen.getByRole("status")).toHaveTextContent("Checking upcoming events…");
    expect(banButton()).toBeDisabled();
  });

  it("shows the preview error as an alert, drops the ban explanation and keeps the ban disabled", () => {
    renderSheet({ impact: null, impactError: "Player not found" });
    expect(screen.getByRole("alert")).toHaveTextContent("Player not found");
    expect(screen.queryByText(/will be removed from your upcoming events/)).not.toBeInTheDocument();
    expect(banButton()).toBeDisabled();
  });

  it("says when the player has no upcoming registrations, and allows the ban", () => {
    renderSheet({ impact: buildBanImpact({ groups: [] }) });
    expect(screen.getByText("Ash isn't registered for any of your upcoming events.")).toBeInTheDocument();
    expect(screen.getByText("Games that have already started won't change.")).toBeInTheDocument();
    expect(banButton()).toBeEnabled();
  });

  it("lists the series the player will be removed from with no warning for unplaced or sub registrations", () => {
    renderSheet({
      impact: buildBanImpact({
        groups: [
          buildBanImpactGroup({ name: "Friday Customs", registration_count: 2 }),
          buildBanImpactGroup({ name: "", registration_count: 1 }),
          buildBanImpactGroup({ is_current_group: true, registration_count: 1 }),
        ],
      }),
    });
    const items = screen.getAllByRole("listitem").map((item) => item.textContent);
    expect(items).toEqual(["Friday Customs (2 games)", "an unnamed event (1 game)", "This event (1 game)"]);
    expect(screen.queryByText("Teams will be deleted")).not.toBeInTheDocument();
    expect(screen.queryByText("Can't ban yet")).not.toBeInTheDocument();
    expect(banButton()).toBeEnabled();
    expect(banButton()).not.toHaveAttribute("aria-describedby");
  });

  it("warns that this event's teams will be deleted and suggests a substitute or unplaced swap", () => {
    renderSheet({
      impact: buildBanImpact({ groups: [buildBanImpactGroup({ is_current_group: true, teams_will_be_deleted: true })] }),
    });
    expect(screen.getByText("Teams will be deleted")).toBeInTheDocument();
    expect(
      screen.getByText(
        "Ash is on a team in this event, so all teams for this event will be deleted and need to be remade. Any manual changes you've made to teams will be lost.",
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByText("To avoid this, swap Ash with a substitute or unplaced player before banning."),
    ).toBeInTheDocument();
    expect(banButton()).toBeEnabled();
  });

  it("names another series whose teams will be deleted", () => {
    renderSheet({
      impact: buildBanImpact({ groups: [buildBanImpactGroup({ name: "Saturday Scrims", teams_will_be_deleted: true })] }),
    });
    expect(
      screen.getByText(
        "Ash is on a team in Saturday Scrims, so all teams for that event will be deleted and need to be remade. Any manual changes you've made to teams will be lost.",
      ),
    ).toBeInTheDocument();
  });

  it("blocks the ban when the player is on a team in a series that's underway, recommending substitutes only", () => {
    renderSheet({
      impact: buildBanImpact({
        groups: [
          buildBanImpactGroup({ is_current_group: true, blocked_by_team: true, blocking_game_numbers: [2] }),
          buildBanImpactGroup({ name: "Weekend Cup", blocked_by_team: true, blocking_game_numbers: [2, 3, 4] }),
        ],
      }),
    });
    expect(screen.getByText("Can't ban yet")).toBeInTheDocument();
    const thisEvent = screen.getByText(/is on a team in Game 2 of this event/);
    expect(thisEvent).toHaveTextContent(
      "Ash is on a team in Game 2 of this event, which is already underway. Swap them with a substitute first, then ban.",
    );
    expect(screen.getByText(/Games 2, 3 and 4 of Weekend Cup/)).toBeInTheDocument();
    const notice = screen.getByText("Can't ban yet").parentElement as HTMLElement;
    expect(notice).not.toHaveTextContent(/unplaced/i);
    expect(banButton()).toBeDisabled();
  });

  it("shows both notices for a mix of series and points the ban button at them", () => {
    renderSheet({
      impact: buildBanImpact({
        groups: [
          buildBanImpactGroup({ name: "Unplaced Series" }),
          buildBanImpactGroup({ name: "Team Series", teams_will_be_deleted: true }),
          buildBanImpactGroup({ name: "Live Series", blocked_by_team: true, blocking_game_numbers: [3] }),
        ],
      }),
    });
    expect(screen.getAllByRole("listitem")).toHaveLength(3);
    const blockedNotice = screen.getByText("Can't ban yet").closest("[id]") as HTMLElement;
    const teamsNotice = screen.getByText("Teams will be deleted").closest("[id]") as HTMLElement;
    expect(banButton()).toHaveAttribute("aria-describedby", `${blockedNotice.id} ${teamsNotice.id}`);
    expect(banButton()).toBeDisabled();
  });

  it("describes the ban button with the teams warning when only that applies", () => {
    renderSheet({ impact: buildBanImpact({ groups: [buildBanImpactGroup({ teams_will_be_deleted: true })] }) });
    const teamsNotice = screen.getByText("Teams will be deleted").closest("[id]") as HTMLElement;
    expect(banButton()).toHaveAttribute("aria-describedby", teamsNotice.id);
  });

  it("shows the working label and disables the ban while banning", () => {
    renderSheet({ working: true });
    expect(screen.getByRole("button", { name: "Banning…" })).toBeDisabled();
  });

  it("shows a confirm error as an alert", () => {
    renderSheet({ confirmError: "Swap this player with a substitute before banning" });
    expect(screen.getByRole("alert")).toHaveTextContent("Swap this player with a substitute before banning");
  });

  it("calls onClose from Cancel and onConfirm from Ban Player", async () => {
    const user = userEvent.setup();
    const { props } = renderSheet();

    await user.click(banButton());
    expect(props.onConfirm).toHaveBeenCalledTimes(1);

    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(props.onClose).toHaveBeenCalledTimes(1);
  });

  it("focuses Cancel first, not the destructive button", () => {
    renderSheet();
    expect(screen.getByRole("button", { name: "Cancel" })).toHaveFocus();
  });

  it("falls back to a neutral name when no player is pending", () => {
    renderSheet({ playerName: null, impact: null });
    expect(screen.getByRole("dialog", { name: "Ban This player" })).toBeInTheDocument();
  });

  it.each<[string, Partial<Parameters<typeof BanPlayerSheet>[0]>]>([
    ["loading", { impact: null, impactLoading: true }],
    ["preview error", { impact: null, impactError: "Player not found" }],
    ["no upcoming registrations", { impact: buildBanImpact({ groups: [] }) }],
    ["unplaced only", { impact: buildBanImpact({ groups: [buildBanImpactGroup()] }) }],
    ["teams will be deleted", { impact: buildBanImpact({ groups: [buildBanImpactGroup({ is_current_group: true, teams_will_be_deleted: true })] }) }],
    ["blocked", { impact: buildBanImpact({ groups: [buildBanImpactGroup({ blocked_by_team: true, blocking_game_numbers: [2] })] }) }],
    ["working", { working: true }],
    ["confirm error", { confirmError: "Could not ban this player. Please try again." }],
  ])("has no accessibility violations: %s", async (_state, overrides) => {
    renderSheet(overrides);
    expect(await axe(document.body)).toHaveNoViolations();
  });
});
