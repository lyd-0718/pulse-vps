import { ShieldAlert, ShieldCheck } from "lucide-react";
import type { ProbeTargetDto } from "../../shared/types";
import { CERT_CHIP_CLASS, describeCertificate } from "../lib/insights";

/** Days left on an https target's certificate; renders nothing for plain http targets. */
export function CertChip({ target, now }: { target: ProbeTargetDto; now: number }) {
  const cert = describeCertificate(target, now);
  if (!cert) return null;
  const Icon = cert.level === "ok" || cert.level === "unknown" ? ShieldCheck : ShieldAlert;
  return (
    <span
      title={cert.title}
      className={`apple-nums inline-flex shrink-0 items-center gap-1 rounded-full px-2 py-0.5 text-[11.5px] ${CERT_CHIP_CLASS[cert.level]}`}
    >
      <Icon className="h-3 w-3" aria-hidden="true" />
      {cert.label}
    </span>
  );
}
