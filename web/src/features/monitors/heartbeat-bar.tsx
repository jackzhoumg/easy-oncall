import type { HeartbeatBeat } from "@/features/monitors/types";

/** Kuma 风格心跳条：最近若干次检查用色块表示成败，扫一眼就能看出抖动。 */
export function HeartbeatBar({ beats }: { beats: HeartbeatBeat[] }) {
  const items = beats.length > 0 ? beats.slice(-32) : [];
  if (items.length === 0) {
    return <span className="text-xs text-muted-foreground">尚无结果</span>;
  }
  return (
    <div className="flex h-4 items-end gap-px" aria-label="最近检查心跳条">
      {items.map((beat, index) => (
        <span
          key={`${beat.checked_at}-${index}`}
          title={`${beat.ok ? "成功" : "失败"} ${beat.checked_at}`}
          className={`inline-block w-1.5 ${beat.ok ? "h-4 bg-primary" : "h-3 bg-destructive"}`}
        />
      ))}
    </div>
  );
}
