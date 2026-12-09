import { useEffect, useId, useRef, useState } from "react";
import { Check, ChevronDown } from "lucide-react";

export interface GlassSelectOption<T extends string = string> {
  value: T;
  label: string;
}

interface GlassSelectProps<T extends string = string> {
  value: T;
  options: ReadonlyArray<GlassSelectOption<T>>;
  onChange: (value: T) => void;
  ariaLabel: string;
  disabled?: boolean;
  variant?: "pill" | "field";
  className?: string;
}

/**
 * Apple Liquid Glass custom dropdown menu:
 * - "pill" variant for compact toolbar filters; "field" variant for full-width form selects
 * - Floating frosted glass popover with checkmark & keyboard navigation
 */
export function GlassSelect<T extends string = string>({
  value,
  options,
  onChange,
  ariaLabel,
  disabled = false,
  variant = "pill",
  className = "",
}: GlassSelectProps<T>) {
  const listboxId = useId();
  const rootRef = useRef<HTMLDivElement | null>(null);
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const [open, setOpen] = useState(false);
  const [activeIdx, setActiveIdx] = useState(() =>
    Math.max(0, options.findIndex((o) => o.value === value)),
  );

  const selected = options.find((o) => o.value === value) ?? options[0];

  useEffect(() => {
    if (!open) return;
    setActiveIdx(Math.max(0, options.findIndex((o) => o.value === value)));

    const onPointerDown = (e: PointerEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        setOpen(false);
        triggerRef.current?.focus();
      }
    };
    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown, true);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown, true);
    };
  }, [open, options, value]);

  const commit = (nextVal: T) => {
    onChange(nextVal);
    setOpen(false);
    triggerRef.current?.focus();
  };

  const handleTriggerKeyDown = (e: React.KeyboardEvent<HTMLButtonElement>) => {
    if (disabled) return;
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      if (!open) {
        setOpen(true);
        return;
      }
      setActiveIdx((prev) =>
        e.key === "ArrowDown"
          ? (prev + 1) % options.length
          : (prev - 1 + options.length) % options.length,
      );
    } else if (e.key === "Home" && open) {
      e.preventDefault();
      setActiveIdx(0);
    } else if (e.key === "End" && open) {
      e.preventDefault();
      setActiveIdx(options.length - 1);
    } else if ((e.key === "Enter" || e.key === " ") && open) {
      e.preventDefault();
      const item = options[activeIdx];
      if (item) commit(item.value);
    }
  };

  const isField = variant === "field";

  return (
    <div ref={rootRef} className={`relative ${isField ? "block w-full" : "inline-block"} ${className}`}>
      <button
        ref={triggerRef}
        type="button"
        disabled={disabled}
        aria-label={ariaLabel}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={open ? listboxId : undefined}
        onClick={() => {
          if (!disabled) setOpen((o) => !o);
        }}
        onKeyDown={handleTriggerKeyDown}
        className={
          isField
            ? `liquid-input flex min-h-[42px] w-full items-center justify-between gap-2 rounded-[12px] px-3 py-2 text-left text-[15px] text-[#1d1d1f] disabled:cursor-not-allowed disabled:opacity-60 sm:min-h-[38px] sm:text-[13px] ${
                open ? "bg-white shadow-[0_2px_8px_-2px_rgba(15,23,42,0.08),0_0_0_3px_rgba(0,122,255,0.16)]" : ""
              }`
            : `liquid-segment-track inline-flex min-h-[42px] items-center justify-between gap-2 rounded-full pl-3.5 pr-3 text-[13.5px] font-medium text-[#1d1d1f] transition hover:bg-[#0f172a]/[0.07] disabled:cursor-not-allowed disabled:opacity-60 sm:min-h-[36px] sm:text-[12.5px] ${
                open ? "bg-white/95 shadow-[0_0_0_1px_rgba(0,88,196,0.35),0_6px_18px_-6px_rgba(15,23,42,0.16)]" : ""
              }`
        }
      >
        <span className="truncate">{selected?.label ?? ""}</span>
        <ChevronDown
          aria-hidden="true"
          className={`h-3.5 w-3.5 shrink-0 text-[#3d4350] transition-transform duration-200 ${
            open ? "rotate-180 text-[#0058c4]" : ""
          }`}
        />
      </button>

      {open && !disabled && (
        <div
          id={listboxId}
          role="listbox"
          aria-label={ariaLabel}
          className={`liquid-popover absolute top-[calc(100%+6px)] left-0 z-50 rounded-[16px] p-1.5 ${
            isField ? "min-w-full" : "min-w-[148px]"
          }`}
        >
          {options.map((opt, idx) => {
            const isSelected = opt.value === value;
            const isActive = idx === activeIdx;
            return (
              <button
                key={opt.value}
                type="button"
                role="option"
                aria-selected={isSelected}
                onMouseEnter={() => setActiveIdx(idx)}
                onClick={() => commit(opt.value)}
                className={`flex min-h-[36px] w-full items-center justify-between gap-3 rounded-[12px] px-3 py-1.5 text-left text-[13px] transition-colors sm:min-h-[32px] sm:text-[12.5px] ${
                  isSelected
                    ? "bg-[#0058c4]/10 font-semibold text-[#0058c4]"
                    : isActive
                      ? "bg-[#1d1d1f]/[0.06] text-[#1d1d1f]"
                      : "text-[#1d1d1f] hover:bg-[#1d1d1f]/[0.05]"
                }`}
              >
                <span className="truncate">{opt.label}</span>
                {isSelected && <Check aria-hidden="true" className="h-3.5 w-3.5 shrink-0 text-[#0058c4]" />}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}
