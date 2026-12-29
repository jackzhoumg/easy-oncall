import { useQuery } from "@tanstack/react-query";
import { useParams } from "react-router";
import { HeartbeatBar } from "@/features/monitors/heartbeat-bar";
import { statusLabel, type StatusPage } from "@/features/monitors/types";
import { apiJson } from "@/lib/api";
import { formatShanghai } from "@/lib/time";

/** 公开状态页：不登录，只展示名称、当前状态和心跳条。 */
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
  return (
    <main className="mx-auto max-w-3xl space-y-4 p-6">
      <p className="text-xs font-medium text-muted-foreground">Easy Oncall</p>
      <h1 className="text-2xl font-semibold">{page?.name ?? "状态页"}</h1>
      {(page?.monitors ?? []).map((monitor) => (
        <div key={monitor.name} className="rounded-md border border-border bg-card p-4">
          <div className="flex items-center justify-between gap-3">
            <p className="font-medium">{monitor.name}</p>
            <p className="text-sm">{statusLabel(monitor.status)}</p>
          </div>
          <div className="mt-3">
            <HeartbeatBar beats={monitor.heartbeat ?? []} />
          </div>
          {(monitor.events ?? []).length > 0 ? (
            <ul className="mt-3 space-y-1 text-xs text-muted-foreground">
              {(monitor.events ?? []).slice(-8).map((event) => (
                <li key={`${event.at}-${event.status}`}>
                  {event.status === "up" ? "恢复" : "故障"} · {formatShanghai(event.at)}
                </li>
              ))}
            </ul>
          ) : null}
        </div>
      ))}
    </main>
  );
}
