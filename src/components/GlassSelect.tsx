import { Select, SelectContent, SelectItem, SelectList, SelectTrigger } from "@ui-sdk/react/select";
import { Check, ChevronDown } from "lucide-react";
import type { CSSProperties } from "react";
import { GlassPopupAnchor, GlassPopupSurface, useGlassPopup } from "./liquid-glass/glass-popup";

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
 * Genuine WebGL2 Liquid Glass custom dropdown built on @ui-sdk/react/select + GlassPopup.
 * The option surface stretches out of the trigger button as one continuous body of liquid glass
 * and renders in the browser's top layer so it never clips under cards or modals.
 * - "pill" variant: 40px capsule aligned with GlassInput (md) and GlassTabs (md)
 * - "field" variant: full-width 40px rounded form select for modals and settings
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
  const isField = variant === "field";
  const popup = useGlassPopup({ matchWidth: isField });
  const selected = options.find((o) => o.value === value) ?? options[0];

  return (
    <Select
      value={value}
      onValueChange={(next: unknown) => {
        if (typeof next === "string") onChange(next as T);
      }}
      disabled={disabled}
    >
      <div className={`relative ${isField ? "block w-full" : "inline-block"} ${className}`}>
        <SelectTrigger
          data-glass-host=""
          aria-label={ariaLabel}
          className={
            isField
              ? "flex h-10 w-full cursor-pointer items-center justify-between gap-2 rounded-[14px] border border-black/10 bg-white/70 pr-3 pl-3.5 text-left text-[14px] font-medium text-[#111827] outline-none select-none focus-visible:ring-2 focus-visible:ring-[#3291FF] focus-visible:ring-offset-2 disabled:cursor-not-allowed disabled:opacity-45 sm:text-[13px] data-[glass-tone=dark]:text-white data-[glass-tone=light]:text-[#111827]"
              : "inline-flex h-10 cursor-pointer items-center justify-between gap-2 rounded-full border border-black/10 bg-white/65 pr-3.5 pl-4 text-[13px] font-medium whitespace-nowrap text-[#111827] outline-none select-none focus-visible:ring-2 focus-visible:ring-[#3291FF] focus-visible:ring-offset-2 disabled:cursor-not-allowed disabled:opacity-45 data-[glass-tone=dark]:text-white data-[glass-tone=light]:text-[#111827]"
          }
        >
          <GlassPopupAnchor popup={popup} />
          <span className="truncate">{selected?.label ?? ""}</span>
          <ChevronDown aria-hidden="true" className="h-3.5 w-3.5 shrink-0 opacity-65" />
        </SelectTrigger>
      </div>

      <SelectContent
        data-glass-popup=""
        data-glass-skip=""
        sideOffset={10}
        onClick={(e) => e.stopPropagation()}
        className={`rounded-[22px] p-1.5 text-[13px] text-[#111827] outline-none data-[glass-tone=dark]:text-white data-[glass-tone=light]:text-[#111827] ${
          isField ? "min-w-[160px]" : "min-w-[152px]"
        }`}
      >
        <GlassPopupSurface popup={popup} />
        <SelectList className="max-h-72 overflow-y-auto rounded-[16px] outline-none">
          {options.map((opt, idx) => {
            const isSelected = opt.value === value;
            return (
              <SelectItem
                key={opt.value}
                value={opt.value}
                style={{ "--glass-i": idx } as CSSProperties}
                className="relative flex h-9 cursor-pointer items-center justify-between gap-3 rounded-[13px] px-3 font-medium outline-none select-none data-[disabled]:cursor-not-allowed data-[disabled]:opacity-40 data-[highlighted]:bg-black/[0.07] data-[selected]:font-semibold data-[selected]:text-[#0052b8]"
              >
                <span className="truncate">{opt.label}</span>
                {isSelected && <Check aria-hidden="true" className="h-3.5 w-3.5 shrink-0 text-[#0052b8]" />}
              </SelectItem>
            );
          })}
        </SelectList>
      </SelectContent>
    </Select>
  );
}
