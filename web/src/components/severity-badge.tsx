import { useLocale } from "@/lib/i18n";

const severityBar: Record<string, string> = {
  P1: "bg-rose-400",
  P2: "bg-amber-400",
  P3: "bg-zinc-500",
};

const severityPill: Record<string, string> = {
  P1: "border-rose-500/20 bg-rose-500/10 text-rose-400",
  P2: "border-amber-500/20 bg-amber-500/10 text-amber-400",
  P3: "border-white/10 bg-white/5 text-zinc-400",
};

/** 级别用 3px 竖条提示。未认领的 P1 才加呼吸灯，其余保持静止。 */
export function SeverityBar({
  severity,
  pulse = false,
}: {
  severity: string;
  pulse?: boolean;
}) {
  return (
    <span
      className={`inline-block h-7 w-[3px] shrink-0 rounded-full ${severityBar[severity] ?? "bg-zinc-500"} ${
        pulse ? "animate-pulse" : ""
      }`}
      title={severity}
      aria-label={severity}
    />
  );
}

/** 兼容旧用法的小圆点。列表主路径改走 SeverityBar。 */
export function SeverityDot({ severity, pulse = false }: { severity: string; pulse?: boolean }) {
  return (
    <span
      className={`inline-block size-1.5 shrink-0 rounded-full ${severityBar[severity] ?? "bg-muted-foreground"} ${
        pulse ? "animate-pulse" : ""
      }`}
      title={severity}
      aria-label={severity}
    />
  );
}

/** 详情和列表用低饱和胶囊，不铺高饱和底色。 */
export function SeverityBadge({ severity }: { severity: "P1" | "P2" | "P3" | string }) {
  return (
    <span
      className={`inline-flex items-center rounded-full border px-1.5 py-0.5 font-data text-[11px] ${
        severityPill[severity] ?? "border-white/10 bg-white/5 text-muted-foreground"
      }`}
    >
      {severity}
    </span>
  );
}

export function StatusPill({ status }: { status: string }) {
  const { t } = useLocale();
  const resolved = status === "Resolved";
  return (
    <span
      className={`inline-flex items-center rounded-full border px-1.5 py-0.5 text-[11px] ${
        resolved
          ? "border-emerald-500/20 bg-emerald-500/10 text-emerald-400"
          : "border-white/10 bg-white/5 text-muted-foreground"
      }`}
    >
      {resolved ? t("resolvedStatus") : status}
    </span>
  );
}

export function UnackedBadge() {
  const { t } = useLocale();
  return (
    <span className="inline-flex items-center gap-1.5 rounded-full border border-amber-500/20 bg-amber-500/10 px-2 py-0.5 text-[11px] text-amber-400">
      {t("unackedStatus")}
    </span>
  );
}
