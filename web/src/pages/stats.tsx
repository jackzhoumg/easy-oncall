import { useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router";
import { Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { errorCopy, forbiddenCopy, StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { IncidentDrawer } from "@/features/incidents/drawer";
import { useMeQuery, useServicesQuery } from "@/features/incidents/queries";
import { ApiError, apiJson } from "@/lib/api";
import { useLocale } from "@/lib/i18n";
import { formatDuration, formatPercent, fromShanghaiInput, toShanghaiInput } from "@/lib/time";

type RangePreset = "24h" | "7d" | "30d" | "custom";

type GovernanceItem = {
  fingerprint: string;
  title: string;
  service_id: string;
  service_name: string;
  count: number;
  share: number;
  auto_resolve_rate: number;
  avg_resolve_seconds: number;
  flapping: boolean;
  sample_incident_id?: string;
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
  noise_ratio?: number;
  noise_ratio_delta?: number;
  off_hours_pages?: number;
  human_mtta_seconds?: number;
  human_mttr_seconds?: number;
  top_fingerprints: { fingerprint: string; count: number }[];
  top_alerts?: GovernanceItem[];
  hourly?: { hour: number; count: number }[];
  trend_grain?: "hour" | "day";
  trend?: { bucket: string; alert_count: number; human_incident_count: number }[];
  prev_trend?: { bucket: string; alert_count: number; human_incident_count: number }[];
  alert_deltas?: {
    fingerprint: string;
    title: string;
    service_id: string;
    service_name: string;
    current_count: number;
    previous_count: number;
    delta: number;
  }[];
  user_stats: {
    user_id: string;
    display_name?: string;
    ack_count: number;
    resolve_count?: number;
    avg_handle_seconds: number;
    off_hours_ack_count?: number;
  }[];
};

function statsError(error: unknown, locale: "zh" | "en") {
  if (error instanceof ApiError && error.kind === "unauthorized") {
    return { title: locale === "en" ? "Session expired" : "登录已失效", nextStep: locale === "en" ? "Sign in again to view analytics." : "重新登录后再查看分析。" };
  }
  if (error instanceof ApiError && error.kind === "forbidden") {
    return { title: locale === "en" ? "Permission denied" : "没有权限", nextStep: forbiddenCopy.generic };
  }
  return { title: locale === "en" ? "Could not load analytics" : "分析数据加载失败", nextStep: errorCopy.stats };
}

function shortFingerprint(value: string) {
  const compact = value.replace(/^monitor:/, "").replace(/:cert$/, "");
  const hex = compact.replace(/[^a-zA-Z0-9]/g, "");
  return `#${(hex || compact).slice(-6)}`;
}

function toLocalInput(date: Date) {
  return toShanghaiInput(date.toISOString());
}

function presetWindow(preset: Exclude<RangePreset, "custom">) {
  const to = new Date();
  const hours = preset === "24h" ? 24 : preset === "7d" ? 24 * 7 : 24 * 30;
  const from = new Date(to.getTime() - hours * 60 * 60 * 1000);
  return { from: toLocalInput(from), to: toLocalInput(to) };
}

function formatDelta(delta: number | undefined, locale: "zh" | "en") {
  if (delta == null || Number.isNaN(delta) || delta === 0) {
    return locale === "en" ? "flat vs previous" : "较上期持平";
  }
  const pct = Math.abs(delta * 100).toFixed(0);
  if (locale === "en") return delta < 0 ? `vs previous -${pct} pp` : `vs previous +${pct} pp`;
  return delta < 0 ? `较上期 -${pct} 个百分点` : `较上期 +${pct} 个百分点`;
}

function weeklyMarkdown(data: StatsOverview, from: string, to: string, locale: "zh" | "en") {
  const noise = data.noise_ratio ?? data.auto_resolve_rate;
  const mtta = data.human_mtta_seconds ?? data.mtta_seconds;
  const mttr = data.human_mttr_seconds ?? data.mttr_seconds;
  const rows = data.top_alerts ?? [];
  if (locale === "en") {
    const lines = [
      "# EasyOncall weekly report",
      "",
      `Window: ${from.replace("T", " ")} – ${to.replace("T", " ")} (Asia/Shanghai)`,
      "",
      "## Core metrics",
      `- Noise ratio: ${formatPercent(noise)} (${formatDelta(data.noise_ratio_delta, locale)})`,
      `- Off-hours incidents: ${data.off_hours_pages ?? 0}`,
      `- Human response: MTTA ${formatDuration(mtta)} / MTTR ${formatDuration(mttr)}`,
      `- Escalation rate: ${formatPercent(data.escalate_rate)}`,
      "",
      "## Top incidents",
    ];
    if (rows.length === 0) {
      lines.push("- No repeating alerts in this window.");
    } else {
      rows.slice(0, 10).forEach((item, index) => {
        const flap = item.flapping ? " · Flapping" : "";
        lines.push(`${index + 1}. ${item.title} (${item.service_name}) ${item.count} times, share ${formatPercent(item.share)}${flap}`);
      });
    }
    return lines.join("\n");
  }
  const lines = [
    "# EasyOncall 运营周报",
    "",
    `时间范围：${from.replace("T", " ")} – ${to.replace("T", " ")}（Asia/Shanghai）`,
    "",
    "## 核心指标",
    `- 噪音占比：${formatPercent(noise)}（${formatDelta(data.noise_ratio_delta, locale)}）`,
    `- 非工作时间故障：${data.off_hours_pages ?? 0}`,
    `- 人工响应：MTTA ${formatDuration(mtta)} / MTTR ${formatDuration(mttr)}`,
    `- 升级率：${formatPercent(data.escalate_rate)}`,
    "",
    "## 高频故障摘要",
  ];
  if (rows.length === 0) {
    lines.push("- 当前时间范围内没有重复告警。");
  } else {
    rows.slice(0, 10).forEach((item, index) => {
      const flap = item.flapping ? " · 高频抖动" : "";
      lines.push(
        `${index + 1}. ${item.title}（${item.service_name}）${item.count} 次，占比 ${formatPercent(item.share)}${flap}`,
      );
    });
  }
  return lines.join("\n");
}

function tunePath(item: GovernanceItem) {
  if (item.fingerprint.startsWith("monitor:")) {
    const id = item.fingerprint.slice("monitor:".length).replace(/:cert$/, "");
    return `/monitors?monitor=${id}`;
  }
  return "/integrations";
}

export function StatsPage() {
  const { t, locale } = useLocale();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const initial = useMemo(() => presetWindow("7d"), []);
  const [preset, setPreset] = useState<RangePreset>("7d");
  const [from, setFrom] = useState(initial.from);
  const [to, setTo] = useState(initial.to);
  const [serviceId, setServiceId] = useState("");
  const [reportOpen, setReportOpen] = useState(false);
  const [copied, setCopied] = useState(false);
  const [sampleId, setSampleId] = useState<string | null>(null);
  const [actionError, setActionError] = useState("");
  const servicesQuery = useServicesQuery();
  const meQuery = useMeQuery();
  const isAdmin = meQuery.data?.role === "admin";

  const statsQuery = useQuery({
    queryKey: ["stats", from, to, serviceId],
    queryFn: () => {
      const search = new URLSearchParams();
      const fromIso = fromShanghaiInput(from);
      const toIso = fromShanghaiInput(to);
      if (fromIso) search.set("from", fromIso);
      if (toIso) search.set("to", toIso);
      if (serviceId) search.set("service_id", serviceId);
      return apiJson<StatsOverview>(`/api/v1/stats/overview?${search.toString()}`);
    },
  });

  const silenceMutation = useMutation({
    mutationFn: (item: GovernanceItem) =>
      apiJson("/api/v1/silences", {
        method: "POST",
        body: JSON.stringify({
          service_id: item.service_id,
          matchers: { fingerprint: item.fingerprint },
          starts_at: new Date().toISOString(),
          ends_at: new Date(Date.now() + 24 * 60 * 60 * 1000).toISOString(),
          comment: `stats silence 24h: ${item.title}`,
        }),
      }),
    onSuccess: () => {
      setActionError("");
      void queryClient.invalidateQueries({ queryKey: ["silences"] });
    },
    onError: () => setActionError(t("statsSilenceFailed")),
  });

  function applyPreset(next: RangePreset) {
    setPreset(next);
    if (next === "custom") return;
    const window = presetWindow(next);
    setFrom(window.from);
    setTo(window.to);
  }

  const data = statsQuery.data;
  const empty = Boolean(data && data.alert_count === 0 && data.incident_count === 0);
  const rows: GovernanceItem[] = data?.top_alerts?.length
    ? data.top_alerts
    : (data?.top_fingerprints ?? []).map((item) => ({
        fingerprint: item.fingerprint,
        title: item.fingerprint,
        service_id: "",
        service_name: "—",
        count: item.count,
        share: data && data.alert_count > 0 ? item.count / data.alert_count : 0,
        auto_resolve_rate: 0,
        avg_resolve_seconds: 0,
        flapping: false,
      }));
  const hourly = data?.hourly ?? Array.from({ length: 24 }, (_, hour) => ({ hour, count: 0 }));
  const hourlyMax = Math.max(1, ...hourly.map((item) => item.count));
  const trendRows = (data?.trend ?? []).map((item, index) => ({
    label: data?.trend_grain === "hour" ? item.bucket.slice(11, 16) : item.bucket.slice(5),
    alerts: item.alert_count,
    human: item.human_incident_count,
    prev: data?.prev_trend?.[index]?.alert_count ?? 0,
  }));
  const deltas = data?.alert_deltas ?? [];
  const loadRows = data?.user_stats ?? [];
  const reportText = data ? weeklyMarkdown(data, from, to, locale) : "";
  const noise = data ? (data.noise_ratio ?? data.auto_resolve_rate) : 0;
  const mtta = data ? (data.human_mtta_seconds ?? data.mtta_seconds) : 0;
  const mttr = data ? (data.human_mttr_seconds ?? data.mttr_seconds) : 0;

  async function copyReport() {
    try {
      await navigator.clipboard.writeText(reportText);
      setCopied(true);
      setActionError("");
      return;
    } catch {
      // 浏览器拒绝 Clipboard API 时，退回隐藏文本框再复制。
    }
    const area = document.createElement("textarea");
    area.value = reportText;
    area.setAttribute("readonly", "");
    area.style.position = "fixed";
    area.style.left = "-9999px";
    document.body.appendChild(area);
    area.select();
    const copiedByCommand = document.execCommand("copy");
    document.body.removeChild(area);
    if (copiedByCommand) {
      setCopied(true);
      setActionError("");
      return;
    }
    const preview = document.getElementById("weekly-report-md");
    if (preview) {
      const range = document.createRange();
      range.selectNodeContents(preview);
      const selection = window.getSelection();
      selection?.removeAllRanges();
      selection?.addRange(range);
    }
    setCopied(false);
    setActionError(locale === "en" ? "Report selected. Press Command+C or Ctrl+C to copy." : "周报已选中。按 Command+C 或 Ctrl+C 复制。");
  }

  return (
    <section className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-[15px] font-medium tracking-tight">{t("statsTitle")}</h1>
        <div className="flex flex-wrap items-center gap-2">
          <div className="inline-flex h-8 items-center rounded-md border border-white/[0.08] bg-[#12151B] p-0.5">
            {(["24h", "7d", "30d", "custom"] as const).map((item) => (
              <button
                key={item}
                type="button"
                className={`h-7 rounded px-2.5 text-xs ${preset === item ? "bg-white/10 text-foreground" : "text-muted-foreground"}`}
                onClick={() => applyPreset(item)}
              >
                {item === "custom" ? t("statsCustom") : item}
              </button>
            ))}
          </div>
          <select
            aria-label={t("service")}
            className="h-8 rounded-md border border-white/[0.08] bg-[#12151B] px-2 text-xs"
            value={serviceId}
            onChange={(event) => setServiceId(event.target.value)}
          >
            <option value="">{t("scopeAll")}</option>
            {(servicesQuery.data?.items ?? []).map((service) => (
              <option key={service.id} value={service.id}>
                {service.name}
              </option>
            ))}
          </select>
          <Button
            type="button"
            size="sm"
            onClick={() => {
              setCopied(false);
              setActionError("");
              setReportOpen(true);
            }}
            disabled={!data}
          >
            {t("statsWeekly")}
          </Button>
        </div>
      </div>

      {preset === "custom" ? (
        <div className="flex flex-wrap gap-2">
          <Input className="h-8 w-48 font-mono text-xs" type="datetime-local" value={from} onChange={(event) => setFrom(event.target.value)} />
          <Input className="h-8 w-48 font-mono text-xs" type="datetime-local" value={to} onChange={(event) => setTo(event.target.value)} />
        </div>
      ) : null}

      {servicesQuery.isError ? <StatusNotice title={t("statsServicesFailed")} nextStep={errorCopy.services} /> : null}
      {statsQuery.isLoading ? (
        <p className="text-sm text-muted-foreground">{t("statsLoading")}</p>
      ) : null}
      {statsQuery.isError ? (
        <div className="space-y-2">
          <StatusNotice {...statsError(statsQuery.error, locale)} />
          <Button type="button" variant="outline" onClick={() => void statsQuery.refetch()}>
            {t("retry")}
          </Button>
        </div>
      ) : null}
      {empty ? <StatusNotice title={t("noResults")} nextStep={t("statsEmpty")} /> : null}
      {actionError ? <StatusNotice title={actionError} nextStep={locale === "en" ? "Retry the same action after fixing the issue." : "处理后再点一次对应操作。"} /> : null}

      {data && !statsQuery.isError && !empty ? (
        <>
          <div className="grid h-[90px] grid-cols-4 gap-px overflow-hidden rounded-md border border-white/[0.08] bg-white/[0.08]">
            {[
              {
                label: t("statsNoise"),
                value: formatPercent(noise),
                hint: formatDelta(data.noise_ratio_delta, locale),
              },
              {
                label: t("statsOffHours"),
                value: String(data.off_hours_pages ?? 0),
                hint: t("statsOffHoursHint"),
              },
              {
                label: t("statsHumanResponse"),
                value: `MTTA ${formatDuration(mtta)} / MTTR ${formatDuration(mttr)}`,
                hint: t("statsHumanHint"),
              },
              {
                label: t("statsEscalate"),
                value: formatPercent(data.escalate_rate),
                hint: t("statsEscalateHint"),
              },
            ].map((item) => (
              <div key={item.label} className="flex h-[90px] flex-col justify-center bg-[#12151B] px-4">
                <p className="text-[11px] text-muted-foreground">{item.label}</p>
                <p className="mt-1 font-mono text-lg tabular-nums tracking-tight">{item.value}</p>
                <p className="mt-0.5 truncate text-[11px] text-zinc-500">{item.hint}</p>
              </div>
            ))}
          </div>

          <section className="rounded-md border border-white/[0.08] bg-[#12151B] px-4 py-3">
            <div className="flex flex-wrap items-end justify-between gap-2">
              <div>
                <h2 className="text-sm font-medium">{t("statsTrend")}</h2>
                <p className="mt-1 text-[11px] text-muted-foreground">{t("statsTrendHint")}</p>
              </div>
              <div className="flex flex-wrap gap-3 text-[11px] text-muted-foreground">
                <span className="inline-flex items-center gap-1"><span className="size-1.5 rounded-full bg-sky-400" />{t("statsTrendAlerts")}</span>
                <span className="inline-flex items-center gap-1"><span className="size-1.5 rounded-full bg-emerald-400" />{t("statsTrendHuman")}</span>
                <span className="inline-flex items-center gap-1"><span className="size-1.5 rounded-full bg-zinc-500" />{t("statsTrendPrev")}</span>
              </div>
            </div>
            <div className="mt-3 h-[140px]">
              <ResponsiveContainer width="100%" height="100%">
                <LineChart data={trendRows}>
                  <XAxis dataKey="label" tick={{ fontSize: 10, fill: "#71717A" }} axisLine={false} tickLine={false} />
                  <YAxis allowDecimals={false} tick={{ fontSize: 10, fill: "#71717A" }} axisLine={false} tickLine={false} width={28} />
                  <Tooltip
                    contentStyle={{ background: "#12151B", border: "1px solid rgb(255 255 255 / 0.08)", fontSize: 12 }}
                  />
                  <Line type="monotone" dataKey="alerts" name={t("statsTrendAlerts")} stroke="#38bdf8" dot={false} strokeWidth={1.6} />
                  <Line type="monotone" dataKey="human" name={t("statsTrendHuman")} stroke="#34d399" dot={false} strokeWidth={1.6} />
                  <Line type="monotone" dataKey="prev" name={t("statsTrendPrev")} stroke="#71717A" dot={false} strokeDasharray="4 4" strokeWidth={1.4} />
                </LineChart>
              </ResponsiveContainer>
            </div>
          </section>

          <div className="grid gap-3 lg:grid-cols-[minmax(0,2.5fr)_minmax(200px,0.75fr)]">
            <section className="overflow-hidden rounded-md border border-white/[0.08] bg-[#12151B]">
              <div className="flex items-center justify-between border-b border-white/[0.08] px-4 py-2.5">
                <h2 className="text-sm font-medium">{t("statsTopTitle")}</h2>
                <p className="font-mono text-[11px] tabular-nums text-muted-foreground">{rows.length} / 10</p>
              </div>
              {rows.length === 0 ? (
                <p className="px-4 py-6 text-sm text-muted-foreground">{t("statsTopEmpty")}</p>
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full min-w-[680px] text-left text-sm">
                    <thead className="text-[11px] text-muted-foreground">
                      <tr className="border-b border-white/[0.08]">
                        <th className="px-3 py-2 font-medium">{t("statsColAlert")}</th>
                        <th className="px-2 py-2 font-medium">{t("statsColCount")}</th>
                        <th className="px-2 py-2 font-medium">{t("statsColHeal")}</th>
                        <th className="px-3 py-2 text-right font-medium">{t("statsColAction")}</th>
                      </tr>
                    </thead>
                    <tbody>
                      {rows.map((item) => (
                        <tr key={`${item.service_id}-${item.fingerprint}`} className="border-b border-white/[0.06] last:border-0">
                          <td className="px-3 py-2.5">
                            <p className="truncate font-medium">{item.title}</p>
                            <p className="mt-0.5 font-mono text-[11px] text-muted-foreground">
                              {item.service_name} · {shortFingerprint(item.fingerprint)}
                            </p>
                          </td>
                          <td className="px-2 py-2.5">
                            <p className="font-mono text-xs tabular-nums">
                              {item.count} {locale === "en" ? "times" : "次"} ({formatPercent(item.share)})
                            </p>
                            <div className="mt-1.5 h-1 w-28 overflow-hidden rounded-full bg-white/[0.06]">
                              <div className="h-full bg-sky-400/70" style={{ width: `${Math.min(100, item.share * 100)}%` }} />
                            </div>
                          </td>
                          <td className="px-2 py-2.5">
                            {item.flapping ? (
                              <span className="inline-flex rounded-full bg-amber-400/15 px-2 py-0.5 text-[11px] text-amber-300">
                                {t("statsFlapping")}
                              </span>
                            ) : (
                              <span className="font-mono text-xs tabular-nums text-muted-foreground">
                                {formatPercent(item.auto_resolve_rate)}
                              </span>
                            )}
                          </td>
                          <td className="px-3 py-2.5">
                            <div className="flex flex-wrap justify-end gap-1">
                              <Button type="button" size="xs" variant="ghost" onClick={() => navigate(tunePath(item))}>
                                {t("statsTune")}
                              </Button>
                              {isAdmin ? (
                                <Button
                                  type="button"
                                  size="xs"
                                  variant="ghost"
                                  disabled={silenceMutation.isPending}
                                  onClick={() => silenceMutation.mutate(item)}
                                >
                                  {t("statsSilence")}
                                </Button>
                              ) : null}
                              <Button
                                type="button"
                                size="xs"
                                variant="ghost"
                                disabled={!item.sample_incident_id}
                                onClick={() => item.sample_incident_id && setSampleId(item.sample_incident_id)}
                              >
                                {t("statsSample")}
                              </Button>
                            </div>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </section>

            <section className="rounded-md border border-white/[0.08] bg-[#12151B] px-4 py-3">
              <h2 className="text-sm font-medium">{t("statsHourly")}</h2>
              <p className="mt-1 text-[11px] text-muted-foreground">{t("statsHourlyHint")}</p>
              <div className="mt-4 flex h-36 items-end gap-1">
                {hourly.map((item) => {
                  const offHours = item.hour >= 22 || item.hour < 8;
                  return (
                    <div key={item.hour} className="flex min-w-0 flex-1 flex-col items-center gap-1">
                      <div
                        title={`${String(item.hour).padStart(2, "0")}:00 · ${item.count}`}
                        className={`w-full rounded-sm ${offHours ? "bg-amber-400/70" : "bg-sky-400/55"}`}
                        style={{ height: `${Math.max(4, (item.count / hourlyMax) * 112)}px` }}
                      />
                      {item.hour % 3 === 0 ? (
                        <span className="font-mono text-[9px] tabular-nums text-zinc-500">{item.hour}</span>
                      ) : (
                        <span className="h-3" />
                      )}
                    </div>
                  );
                })}
              </div>
            </section>
          </div>

          <div className="grid gap-3 lg:grid-cols-2">
            <section className="overflow-hidden rounded-md border border-white/[0.08] bg-[#12151B]">
              <div className="border-b border-white/[0.08] px-4 py-2.5">
                <h2 className="text-sm font-medium">{t("statsDeltaTitle")}</h2>
              </div>
              {deltas.length === 0 ? (
                <p className="px-4 py-6 text-sm text-muted-foreground">{t("statsDeltaEmpty")}</p>
              ) : (
                <table className="w-full text-left text-sm">
                  <thead className="text-[11px] text-muted-foreground">
                    <tr className="border-b border-white/[0.08]">
                      <th className="px-3 py-2 font-medium">{t("statsColAlert")}</th>
                      <th className="px-2 py-2 font-medium">{t("statsColCurrent")}</th>
                      <th className="px-2 py-2 font-medium">{t("statsColPrevious")}</th>
                      <th className="px-3 py-2 text-right font-medium">{t("statsColDelta")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {deltas.map((item) => (
                      <tr key={`${item.service_id}-${item.fingerprint}`} className="border-b border-white/[0.06] last:border-0">
                        <td className="px-3 py-2.5">
                          <p className="truncate font-medium">{item.title}</p>
                          <p className="mt-0.5 font-mono text-[11px] text-muted-foreground">{item.service_name}</p>
                        </td>
                        <td className="px-2 py-2.5 font-mono text-xs tabular-nums">{item.current_count}</td>
                        <td className="px-2 py-2.5 font-mono text-xs tabular-nums">{item.previous_count}</td>
                        <td className={`px-3 py-2.5 text-right font-mono text-xs tabular-nums ${item.delta > 0 ? "text-amber-300" : "text-emerald-300"}`}>
                          {item.delta > 0 ? `+${item.delta}` : item.delta}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
            </section>

            <section className="overflow-hidden rounded-md border border-white/[0.08] bg-[#12151B]">
              <div className="border-b border-white/[0.08] px-4 py-2.5">
                <h2 className="text-sm font-medium">{t("statsLoadTitle")}</h2>
              </div>
              {loadRows.length === 0 ? (
                <p className="px-4 py-6 text-sm text-muted-foreground">{t("statsLoadEmpty")}</p>
              ) : (
                <table className="w-full text-left text-sm">
                  <thead className="text-[11px] text-muted-foreground">
                    <tr className="border-b border-white/[0.08]">
                      <th className="px-3 py-2 font-medium">{t("statsColPerson")}</th>
                      <th className="px-2 py-2 font-medium">{t("statsColAck")}</th>
                      <th className="px-2 py-2 font-medium">{t("statsColResolve")}</th>
                      <th className="px-2 py-2 font-medium">{t("statsColHandle")}</th>
                      <th className="px-3 py-2 text-right font-medium">{t("statsColOffHours")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {loadRows.map((item) => (
                      <tr key={item.user_id} className="border-b border-white/[0.06] last:border-0">
                        <td className="px-3 py-2.5 font-medium">{item.display_name || item.user_id}</td>
                        <td className="px-2 py-2.5 font-mono text-xs tabular-nums">{item.ack_count}</td>
                        <td className="px-2 py-2.5 font-mono text-xs tabular-nums">{item.resolve_count ?? 0}</td>
                        <td className="px-2 py-2.5 font-mono text-xs tabular-nums">{formatDuration(item.avg_handle_seconds)}</td>
                        <td className="px-3 py-2.5 text-right font-mono text-xs tabular-nums">{item.off_hours_ack_count ?? 0}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
            </section>
          </div>
        </>
      ) : null}

      <Dialog
        open={reportOpen}
        onOpenChange={(open) => {
          setReportOpen(open);
          if (!open) setActionError("");
        }}
      >
        <DialogContent className="max-w-2xl border-white/[0.08] bg-[#12151B] sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{t("statsWeekly")}</DialogTitle>
            <DialogDescription>{t("statsWeeklyLead")}</DialogDescription>
          </DialogHeader>
          <pre id="weekly-report-md" className="max-h-[50vh] overflow-auto rounded-md border border-white/[0.08] bg-[#0B0D10] p-3 font-mono text-xs leading-6 whitespace-pre-wrap">
            {reportText}
          </pre>
          {actionError ? <p className="text-xs text-amber-300">{actionError}</p> : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setReportOpen(false)}>
              {t("close")}
            </Button>
            <Button type="button" onClick={() => void copyReport()}>
              {copied ? t("statsCopied") : t("statsCopy")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <IncidentDrawer incidentId={sampleId} onClose={() => setSampleId(null)} />
    </section>
  );
}
