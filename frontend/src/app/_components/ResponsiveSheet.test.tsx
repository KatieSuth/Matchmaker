// Tests for the portaled modal "sheet" used for registration/event-edit flows.
import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { axe } from "@/test/axe";
import { render, screen, userEvent } from "@/test/render";
import { ResponsiveSheet } from "./ResponsiveSheet";

describe("ResponsiveSheet", () => {
  afterEach(() => {
    document.body.style.overflow = "";
  });

  it("renders nothing when closed", () => {
    render(
      <ResponsiveSheet isOpen={false} onClose={vi.fn()}>
        <p>Sheet content</p>
      </ResponsiveSheet>,
    );
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("renders the title and children when open", () => {
    render(
      <ResponsiveSheet isOpen={true} onClose={vi.fn()} title="Edit Event">
        <p>Sheet content</p>
      </ResponsiveSheet>,
    );
    expect(screen.getByRole("dialog", { name: "Edit Event" })).toBeInTheDocument();
    expect(screen.getByText("Sheet content")).toBeInTheDocument();
  });

  it("locks body scroll while open and restores it on close/unmount", () => {
    const { rerender, unmount } = render(
      <ResponsiveSheet isOpen={true} onClose={vi.fn()}>
        <p>Sheet content</p>
      </ResponsiveSheet>,
    );
    expect(document.body).toHaveStyle({ overflow: "hidden" });

    rerender(
      <ResponsiveSheet isOpen={false} onClose={vi.fn()}>
        <p>Sheet content</p>
      </ResponsiveSheet>,
    );
    expect(document.body).not.toHaveStyle({ overflow: "hidden" });

    rerender(
      <ResponsiveSheet isOpen={true} onClose={vi.fn()}>
        <p>Sheet content</p>
      </ResponsiveSheet>,
    );
    expect(document.body).toHaveStyle({ overflow: "hidden" });
    unmount();
    expect(document.body).not.toHaveStyle({ overflow: "hidden" });
  });

  it("calls onClose when the backdrop is clicked", async () => {
    const onClose = vi.fn();
    const user = userEvent.setup();
    render(
      <ResponsiveSheet isOpen={true} onClose={onClose}>
        <p>Sheet content</p>
      </ResponsiveSheet>,
    );

    await user.click(screen.getByRole("button", { name: "Close" }));

    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("calls onClose when the header close button is clicked", async () => {
    const onClose = vi.fn();
    const user = userEvent.setup();
    render(
      <ResponsiveSheet isOpen={true} onClose={onClose} title="Edit Event">
        <p>Sheet content</p>
      </ResponsiveSheet>,
    );

    await user.click(screen.getByRole("button", { name: "Close sheet" }));

    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("calls onClose on Escape", async () => {
    const onClose = vi.fn();
    const user = userEvent.setup();
    render(
      <ResponsiveSheet isOpen={true} onClose={onClose}>
        <p>Sheet content</p>
      </ResponsiveSheet>,
    );

    await user.keyboard("{Escape}");

    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("does not listen for Escape while closed", async () => {
    const onClose = vi.fn();
    const user = userEvent.setup();
    render(
      <ResponsiveSheet isOpen={false} onClose={onClose}>
        <p>Sheet content</p>
      </ResponsiveSheet>,
    );

    await user.keyboard("{Escape}");

    expect(onClose).not.toHaveBeenCalled();
  });

  it("has no accessibility violations when open", async () => {
    render(
      <ResponsiveSheet isOpen={true} onClose={vi.fn()} title="Edit Event">
        <p>Sheet content</p>
      </ResponsiveSheet>,
    );
    // The sheet portals to document.body, so axe needs to scan the whole document.
    expect(await axe(document.body)).toHaveNoViolations();
  });
  it("focuses the [data-autofocus] element when it opens", () => {
    render(
      <ResponsiveSheet isOpen={true} onClose={vi.fn()} title="Confirm">
        <button type="button">Danger</button>
        <button type="button" data-autofocus>
          Cancel
        </button>
      </ResponsiveSheet>,
    );
    expect(screen.getByRole("button", { name: "Cancel" })).toHaveFocus();
  });

  it("focuses the panel when nothing is marked for autofocus", () => {
    render(
      <ResponsiveSheet isOpen={true} onClose={vi.fn()} title="Info">
        <p>Read only</p>
      </ResponsiveSheet>,
    );
    const panel = screen.getByText("Read only").closest(".responsive-sheet-panel");
    expect(panel).toHaveFocus();
  });

  it("keeps Tab and Shift+Tab inside the sheet, skipping the pointer-only backdrop", async () => {
    const user = userEvent.setup();
    render(
      <>
        <button type="button">Outside</button>
        <ResponsiveSheet isOpen={true} onClose={vi.fn()} title="Trap">
          <button type="button" data-autofocus>
            First
          </button>
          <button type="button">Last</button>
        </ResponsiveSheet>
      </>,
    );
    const closeSheet = screen.getByRole("button", { name: "Close sheet" });
    const first = screen.getByRole("button", { name: "First" });
    const last = screen.getByRole("button", { name: "Last" });
    expect(screen.getByRole("button", { name: "Close" })).toHaveAttribute("tabindex", "-1");

    await user.tab();
    expect(last).toHaveFocus();
    await user.tab();
    expect(closeSheet).toHaveFocus();
    await user.tab({ shift: true });
    expect(last).toHaveFocus();
    await user.tab({ shift: true });
    expect(first).toHaveFocus();
    await user.tab({ shift: true });
    expect(closeSheet).toHaveFocus();
    expect(screen.getByRole("button", { name: "Outside" })).not.toHaveFocus();
  });

  it("returns focus to the element that opened it when it closes", async () => {
    const user = userEvent.setup();
    function Harness() {
      const [open, setOpen] = useState(false);
      return (
        <>
          <button type="button" onClick={() => setOpen(true)}>
            Open
          </button>
          <ResponsiveSheet isOpen={open} onClose={() => setOpen(false)} title="Sheet">
            <button type="button" data-autofocus>
              Inside
            </button>
          </ResponsiveSheet>
        </>
      );
    }
    render(<Harness />);
    const opener = screen.getByRole("button", { name: "Open" });

    await user.click(opener);
    expect(screen.getByRole("button", { name: "Inside" })).toHaveFocus();

    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(opener).toHaveFocus();
  });

  it("keeps focus where it is when the parent re-renders with a new onClose", () => {
    const { rerender } = render(
      <ResponsiveSheet isOpen={true} onClose={() => {}} title="Sheet">
        <button type="button">One</button>
        <button type="button" data-autofocus>
          Two
        </button>
      </ResponsiveSheet>,
    );
    screen.getByRole("button", { name: "One" }).focus();

    rerender(
      <ResponsiveSheet isOpen={true} onClose={() => {}} title="Sheet">
        <button type="button">One</button>
        <button type="button" data-autofocus>
          Two
        </button>
      </ResponsiveSheet>,
    );

    expect(screen.getByRole("button", { name: "One" })).toHaveFocus();
  });
});
