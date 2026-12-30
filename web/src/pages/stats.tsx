import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { emptyCopy, errorCopy, forbiddenCopy, StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useServicesQuery, useUsersQuery } from "@/features/incidents/queries";
import { ApiError, apiJson } from "@/lib/api";
import { addShanghaiDays, formatDuration, formatPercent, fromShanghaiInput, shanghaiDate, toShanghaiInput } from "@/lib/time";

/** 统计总览。MTTA 是平均认领时长，MTTR 是平均关闭时长，降噪比看告警聚合成故障的效果。 */
type WeeklyReport = {
  id: string;
  week_start: string;
  week_end: string;
  stats: {
    incident_count: number;
    mtta_seconds: number;
    mttr_seconds: number;
    ack_rate: number;
  };
};

type StatsOverview = {
  alert_count: number;
  incident_count: number;
  noise_reduction: number;
  mtta_seconds: number;
  mttr_seconds: number;
  ack_rate: number;
  escalate_rate: number;
  auto_resolve_rate: number;
  top_fingerprints: { fingerprint: string; count: number }[];
  user_stats: { user_id: string; ack_count: number; avg_handle_seconds: number }[];
};

/** 把统计加载错误翻译成提示。401/403 和普通失败分开，方便判断是登录还是权限问题。 */
function statsError(error: unknown) {
  if (error instanceof ApiError && error.kind === "unauthorized") {
    return { title: "登录已失效", nextStep: "重新登录后再查看统计。" };
  }
  if (error instanceof ApiError && error.kind === "forbidden") {
    return { title: "没有权限", nextStep: forbiddenCopy.generic };
  }
  return { title: "统计加载失败", nextStep: errorCopy.stats };
}

/** 列表里不铺完整 hash，悬停仍能看到原文，方便对照告警。 */
function shortFingerprint(value: string) {
  if (value.length <= 28) return value;
  return `${value.slice(0, 14)}…${value.slice(-8)}`;
}

/** 默认窗口：上海时区最近 7 天，结束取明天 00:00，这样“今天”的数据也包含在内。 */
function defaultRange() {
  const today = shanghaiDate();
  return {
    from: `${addShanghaiDays(today, -6)}T00:00`,
    to: `${addShanghaiDays(today, 1)}T00:00`,
  };
}

/** 统计页。时间范围按 Asia/Shanghai 填写，提交前转成 UTC ISO 再请求。 */
export function StatsPage() {
  const initial = useMemo(() => defaultRange(), []);
  const [from, setFrom] = useState(initial.from);
  const [to, setTo] = useState(initial.to);
  const [serviceId, setServiceId] = useState("");
  const servicesQuery = useServicesQuery();
  const usersQuery = useUsersQuery();
  // React Query：from/to/serviceId 都进 queryKey。改筛选会自动重新请求，旧结果仍可按 key 命中缓存。
  const weeklyQuery = useQuery({
    queryKey: ["weekly-reports"],
    queryFn: () => apiJson<{ items: WeeklyReport[] }>("/api/v1/reports/weekly?page=1&page_size=4"),
  });
  const statsQuery = useQuery({
    // 筛选条件进 queryKey，改时间或服务会自动重新请求，并各自缓存一份结果。
    queryKey: ["stats", from, to, serviceId],
    queryFn: () => {
      const search = new URLSearchParams();
      // datetime-local 填的是 Asia/Shanghai 本地时间，请求前转成 UTC ISO。
      const fromIso = fromShanghaiInput(from);
      const toIso = fromShanghaiInput(to);
      if (fromIso) search.set("from", fromIso);
      if (toIso) search.set("to", toIso);
      if (serviceId) search.set("service_id", serviceId);
      return apiJson<StatsOverview>(`/api/v1/stats/overview?${search.toString()}`);
    },
  });

  // 统计接口只返回 user_id，表格和柱状图要用用户名单翻成显示名。
  const usersById = useMemo(() => {
    const map = new Map<string, string>();
    for (const user of usersQuery.data?.items ?? []) {
      map.set(user.id, user.display_name);
    }
    return map;
  }, [usersQuery.data]);

  const data = statsQuery.data;
  const empty = Boolean(data && data.alert_count === 0 && data.incident_count === 0);

  return (
    <section className="space-y-5">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-lg font-medium tracking-tight">统计</h1>
          <p className="mt-1 text-sm text-muted-foreground">默认最近 7 天，可改时间范围并按服务过滤。</p>
        </div>
        <p className="font-data text-sm text-muted-foreground">Asia/Shanghai</p>
      </div>

      {/* 时间范围和服务筛选。datetime-local 没有时区，页面约定按 Asia/Shanghai 理解。 */}
      <div className="flex flex-wrap gap-3">
        <label className="space-y-1 text-sm">
          开始
          <Input className="font-data" type="datetime-local" value={from} onChange={(event) => setFrom(event.target.value)} />
        </label>
        <label className="space-y-1 text-sm">
          结束
          <Input className="font-data" type="datetime-local" value={to} onChange={(event) => setTo(event.target.value)} />
        </label>
        <label className="space-y-1 text-sm">
          服务
          <select
            className="mt-1 block h-8 rounded-lg border border-input bg-background px-2 text-sm"
            value={serviceId}
            onChange={(event) => setServiceId(event.target.value)}
          >
            <option value="">全部</option>
            {(servicesQuery.data?.items ?? []).map((service) => (
              <option key={service.id} value={service.id}>
                {service.name}
              </option>
            ))}
          </select>
        </label>
      </div>

      <section className="surface p-5">
        <h2 className="text-sm font-medium">周报</h2>
        <p className="mt-1 text-sm text-muted-foreground">按 Asia/Shanghai 的自然周汇总上一周。打开本页时如果还没有，会自动补生成。</p>
        {weeklyQuery.isLoading ? <p className="mt-3 text-sm text-muted-foreground">正在加载周报</p> : null}
        {weeklyQuery.isError ? <StatusNotice title="周报加载失败" nextStep="检查网络后刷新统计页。" /> : null}
        <ul className="mt-3 divide-y divide-border">
          {(weeklyQuery.data?.items ?? []).map((report) => (
            <li key={report.id} className="px-3 py-2 text-sm">
              <p className="font-data">
                {toShanghaiInput(report.week_start).slice(0, 10)} – {addShanghaiDays(toShanghaiInput(report.week_end).slice(0, 10), -1)}
              </p>
              <p className="text-muted-foreground">
                故障 {report.stats.incident_count} · MTTA {formatDuration(report.stats.mtta_seconds)} · MTTR {formatDuration(report.stats.mttr_seconds)} · 认领率 {formatPercent(report.stats.ack_rate)}
              </p>
            </li>
          ))}
        </ul>
      </section>

      {servicesQuery.isError ? (
        <StatusNotice title="服务列表加载失败" nextStep={errorCopy.services} />
      ) : null}

      {statsQuery.isLoading ? <p className="text-sm text-muted-foreground">正在加载统计</p> : null}
      {statsQuery.isError ? (
        <div className="space-y-2">
          <StatusNotice {...statsError(statsQuery.error)} />
          <Button type="button" variant="outline" onClick={() => void statsQuery.refetch()}>
            重试
          </Button>
        </div>
      ) : null}

      {empty ? <StatusNotice title="空列表" nextStep={emptyCopy.stats} /> : null}

      {data && !statsQuery.isError ? (
        <>
          {/* 总览指标：告警数、故障数、降噪比、MTTA/MTTR、认领/升级/自动关闭率。 */}
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
            {[
              { label: "原始告警数", value: String(data.alert_count) },
              { label: "故障数", value: String(data.incident_count) },
              {
                label: "告警收敛",
                value: data.alert_count === 0 ? "—" : formatPercent(data.noise_reduction),
                hint:
                  data.alert_count === 0
                    ? "这个窗口没有原始告警。"
                    : data.incident_count > data.alert_count
                      ? "故障数多于告警数，常见于手工故障或拨测故障。"
                      : "告警被合成故障后的收敛比例。",
              },
              { label: "MTTA", value: formatDuration(data.mtta_seconds) },
              { label: "MTTR", value: formatDuration(data.mttr_seconds) },
              { label: "认领率", value: formatPercent(data.ack_rate) },
              { label: "升级率", value: formatPercent(data.escalate_rate) },
              { label: "自动关闭率", value: formatPercent(data.auto_resolve_rate) },
            ].map((item) => (
              <div key={item.label} className="surface px-5 py-5">
                <p className="text-xs text-muted-foreground">{item.label}</p>
                <p className="mt-1 font-data text-xl tabular-nums">{item.value}</p>
                {item.hint ? <p className="mt-1 text-xs leading-5 text-muted-foreground">{item.hint}</p> : null}
              </div>
            ))}
          </div>

          <div className="grid gap-4 xl:grid-cols-2">
            {/* fingerprint 是告警去重键。次数高说明同类告警反复进来，可回头看聚合窗口和忽略标签。 */}
            <div className="surface p-5">
              <h2 className="text-sm font-medium">最吵的 10 个告警指纹</h2>
              {data.top_fingerprints.length === 0 ? (
                <p className="mt-2 text-sm text-muted-foreground">这个窗口没有重复告警。换个时间范围或服务再看。</p>
              ) : (
                <div className="mt-3 h-64">
                  <ResponsiveContainer width="100%" height="100%">
                    <BarChart data={data.top_fingerprints}>
                      <CartesianGrid strokeDasharray="3 3" />
                      <XAxis dataKey="fingerprint" hide />
                      <YAxis allowDecimals={false} />
                      <Tooltip />
                      <Bar dataKey="count" fill="var(--chart-2)" radius={[4, 4, 0, 0]} />
                    </BarChart>
                  </ResponsiveContainer>
                </div>
              )}
              <ul className="mt-3 space-y-1">
                {data.top_fingerprints.map((item) => (
                  <li key={item.fingerprint} className="flex justify-between gap-3 text-sm">
                    <span className="truncate font-data" title={item.fingerprint}>
                      {shortFingerprint(item.fingerprint)}
                    </span>
                    <span className="font-data">{item.count}</span>
                  </li>
                ))}
              </ul>
            </div>

            {/* 按人统计认领次数和平均处理时长，用来看值班负荷是否集中在少数人身上。 */}
            <div className="surface p-5">
              <h2 className="text-sm font-medium">每人认领数</h2>
              {data.user_stats.length === 0 ? (
                <p className="mt-2 text-sm text-muted-foreground">这个窗口还没有认领记录。处理故障后会出现在这里。</p>
              ) : (
                <div className="mt-3 h-64">
                  <ResponsiveContainer width="100%" height="100%">
                    <BarChart
                      data={data.user_stats.map((item) => ({
                        name: usersById.get(item.user_id) ?? item.user_id,
                        ack_count: item.ack_count,
                      }))}
                    >
                      <CartesianGrid strokeDasharray="3 3" />
                      <XAxis dataKey="name" />
                      <YAxis allowDecimals={false} />
                      <Tooltip />
                      <Bar dataKey="ack_count" fill="var(--chart-2)" radius={[4, 4, 0, 0]} />
                    </BarChart>
                  </ResponsiveContainer>
                </div>
              )}
              {data.user_stats.length > 0 ? (
                <table className="mt-3 w-full text-sm">
                  <thead>
                    <tr className="text-left text-muted-foreground">
                      <th className="py-1 font-medium">处理人</th>
                      <th className="py-1 font-medium">认领数</th>
                      <th className="py-1 font-medium">平均处理时长</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.user_stats.map((item) => (
                      <tr key={item.user_id} className="border-t border-border">
                        <td className="py-1">{usersById.get(item.user_id) ?? item.user_id}</td>
                        <td className="py-1 font-data">{item.ack_count}</td>
                        <td className="py-1 font-data">{formatDuration(item.avg_handle_seconds)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              ) : null}
            </div>
          </div>
        </>
      ) : null}
    </section>
  );
}
