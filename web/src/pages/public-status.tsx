import { useQuery } from "@tanstack/react-query";
import { useParams } from "react-router";
import { HeartbeatBar } from "@/features/monitors/heartbeat-bar";
import { formatUptime, statusLabel, statusTextTone, statusTone, type StatusPage } from "@/features/monitors/types";
import { apiJson } from "@/lib/api";
import { formatShanghai } from "@/lib/time";

/** 公开状态页：顶部总览，下面每项服务的可用率、延迟、心跳和故障记录。 */
export function PublicStatusPage() {
  const { slug } = useParams();
  const query = useQuery({
    queryKey: ["public-status", slug],
    enabled: Boolean(slug),
    queryFn: () => apiJson<StatusPage>(`/api/v1/public/status-pages/${slug}`),
    refetchInterval: 15000,
  });
  if (query.isError) {
    return <p className="p-6 text-sm">状态页不存在或未公开。</p>;
  }
  const page = query.data;
  const monitors = page?.monitors ?? [];
  const down = monitors.filter((item) => item.status !== "up").length;
  const banner =
    monitors.length === 0 ? "还没有监控项" : down === 0 ? "全部系统正常" : down === monitors.length ? "全部系统故障" : "部分系统故障";
  return (
    <main className="mx-auto max-w-3xl space-y-8 px-6 py-12">
      <div>
        <p className="text-xs text-muted-foreground">Easy Oncall</p>
        <h1 className="mt-2 text-2xl font-medium tracking-tight">{page?.name ?? "状态页"}</h1>
      </div>
      <div className="surface px-5 py-5">
        <div className="flex items-center gap-2">
          <span className={`size-2 rounded-full ${down === 0 && monitors.length > 0 ? "bg-ok" : "bg-p1"}`} />
          <p className={`text-base font-medium ${down === 0 && monitors.length > 0 ? "text-ok" : down > 0 ? "text-p1" : ""}`}>{banner}</p>
        </div>
        <p className="mt-1 text-[13px] tabular-nums text-muted-foreground">
          {monitors.length} 项服务 · {down} 项异常
        </p>
      </div>
      <div className="space-y-3">
        {monitors.map((monitor) => (
          <section key={monitor.name} className="surface p-5">
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="flex items-center gap-2">
                <span className={`size-2.5 rounded-full ${statusTone(monitor.status)}`} />
                <div>
                  <p className="font-medium">{monitor.name}</p>
                  <p className="font-data text-xs text-muted-foreground">{monitor.type ?? "monitor"}</p>
                </div>
              </div>
              <div className="text-right">
                <p className={`text-sm ${statusTextTone(monitor.status)}`}>{statusLabel(monitor.status)}</p>
                <p className="font-data text-xs tabular-nums text-muted-foreground">
                  24 小时 {formatUptime(monitor.uptime_24h)}
                  {monitor.last_latency_ms != null ? ` · ${monitor.last_latency_ms} ms` : ""}
                </p>
              </div>
            </div>
            <div className="mt-4">
              <HeartbeatBar beats={monitor.heartbeat ?? []} size="lg" />
            </div>
            {(monitor.events ?? []).length > 0 ? (
              <ul className="mt-4 space-y-1 border-t border-border pt-3 text-xs text-muted-foreground">
                {(monitor.events ?? [])
                  .slice(-6)
                  .reverse()
                  .map((event) => (
                    <li key={`${event.at}-${event.status}`}>
                      <span className={event.status === "up" ? "text-ok" : "text-p1"}>{event.status === "up" ? "恢复" : "故障"}</span>
                      {" · "}
                      {formatShanghai(event.at)}
                    </li>
                  ))}
              </ul>
            ) : null}
          </section>
        ))}
      </div>
    </main>
  );
}
