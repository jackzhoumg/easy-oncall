const severityDot: Record<string, string> = {
  P1: "bg-p1",
  P2: "bg-p2",
  P3: "bg-p3",
};

/** 级别用小圆点提示，避免大面积色块。详情里仍可读出 P1/P2/P3。 */
export function SeverityDot({ severity }: { severity: string }) {
  return (
    <span
      className={`inline-block size-2 shrink-0 rounded-full ${severityDot[severity] ?? "bg-muted-foreground"}`}
      title={severity}
      aria-label={severity}
    />
  );
}

/** 详情页仍保留级别文字，但改成克制的胶囊，不再铺满高饱和底色。 */
export function SeverityBadge({ severity }: { severity: "P1" | "P2" | "P3" }) {
  return (
    <span className="inline-flex items-center gap-1.5 rounded-full bg-muted px-2 py-0.5 font-data text-[11px] text-muted-foreground">
      <SeverityDot severity={severity} />
      {severity}
    </span>
  );
}

export function UnackedBadge() {
  return (
    <span className="inline-flex items-center gap-1.5 rounded-full bg-muted px-2 py-0.5 text-[11px] text-muted-foreground">
      <span className="size-1.5 rounded-full bg-unacked" aria-hidden="true" />
      未认领
    </span>
  );
}
