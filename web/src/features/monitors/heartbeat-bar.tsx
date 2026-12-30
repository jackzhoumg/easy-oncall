import type { HeartbeatBeat } from "@/features/monitors/types";
import { useLocale } from "@/lib/i18n";
import { formatShanghai } from "@/lib/time";

/** Kuma 风格心跳条：最近检查用细胶囊表示。成功为绿，失败为红，悬停能看到时间和延迟。 */
export function HeartbeatBar({ beats, size = "sm" }: { beats: HeartbeatBeat[]; size?: "sm" | "lg" }) {
  const { t } = useLocale();
  const items = beats.length > 0 ? beats.slice(-48) : [];
  if (items.length === 0) {
    return <span className="text-xs text-muted-foreground">{t("noResults")}</span>;
  }
  const height = size === "lg" ? "h-8" : "h-5";
  const width = size === "lg" ? "w-1.5" : "w-1";
  return (
    <div className={`flex ${height} items-end gap-0.5`} aria-label={t("heartbeatAria")}>
      {items.map((beat, index) => {
        const latency = beat.latency_ms != null ? ` · ${beat.latency_ms} ms` : "";
        const error = beat.error ? ` · ${beat.error}` : "";
        return (
          <span
            key={`${beat.checked_at}-${index}`}
            title={`${beat.ok ? t("heartbeatOk") : t("heartbeatFail")} ${formatShanghai(beat.checked_at)}${latency}${error}`}
            className={`inline-block ${width} rounded-full ${beat.ok ? "h-full bg-ok" : "h-[70%] bg-p1"}`}
          />
        );
      })}
    </div>
  );
}
