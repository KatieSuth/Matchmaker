// Tests for the unban confirmation sheet: copy, error, working state, focus and a11y.
import { describe, expect, it, vi } from "vitest";
import { axe } from "@/test/axe";
import { render, screen, userEvent } from "@/test/render";
import { UnbanPlayerSheet } from "./UnbanPlayerSheet";

function renderSheet(overrides: Partial<Parameters<typeof UnbanPlayerSheet>[0]> = {}) {
  const props = {
    isOpen: true,
    onClose: vi.fn(),
    playerName: "Ash @ash" as string | null,
    error: null as string | null,
    working: false,
    onConfirm: vi.fn(),
    ...overrides,
  };
  render(<UnbanPlayerSheet {...props} />);
  return props;
}

describe("UnbanPlayerSheet", () => {
  it("explains that the player can register again but isn't restored to past removals", () => {
    renderSheet();
    expect(screen.getByRole("dialog", { name: "Unban Ash @ash" })).toBeInTheDocument();
    expect(
      screen.getByText(
        "Ash @ash will be able to register for your events again. They won't be added back to events they were removed from when you banned them.",
      ),
    ).toBeInTheDocument();
  });

  it("calls onConfirm and onClose from its buttons", async () => {
    const user = userEvent.setup();
    const { onConfirm, onClose } = renderSheet();
    await user.click(screen.getByRole("button", { name: "Unban" }));
    expect(onConfirm).toHaveBeenCalledTimes(1);
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("focuses Cancel first", () => {
    renderSheet();
    expect(screen.getByRole("button", { name: "Cancel" })).toHaveFocus();
  });

  it("shows the working label and disables the confirm button", () => {
    renderSheet({ working: true });
    expect(screen.getByRole("button", { name: "Unbanning…" })).toBeDisabled();
  });

  it("shows an error as an alert", () => {
    renderSheet({ error: "Ban not found" });
    expect(screen.getByRole("alert")).toHaveTextContent("Ban not found");
  });

  it("falls back to a neutral name", () => {
    renderSheet({ playerName: null });
    expect(screen.getByRole("dialog", { name: "Unban This player" })).toBeInTheDocument();
  });

  it.each([
    ["default", {}],
    ["error", { error: "Ban not found" }],
    ["working", { working: true }],
  ])("has no accessibility violations: %s", async (_state, overrides) => {
    renderSheet(overrides);
    expect(await axe(document.body)).toHaveNoViolations();
  });
});
