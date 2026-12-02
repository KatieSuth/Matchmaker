"use client";

import { KeyboardEvent as ReactKeyboardEvent, useEffect, useId, useRef, useState } from "react";

export interface EllipsisMenuOption {
  label: string;
  onSelect: () => void;
  /** `danger` is red text that tints on hover, for removal actions. */
  tone?: "default" | "danger";
  disabled?: boolean;
}

interface EllipsisMenuProps {
  options: EllipsisMenuOption[];
  ariaLabel?: string;
  className?: string;
}

const TONE_CLASSES: Record<NonNullable<EllipsisMenuOption["tone"]>, string> = {
  default: "text-[var(--color-text-soft)] hover:bg-white/[0.08] focus-visible:bg-white/[0.08]",
  danger:
    "text-[var(--color-text-danger)] hover:bg-[var(--color-text-danger)]/10 focus-visible:bg-[var(--color-text-danger)]/10",
};

// Reusable vertical-ellipsis dropdown for contextual actions. Follows the WAI-ARIA menu-button
// pattern: focus moves into the menu on open, Arrow keys/Home/End move between items, and Escape
// or selecting an item returns focus to the trigger.
export function EllipsisMenu({ options, ariaLabel = "More actions", className = "" }: EllipsisMenuProps) {
  const [open, setOpen] = useState(false);
  const containerRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const itemRefs = useRef<(HTMLButtonElement | null)[]>([]);
  const menuId = useId();
  const visibleOptions = options.filter((option) => !option.disabled);

  const closeAndFocusTrigger = () => {
    setOpen(false);
    triggerRef.current?.focus();
  };

  useEffect(() => {
    if (!open) return;
    itemRefs.current[0]?.focus();

    const handlePointerDown = (event: PointerEvent) => {
      if (!containerRef.current?.contains(event.target as Node)) {
        setOpen(false);
      }
    };
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      // Only reclaim focus when it was inside this menu, so Escape elsewhere doesn't steal it.
      const focusWasInside = containerRef.current?.contains(document.activeElement) ?? false;
      setOpen(false);
      if (focusWasInside) triggerRef.current?.focus();
    };
    window.addEventListener("pointerdown", handlePointerDown);
    window.addEventListener("keydown", handleKeyDown);
    return () => {
      window.removeEventListener("pointerdown", handlePointerDown);
      window.removeEventListener("keydown", handleKeyDown);
    };
  }, [open]);

  if (visibleOptions.length === 0) return null;

  // Moves focus between menu items with Arrow/Home/End (wrapping); Tab closes the menu.
  const handleMenuKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    const items = itemRefs.current.slice(0, visibleOptions.length).filter((item): item is HTMLButtonElement => !!item);
    const current = items.indexOf(document.activeElement as HTMLButtonElement);
    let next: number | null = null;
    switch (event.key) {
      case "ArrowDown":
        next = current < 0 ? 0 : (current + 1) % items.length;
        break;
      case "ArrowUp":
        next = current < 0 ? items.length - 1 : (current - 1 + items.length) % items.length;
        break;
      case "Home":
        next = 0;
        break;
      case "End":
        next = items.length - 1;
        break;
      case "Tab":
        setOpen(false);
        return;
      default:
        return;
    }
    event.preventDefault();
    items[next]?.focus();
  };

  return (
    <div ref={containerRef} className={["relative", className].join(" ").trim()}>
      <button
        ref={triggerRef}
        type="button"
        onClick={() => setOpen((prev) => !prev)}
        className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-white/10 bg-white/[0.03] text-[var(--color-text-muted)] hover:text-[var(--color-text-soft)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-text-soft)]"
        aria-label={ariaLabel}
        aria-expanded={open}
        aria-haspopup="menu"
        aria-controls={open ? menuId : undefined}
      >
        <svg width="12" height="12" viewBox="0 0 12 12" fill="none" aria-hidden>
          <circle cx="6" cy="2.5" r="1" fill="currentColor" />
          <circle cx="6" cy="6" r="1" fill="currentColor" />
          <circle cx="6" cy="9.5" r="1" fill="currentColor" />
        </svg>
      </button>
      {open && (
        <div
          id={menuId}
          role="menu"
          aria-label={ariaLabel}
          onKeyDown={handleMenuKeyDown}
          className="absolute right-0 top-10 z-20 w-48 rounded-lg border border-white/10 bg-[var(--color-bg)] p-2 shadow-[0_18px_45px_rgba(0,0,0,0.7)]"
        >
          {visibleOptions.map((option, index) => (
            <button
              key={option.label}
              ref={(element) => {
                itemRefs.current[index] = element;
              }}
              type="button"
              role="menuitem"
              // Roving focus: items are reached with Arrow keys, not Tab.
              tabIndex={-1}
              onClick={() => {
                closeAndFocusTrigger();
                option.onSelect();
              }}
              className={[
                "w-full rounded-md px-2.5 py-2 text-left text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-text-soft)]",
                TONE_CLASSES[option.tone ?? "default"],
              ].join(" ")}
            >
              {option.label}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
