import { useMemo } from "react";
import { GlassTabs } from "@/components/liquid-glass";

export interface LeafSegmentOption<T extends string> {
  id: T;
  label: string;
}

interface LeafSegmentedControlProps<T extends string> {
  options: ReadonlyArray<LeafSegmentOption<T>>;
  value: T;
  onChange: (next: T) => void;
  ariaLabel: string;
  size?: "sm" | "md";
  className?: string;
}

/**
 * Segmented control powered by Liquid Glass v3.2's GlassTabs + travelling WebGL2 GlassLens.
 * Preserves Prism's compact { id, label } API so all views (Overview, Probes, Containers,
 * Billing, NodeDetail, Modals) share the exact same travelling magnifying-lens physics.
 */
export function LeafSegmentedControl<T extends string>({
  options,
  value,
  onChange,
  ariaLabel,
  size = "md",
  className = "",
}: LeafSegmentedControlProps<T>) {
  const tabOptions = useMemo(
    () => options.map((opt) => ({ value: opt.id, label: opt.label })),
    [options],
  );

  return (
    <GlassTabs<T>
      aria-label={ariaLabel}
      value={value}
      onValueChange={onChange}
      size={size}
      options={tabOptions}
      highlightClassName="bg-white/95 shadow-[0_1px_3px_rgba(15,23,42,0.08)]"
      className={`bg-slate-900/[0.065] [&_button:not([aria-checked='true'])]:text-slate-700 [&_button:not([aria-checked='true'])]:hover:text-slate-950 ${className}`}
    />
  );
}
