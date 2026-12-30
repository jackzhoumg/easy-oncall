import { useMemo, useState, type FormEvent } from "react";
import { Link, useSearchParams } from "react-router";
import { Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { HeartbeatBar } from "@/features/monitors/heartbeat-bar";
import { useMonitorMutations, useMonitorQuery, useMonitorsQuery, useProbesQuery, useStatusPagesQuery } from "@/features/monitors/queries";
import {
  formatUptime,
  monitorTarget,
  probeLocationLabel,
  probeStatusLabel,
  statusLabel,
  statusTextTone,
  statusTone,
  type Monitor,
} from "@/features/monitors/types";
import { useMeQuery, useServicesQuery } from "@/features/incidents/queries";
import { useLocale } from "@/lib/i18n";
import { formatShanghai } from "@/lib/time";

/** 监控页：左边检查项列表，右边选中项的可用率和延迟曲线。 */
export function MonitorsPage() {
  const { t } = useLocale();
  const [section, setSection] = useState<"monitors" | "probes" | "status">("monitors");
  const sections = [
    { id: "monitors" as const, label: t("monitorsSection") },
    { id: "probes" as const, label: t("probesSection") },
    { id: "status" as const, label: t("statusSection") },
  ];
  return (
    <section className="space-y-4">
      <div>
        <h1 className="text-lg font-medium tracking-tight">{t("monitorsTitle")}</h1>
        <p className="mt-1 text-[13px] text-muted-foreground">{t("monitorsLead")}</p>
      </div>
      <div className="flex flex-wrap gap-1">
        {sections.map((item) => (
          <Button key={item.id} type="button" variant={section === item.id ? "default" : "ghost"} onClick={() => setSection(item.id)}>
            {item.label}
          </Button>
        ))}
      </div>
      {section === "monitors" ? <MonitorPanel /> : null}
      {section === "probes" ? <ProbePanel /> : null}
      {section === "status" ? <StatusPanel /> : null}
    </section>
  );
}

function MonitorPanel() {
  const { t, locale } = useLocale();
  const userQuery = useMeQuery();
  const isAdmin = userQuery.data?.role === "admin";
  const [status, setStatus] = useState("");
  const [type, setType] = useState("");
  const [serviceId, setServiceId] = useState("");
  const [searchParams, setSearchParams] = useSearchParams();
  const selectedId = searchParams.get("monitor");
  const monitorsQuery = useMonitorsQuery({ status: status || undefined, type: type || undefined, service_id: serviceId || undefined });
  const servicesQuery = useServicesQuery();
  const mutations = useMonitorMutations();
  const [creating, setCreating] = useState(false);
  const items = monitorsQuery.data?.items ?? [];
  const selectedFromList = items.find((item) => item.id === selectedId) ?? null;
  const selectedDetailQuery = useMonitorQuery(selectedId && !selectedFromList ? selectedId : null);
  const selected = selectedFromList ?? selectedDetailQuery.data ?? items[0] ?? null;
  const upCount = items.filter((item) => item.enabled && item.last_status === "up").length;
  const downCount = items.filter((item) => item.enabled && item.last_status !== "up" && item.last_status !== "unknown").length;

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end gap-3">
        <label className="text-sm">
          {t("status")}
          <select className="ml-2" value={status} onChange={(e) => setStatus(e.target.value)}>
            <option value="">{t("all")}</option>
            <option value="up">{t("healthy")}</option>
            <option value="global">{t("globalDown")}</option>
            <option value="partial">{t("partialDown")}</option>
          </select>
        </label>
        <label className="text-sm">
          {t("type")}
          <select className="ml-2" value={type} onChange={(e) => setType(e.target.value)}>
            <option value="">{t("all")}</option>
            {["http", "tcp", "icmp", "dns", "ssl", "heartbeat"].map((item) => (
              <option key={item} value={item}>{item}</option>
            ))}
          </select>
        </label>
        <label className="text-sm">
          {t("service")}
          <select className="ml-2" value={serviceId} onChange={(e) => setServiceId(e.target.value)}>
            <option value="">{t("all")}</option>
            {(servicesQuery.data?.items ?? []).map((svc) => (
              <option key={svc.id} value={svc.id}>{svc.name}</option>
            ))}
          </select>
        </label>
        {isAdmin ? <Button type="button" onClick={() => setCreating(true)}>{t("createMonitor")}</Button> : null}
      </div>
      {monitorsQuery.isError ? <StatusNotice title={locale === "en" ? "Could not load checks" : "监控列表加载失败"} nextStep={locale === "en" ? "Check the network, then retry." : "检查网络后重试。"} /> : null}
      {items.length === 0 && !monitorsQuery.isLoading ? (
        <StatusNotice title={t("noMonitors")} nextStep={isAdmin ? (locale === "en" ? "Create a probe, then add an HTTP or heartbeat check." : "先创建探针，再添加一项 HTTP 或心跳检查。") : (locale === "en" ? "Ask an administrator to create checks." : "请管理员创建检查项后再查看。")} />
      ) : null}
      {items.length > 0 ? (
        <div className="grid gap-4 lg:grid-cols-[minmax(0,22rem)_minmax(0,1fr)]">
          <div className="space-y-2">
            {items.map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => setSearchParams({ monitor: item.id })}
                className={`w-full rounded-md border px-4 py-2.5 text-left ${selected?.id === item.id ? "border-white/15 bg-white/[0.04]" : "border-border bg-card hover:border-white/15 hover:bg-white/[0.03]"}`}
              >
                <div className="flex items-start justify-between gap-3">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className={`size-2.5 shrink-0 rounded-full ${statusTone(item.last_status, item.enabled)}`} />
                      <p className="truncate font-medium">{item.name}</p>
                    </div>
                    <p className="mt-1 truncate font-data text-xs text-muted-foreground">{monitorTarget(item)}</p>
                  </div>
                  <div className="text-right">
                    <p className={`font-data text-sm tabular-nums ${!item.enabled ? "" : item.last_status === "up" ? "text-ok" : "text-p1"}`}>{formatUptime(item.uptime_24h)}</p>
                    <p className="font-data text-xs tabular-nums text-muted-foreground">{item.last_latency_ms != null ? `${item.last_latency_ms} ms` : "—"}</p>
                  </div>
                </div>
                <div className="mt-3">
                  <HeartbeatBar beats={item.heartbeat ?? []} />
                </div>
              </button>
            ))}
          </div>
          <MonitorDetail
            monitor={selected}
            isAdmin={isAdmin}
            upCount={upCount}
            downCount={downCount}
            total={items.length}
            locale={locale}
            serviceName={(servicesQuery.data?.items ?? []).find((svc) => svc.id === selected?.service_id)?.name}
            onTest={(id) => mutations.test.mutate(id)}
            onPause={(id) => mutations.pause.mutate(id)}
            onResume={(id) => mutations.resume.mutate(id)}
            testResult={mutations.test.data}
          />
        </div>
      ) : null}
      {creating ? <CreateMonitorForm onClose={() => setCreating(false)} /> : null}
    </div>
  );
}

function MonitorDetail({
  monitor,
  isAdmin,
  upCount,
  downCount,
  total,
  serviceName,
  locale,
  onTest,
  onPause,
  onResume,
  testResult,
}: {
  monitor: Monitor | null;
  isAdmin: boolean;
  upCount: number;
  downCount: number;
  total: number;
  serviceName?: string;
  locale: "zh" | "en";
  onTest: (id: string) => void;
  onPause: (id: string) => void;
  onResume: (id: string) => void;
  testResult?: { ok: boolean; error?: string };
}) {
  const { t } = useLocale();
  const query = useMonitorQuery(monitor?.id ?? null);
  const detail = query.data ?? monitor;
  const chart = useMemo(
    () =>
      (detail?.heartbeat ?? []).map((beat) => ({
        at: formatShanghai(beat.checked_at).slice(11, 16),
        latency: beat.ok ? (beat.latency_ms ?? 0) : null,
      })),
    [detail],
  );
  if (!detail) {
    return (
      <div className="surface px-4 py-3">
        <p className="text-sm text-muted-foreground">{t("pickMonitor")}</p>
      </div>
    );
  }
  return (
    <div className="surface space-y-4 px-4 py-3">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <span className={`size-3 rounded-full ${statusTone(detail.last_status, detail.enabled)}`} />
            <h2 className="text-base font-medium tracking-tight">{detail.name}</h2>
          </div>
          <p className="mt-1 font-data text-sm text-muted-foreground">{monitorTarget(detail)}</p>
        </div>
        {isAdmin ? (
          <div className="flex flex-wrap gap-2">
            <Button type="button" variant="outline" onClick={() => onTest(detail.id)}>{t("checkNow")}</Button>
            {detail.enabled ? (
              <Button type="button" variant="outline" onClick={() => onPause(detail.id)}>{t("pause")}</Button>
            ) : (
              <Button type="button" variant="outline" onClick={() => onResume(detail.id)}>{t("resume")}</Button>
            )}
          </div>
        ) : null}
      </div>
      <div className="grid gap-3 sm:grid-cols-4">
        <Stat label={t("current")} value={statusLabel(detail.last_status, detail.enabled, locale)} tone={statusTextTone(detail.last_status, detail.enabled)} />
        <Stat
          label={t("uptime24h")}
          value={formatUptime(detail.uptime_24h)}
          tone={!detail.enabled ? undefined : detail.last_status === "up" ? "text-ok" : "text-p1"}
        />
        <Stat label={t("lastLatency")} value={detail.last_latency_ms != null ? `${detail.last_latency_ms} ms` : "—"} />
        <Stat
          label={t("consecutiveFail")}
          value={`${detail.consecutive_fail ?? 0} / ${detail.fail_threshold ?? 3}`}
          tone={(detail.consecutive_fail ?? 0) > 0 ? "text-p1" : undefined}
        />
      </div>
      <div className="h-48">
        <ResponsiveContainer width="100%" height="100%">
          <LineChart data={chart}>
            <XAxis dataKey="at" tick={{ fontSize: 11 }} />
            <YAxis tick={{ fontSize: 11 }} unit="ms" width={48} />
            <Tooltip />
            <Line type="monotone" dataKey="latency" stroke="var(--ok)" dot={false} connectNulls={false} />
          </LineChart>
        </ResponsiveContainer>
      </div>
      <dl className="grid gap-2 text-sm sm:grid-cols-2">
        <div>
          <dt className="text-muted-foreground">{t("service")}</dt>
          <dd>{serviceName ?? "—"}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">{t("lastCheck")}</dt>
          <dd className="font-data">{formatShanghai(detail.last_checked_at)}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">{t("interval")}</dt>
          <dd className="font-data">{detail.interval_seconds} {t("seconds")}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">{t("pageSummary")}</dt>
          <dd>
            <span className="text-ok">{upCount} {t("healthy")}</span>
            {" · "}
            <span className={downCount > 0 ? "text-p1" : ""}>{downCount} {t("down")}</span>
            {" · "}{total}
          </dd>
        </div>
      </dl>
      {testResult ? (
        <p className={`text-sm ${testResult.ok ? "text-ok" : "text-p1"}`}>
          {testResult.ok ? "本次检查成功" : `本次检查失败：${testResult.error ?? "未知错误"}`}
        </p>
      ) : null}
      <Link className="text-sm underline" to="/incidents">{t("relatedIncidents")}</Link>
    </div>
  );
}

function Stat({ label, value, tone }: { label: string; value: string; tone?: string }) {
  return (
    <div className="rounded-lg bg-muted/60 px-3 py-2">
      <p className="text-xs text-muted-foreground">{label}</p>
      <p className={`mt-1 font-data text-lg font-medium tabular-nums ${tone ?? ""}`}>{value}</p>
    </div>
  );
}

function CreateMonitorForm({ onClose }: { onClose: () => void }) {
  const servicesQuery = useServicesQuery();
  const probesQuery = useProbesQuery();
  const mutations = useMonitorMutations();
  const [step, setStep] = useState(1);
  const [name, setName] = useState("");
  const [type, setType] = useState("http");
  const [url, setUrl] = useState("https://");
  const [host, setHost] = useState("");
  const [port, setPort] = useState("443");
  const [dnsName, setDnsName] = useState("");
  const [serviceId, setServiceId] = useState("");
  const [probeId, setProbeId] = useState("");
  const [createdToken, setCreatedToken] = useState<string | null>(null);

  async function onSubmit(event: FormEvent) {
    event.preventDefault();
    const spec =
      type === "http" || type === "https"
        ? { url }
        : type === "heartbeat"
          ? {}
          : type === "dns"
            ? { name: dnsName, record_type: "A" }
            : type === "tcp"
              ? { host, port }
              : { host };
    const created = await mutations.create.mutateAsync({
      name, type, service_id: serviceId, severity: "P2", probe_ids: probeId ? [probeId] : [], spec,
    });
    if (created.heartbeat_token) setCreatedToken(created.heartbeat_token);
    else onClose();
  }

  return (
    <form className="space-y-3 surface p-4" onSubmit={onSubmit}>
      <h2 className="text-sm font-medium">创建检查项</h2>
      <p className="text-sm text-muted-foreground">第 {step} 步 / 3 · 默认连续失败 3 次才呼叫</p>
      {step === 1 ? (
        <>
          <Label htmlFor="monitor-name">名称</Label>
          <Input id="monitor-name" value={name} onChange={(e) => setName(e.target.value)} />
          <Label htmlFor="monitor-type">类型</Label>
          <select id="monitor-type" className="w-full rounded-md border border-input bg-card px-2 py-2" value={type} onChange={(e) => setType(e.target.value)}>
            {["http", "tcp", "icmp", "dns", "ssl", "heartbeat"].map((item) => <option key={item}>{item}</option>)}
          </select>
          <Button type="button" onClick={() => setStep(2)}>下一步</Button>
        </>
      ) : null}
      {step === 2 ? (
        <>
          {type === "http" || type === "https" ? (
            <>
              <Label htmlFor="monitor-url">URL</Label>
              <Input id="monitor-url" value={url} onChange={(e) => setUrl(e.target.value)} />
            </>
          ) : type === "heartbeat" ? (
            <p className="text-sm text-muted-foreground">保存后会生成心跳地址，任务成功后向该地址发送请求即可。</p>
          ) : type === "dns" ? (
            <>
              <Label htmlFor="monitor-dns">域名</Label>
              <Input id="monitor-dns" value={dnsName} onChange={(e) => setDnsName(e.target.value)} />
            </>
          ) : (
            <>
              <Label htmlFor="monitor-host">主机</Label>
              <Input id="monitor-host" value={host} onChange={(e) => setHost(e.target.value)} />
              {type === "tcp" ? (
                <>
                  <Label htmlFor="monitor-port">端口</Label>
                  <Input id="monitor-port" value={port} onChange={(e) => setPort(e.target.value)} />
                </>
              ) : null}
            </>
          )}
          <div className="flex gap-2">
            <Button type="button" variant="outline" onClick={() => setStep(1)}>上一步</Button>
            <Button type="button" onClick={() => setStep(3)}>下一步</Button>
          </div>
        </>
      ) : null}
      {step === 3 ? (
        <>
          <Label htmlFor="monitor-service">服务</Label>
          <select id="monitor-service" className="w-full rounded-md border border-input bg-card px-2 py-2" value={serviceId} onChange={(e) => setServiceId(e.target.value)}>
            <option value="">选择服务</option>
            {(servicesQuery.data?.items ?? []).map((svc) => <option key={svc.id} value={svc.id}>{svc.name}</option>)}
          </select>
          {type !== "heartbeat" ? (
            <>
              <Label htmlFor="monitor-probe">探针</Label>
              <select id="monitor-probe" className="w-full" value={probeId} onChange={(e) => setProbeId(e.target.value)}>
                <option value="">选择探针</option>
                {(probesQuery.data?.items ?? []).map((probe) => <option key={probe.id} value={probe.id}>{probe.name}</option>)}
              </select>
              <Button
                type="button"
                variant="outline"
                onClick={() =>
                  mutations.preview.mutate({
                    type,
                    spec: type === "http" ? { url } : type === "dns" ? { name: dnsName, record_type: "A" } : type === "tcp" ? { host, port } : { host },
                    probe_id: probeId,
                    timeout_seconds: 5,
                  })
                }
              >
                测试一次
              </Button>
              {mutations.preview.data ? (
                <p className={`text-sm ${mutations.preview.data.ok ? "text-ok" : "text-p1"}`}>
                  {mutations.preview.data.ok ? "测试成功" : `测试失败：${mutations.preview.data.error ?? ""}`}
                </p>
              ) : null}
            </>
          ) : null}
          {createdToken ? <p className="font-data text-sm">心跳令牌只显示一次：{createdToken}</p> : null}
          <div className="flex gap-2">
            <Button type="button" variant="outline" onClick={() => setStep(2)}>上一步</Button>
            <Button type="submit">保存</Button>
            <Button type="button" variant="outline" onClick={onClose}>取消</Button>
          </div>
        </>
      ) : null}
    </form>
  );
}

function ProbePanel() {
  const userQuery = useMeQuery();
  const isAdmin = userQuery.data?.role === "admin";
  const probesQuery = useProbesQuery();
  const mutations = useMonitorMutations();
  const [name, setName] = useState("");
  const [location, setLocation] = useState("internal");
  const [created, setCreated] = useState<{ token: string; command: string } | null>(null);
  const [creating, setCreating] = useState(false);

  async function onCreate(event: FormEvent) {
    event.preventDefault();
    const probe = await mutations.createProbe.mutateAsync({ name, location });
    if (probe.register_token && probe.install_command) {
      setCreated({ token: probe.register_token, command: probe.install_command });
    }
    setName("");
    setCreating(false);
  }

  return (
    <div className="space-y-4">
      {isAdmin ? (
        <div className="flex justify-end">
          <Button type="button" variant="ghost" size="sm" onClick={() => setCreating((current) => !current)}>
            {creating ? "收起" : "创建探针"}
          </Button>
        </div>
      ) : null}
      {isAdmin && creating ? (
        <form className="flex flex-wrap items-end gap-2" onSubmit={onCreate}>
          <div>
            <Label htmlFor="probe-name">名称</Label>
            <Input id="probe-name" value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <select value={location} onChange={(e) => setLocation(e.target.value)}>
            <option value="internal">内网</option>
            <option value="external">外网</option>
          </select>
          <Button type="submit">创建探针</Button>
        </form>
      ) : null}
      {created ? (
        <StatusNotice title="注册令牌只显示一次" nextStep={`${created.token} 。安装命令：${created.command}`} />
      ) : null}
      <div className="grid gap-3 md:grid-cols-2">
        {(probesQuery.data?.items ?? []).map((probe) => (
          <div key={probe.id} className="surface p-5">
            <div className="flex items-center justify-between gap-2">
              <p className="font-medium">{probe.name}</p>
              <span className={`size-2.5 rounded-full ${probe.status === "online" ? "bg-ok" : "bg-p1"}`} />
            </div>
            <p className={`mt-2 text-sm ${probe.status === "online" ? "text-ok" : "text-p1"}`}>
              {probeLocationLabel(probe.location)} · {probeStatusLabel(probe.status)}
            </p>
            <p className="mt-1 font-data text-xs text-muted-foreground">最近心跳 {formatShanghai(probe.last_heartbeat_at)}</p>
            <p className="mt-1 font-data text-xs text-muted-foreground">{probe.monitor_count} 项监控</p>
          </div>
        ))}
      </div>
    </div>
  );
}

function StatusPanel() {
  const { locale } = useLocale();
  const userQuery = useMeQuery();
  const isAdmin = userQuery.data?.role === "admin";
  const pagesQuery = useStatusPagesQuery();
  const monitorsQuery = useMonitorsQuery({});
  const mutations = useMonitorMutations();
  const [name, setName] = useState("");

  async function onCreate(event: FormEvent) {
    event.preventDefault();
    await mutations.createPage.mutateAsync({
      name,
      public: true,
      monitor_ids: (monitorsQuery.data?.items ?? []).map((item: Monitor) => item.id),
    });
    setName("");
  }

  return (
    <div className="space-y-4">
      {isAdmin ? (
        <form className="flex flex-wrap items-end gap-2" onSubmit={onCreate}>
          <div>
            <Label htmlFor="page-name">状态页名称</Label>
            <Input id="page-name" value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <Button type="submit">创建状态页</Button>
        </form>
      ) : null}
      {(pagesQuery.data?.items ?? []).map((page) => {
        const monitors = page.monitors ?? [];
        const down = monitors.filter((item) => item.status !== "up").length;
        return (
          <div key={page.id} className="space-y-3 surface p-5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <p className="font-medium">{page.name}</p>
                <p className="font-data text-xs text-muted-foreground">
                  {page.public ? (
                    <Link className="underline" to={`/status/${page.slug}`}>/status/{page.slug}</Link>
                  ) : (
                    "仅登录可见"
                  )}
                </p>
              </div>
              {isAdmin ? (
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => mutations.updatePage.mutate({ id: page.id, body: { name: page.name, public: !page.public, monitor_ids: page.monitor_ids } })}
                >
                  {page.public ? "关闭公开链接" : "打开公开链接"}
                </Button>
              ) : null}
            </div>
            <div className="rounded-lg bg-muted px-4 py-3">
              <p className={`font-medium ${down === 0 ? "text-ok" : "text-p1"}`}>{down === 0 ? "全部系统正常" : "部分系统故障"}</p>
              <p className="text-sm tabular-nums text-muted-foreground">{monitors.length} 项服务 · {down} 项异常</p>
            </div>
            {monitors.map((monitor) => (
              <div key={monitor.name} className="rounded-lg bg-muted/40 p-4">
                <div className="flex items-center justify-between gap-3">
                  <div className="flex items-center gap-2">
                    <span className={`size-2.5 rounded-full ${statusTone(monitor.status)}`} />
                    <p className="text-sm font-medium">{monitor.name}</p>
                  </div>
                  <p className={`font-data text-xs ${statusTextTone(monitor.status)}`}>
                    {statusLabel(monitor.status, true, locale)} · {formatUptime(monitor.uptime_24h)}
                    {monitor.last_latency_ms != null ? ` · ${monitor.last_latency_ms} ms` : ""}
                  </p>
                </div>
                <div className="mt-2">
                  <HeartbeatBar beats={monitor.heartbeat ?? []} size="lg" />
                </div>
                {(monitor.events ?? []).length > 0 ? (
                  <ul className="mt-2 space-y-1 text-xs text-muted-foreground">
                    {(monitor.events ?? []).slice(-4).reverse().map((event) => (
                      <li key={`${event.at}-${event.status}`}>
                        <span className={event.status === "up" ? "text-ok" : "text-p1"}>{event.status === "up" ? "恢复" : "故障"}</span>
                        {" · "}
                        {formatShanghai(event.at)}
                      </li>
                    ))}
                  </ul>
                ) : null}
              </div>
            ))}
          </div>
        );
      })}
    </div>
  );
}
