import { useQuery } from "@tanstack/react-query";
import { useParams } from "react-router";
import { HeartbeatBar } from "@/features/monitors/heartbeat-bar";
import { formatUptime, statusLabel, statusTextTone, statusTone, type StatusPage } from "@/features/monitors/types";
import { apiJson } from "@/lib/api";
import { useLocale } from "@/lib/i18n";
import { formatShanghai } from "@/lib/time";

/** 公开状态页：顶部总览，下面每项服务的可用率、延迟、心跳和故障记录。 */
export function PublicStatusPage() {
  const { slug } = useParams();
  const { locale, t } = useLocale();
  const query = useQuery({
    queryKey: ["public-status", slug],
    enabled: Boolean(slug),
    queryFn: () => apiJson<StatusPage>(`/api/v1/public/status-pages/${slug}`),
    refetchInterval: 15000,
  });
  if (query.isError) {
    return <p className="p-6 text-sm">{t("statusPageMissing")}</p>;
  }
  const page = query.data;
  const monitors = page?.monitors ?? [];
  const down = monitors.filter((item) => item.status !== "up").length;
  const banner =
    monitors.length === 0 ? t("statusPageEmpty") : down === 0 ? t("statusPageOk") : down === monitors.length ? t("statusPageDown") : t("statusPagePartial");
  return (
    <main className="mx-auto max-w-3xl space-y-8 px-6 py-12">
      <div>
        <p className="text-xs text-muted-foreground">EasyOncall</p>
        <h1 className="mt-2 text-2xl font-medium tracking-tight">{page?.name ?? t("statusSection")}</h1>
      </div>
      <div className="surface px-4 py-3">
        <div className="flex items-center gap-2">
          <span className={`size-2 rounded-full ${down === 0 && monitors.length > 0 ? "bg-ok" : "bg-p1"}`} />
          <p className={`text-base font-medium ${down === 0 && monitors.length > 0 ? "text-ok" : down > 0 ? "text-p1" : ""}`}>{banner}</p>
        </div>
        <p className="mt-1 text-[13px] tabular-nums text-muted-foreground">
          {locale === "en" ? `${monitors.length} services · ${down} affected` : `${monitors.length} 项服务 · ${down} 项异常`}
        </p>
      </div>
      <div className="space-y-3">
        {monitors.map((monitor) => (
          <section key={monitor.name} className="surface px-4 py-3">
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="flex items-center gap-2">
                <span className={`size-2.5 rounded-full ${statusTone(monitor.status)}`} />
                <div>
                  <p className="font-medium">{monitor.name}</p>
                  <p className="font-data text-xs text-muted-foreground">{monitor.type ?? "monitor"}</p>
                </div>
              </div>
              <div className="text-right">
                <p className={`text-sm ${statusTextTone(monitor.status)}`}>{statusLabel(monitor.status, true, locale)}</p>
                <p className="font-data text-xs tabular-nums text-muted-foreground">
                  {t("uptime24h")} {formatUptime(monitor.uptime_24h)}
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
                      <span className={event.status === "up" ? "text-ok" : "text-p1"}>{event.status === "up" ? t("statusPageRecovered") : t("down")}</span>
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
