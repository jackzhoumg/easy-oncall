import { useMemo, useState, type FormEvent } from "react";
import { Link, useSearchParams } from "react-router";
import { Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { HeartbeatBar } from "@/features/monitors/heartbeat-bar";
import { useMonitorMutations, useMonitorQuery, useMonitorsQuery, useProbesQuery, useStatusPagesQuery } from "@/features/monitors/queries";
import { statusLabel, type Monitor } from "@/features/monitors/types";
import { useMeQuery, useServicesQuery } from "@/features/incidents/queries";
import { formatShanghai } from "@/lib/time";

const sections = [
  { id: "monitors", label: "Monitor" },
  { id: "probes", label: "Probe" },
  { id: "status", label: "状态页" },
] as const;

/** 拨测页：Monitor 列表学 Kuma 心跳条，Probe 创建后只显示一次安装令牌。 */
export function MonitorsPage() {
  const [section, setSection] = useState<(typeof sections)[number]["id"]>("monitors");
  return (
    <section className="space-y-4">
      <div>
        <h1 className="text-xl font-semibold">拨测</h1>
        <p className="mt-1 text-sm text-muted-foreground">从指定 Probe 检查服务是否可用。失败后会进入值班台。</p>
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
  const serviceName = (id: string) => (servicesQuery.data?.items ?? []).find((svc) => svc.id === id)?.name ?? "—";

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end gap-3">
        <label className="text-sm">
          状态
          <select className="ml-2 rounded-md border border-input bg-card px-2 py-1" value={status} onChange={(e) => setStatus(e.target.value)}>
            <option value="">全部</option>
            <option value="up">正常</option>
            <option value="global">全局故障</option>
            <option value="partial">局部故障</option>
          </select>
        </label>
        <label className="text-sm">
          类型
          <select className="ml-2 rounded-md border border-input bg-card px-2 py-1" value={type} onChange={(e) => setType(e.target.value)}>
            <option value="">全部</option>
            {["http", "tcp", "icmp", "dns", "ssl", "heartbeat"].map((item) => (
              <option key={item} value={item}>{item}</option>
            ))}
          </select>
        </label>
        <label className="text-sm">
          服务
          <select className="ml-2 rounded-md border border-input bg-card px-2 py-1" value={serviceId} onChange={(e) => setServiceId(e.target.value)}>
            <option value="">全部</option>
            {(servicesQuery.data?.items ?? []).map((svc) => (
              <option key={svc.id} value={svc.id}>{svc.name}</option>
            ))}
          </select>
        </label>
        {isAdmin ? <Button type="button" onClick={() => setCreating(true)}>创建 Monitor</Button> : null}
      </div>
      {monitorsQuery.isError ? <StatusNotice title="拨测列表加载失败" nextStep="检查网络后重试。" /> : null}
      {items.length === 0 && !monitorsQuery.isLoading ? (
        <StatusNotice title="还没有 Monitor" nextStep={isAdmin ? "先创建 Probe，再添加一项 HTTP 或 Heartbeat 检查。" : "请管理员创建拨测后再查看。"} />
      ) : null}
      {items.length > 0 ? (
      <div className="overflow-x-auto rounded-md border border-border bg-card">
        <table className="w-full text-left text-sm">
          <thead className="border-b border-border text-muted-foreground">
            <tr>
              <th className="px-3 py-2">名称</th>
              <th className="px-3 py-2">类型</th>
              <th className="px-3 py-2">状态</th>
              <th className="px-3 py-2">延迟</th>
              <th className="px-3 py-2">心跳</th>
              <th className="px-3 py-2">服务</th>
              <th className="px-3 py-2">操作</th>
            </tr>
          </thead>
          <tbody>
            {items.map((item) => (
              <tr key={item.id} className="border-b border-border/70 hover:bg-muted/40">
                <td className="px-3 py-2">
                  <button type="button" className="font-medium" onClick={() => setSearchParams({ monitor: item.id })}>{item.name}</button>
                </td>
                <td className="px-3 py-2 font-data">{item.type}</td>
                <td className="px-3 py-2">{statusLabel(item.last_status, item.enabled)}</td>
                <td className="px-3 py-2 font-data">{item.last_latency_ms != null ? `${item.last_latency_ms} ms` : "—"}</td>
                <td className="px-3 py-2"><HeartbeatBar beats={item.heartbeat ?? []} /></td>
                <td className="px-3 py-2">{serviceName(item.service_id)}</td>
                <td className="px-3 py-2">
                  {isAdmin ? (
                    <div className="flex flex-wrap gap-2">
                      <Button type="button" variant="outline" onClick={() => mutations.test.mutate(item.id)}>立即检查</Button>
                      {item.enabled ? (
                        <Button type="button" variant="outline" onClick={() => mutations.pause.mutate(item.id)}>暂停</Button>
                      ) : (
                        <Button type="button" variant="outline" onClick={() => mutations.resume.mutate(item.id)}>恢复</Button>
                      )}
                    </div>
                  ) : null}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      ) : null}
      {mutations.test.data ? (
        <p className="text-sm">{mutations.test.data.ok ? "本次检查成功" : `本次检查失败：${mutations.test.data.error ?? "unknown"}`}</p>
      ) : null}
      {creating ? <CreateMonitorForm onClose={() => setCreating(false)} /> : null}
      <MonitorDrawer id={selectedId} onClose={() => setSearchParams({})} />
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
    <form className="space-y-3 rounded-md border border-border bg-card p-4" onSubmit={onSubmit}>
      <h2 className="text-base font-semibold">创建 Monitor</h2>
      <p className="text-sm text-muted-foreground">第 {step} 步 / 3</p>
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
            <p className="text-sm text-muted-foreground">保存后会生成打卡 URL，任务成功后 POST 即可。</p>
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
              <Label htmlFor="monitor-probe">Probe</Label>
              <select id="monitor-probe" className="w-full rounded-md border border-input bg-card px-2 py-2" value={probeId} onChange={(e) => setProbeId(e.target.value)}>
                <option value="">选择 Probe</option>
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
              {mutations.preview.data ? <p className="text-sm">{mutations.preview.data.ok ? "测试成功" : `测试失败：${mutations.preview.data.error ?? ""}`}</p> : null}
            </>
          ) : null}
          {createdToken ? <p className="font-data text-sm">打卡令牌只显示一次：{createdToken}</p> : null}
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

function MonitorDrawer({ id, onClose }: { id: string | null; onClose: () => void }) {
  const query = useMonitorQuery(id);
  const chart = useMemo(
    () => (query.data?.heartbeat ?? []).map((beat, index) => ({ index, ok: beat.ok ? 1 : 0 })),
    [query.data],
  );
  if (!id) return null;
  const monitor = query.data;
  return (
    <div className="fixed inset-0 z-40 flex justify-end bg-black/20" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <aside className="flex h-full w-full max-w-xl flex-col border-l border-border bg-card" role="dialog" aria-label="Monitor 详情">
        <header className="flex items-center justify-between border-b border-border px-4 py-3">
          <h2 className="text-lg font-semibold">{monitor?.name ?? "正在加载"}</h2>
          <Button type="button" variant="outline" onClick={onClose}>关闭详情</Button>
        </header>
        <div className="space-y-4 overflow-y-auto p-4">
          {monitor ? (
            <>
              <p className="text-sm">{statusLabel(monitor.last_status, monitor.enabled)} · {monitor.type}</p>
              <HeartbeatBar beats={monitor.heartbeat ?? []} />
              <p className="font-data text-sm">
                可用率{" "}
                {monitor.heartbeat?.length
                  ? `${Math.round((monitor.heartbeat.filter((beat) => beat.ok).length / monitor.heartbeat.length) * 100)}%`
                  : "—"}
              </p>
              <p className="font-data text-sm">最近检查 {formatShanghai(monitor.last_checked_at)}</p>
              <div className="h-40">
                <ResponsiveContainer width="100%" height="100%">
                  <LineChart data={chart}>
                    <XAxis dataKey="index" hide />
                    <YAxis domain={[0, 1]} hide />
                    <Tooltip />
                    <Line type="stepAfter" dataKey="ok" stroke="var(--signal)" dot={false} />
                  </LineChart>
                </ResponsiveContainer>
              </div>
              <Link className="text-sm underline" to={`/incidents`}>查看相关故障</Link>
            </>
          ) : null}
        </div>
      </aside>
    </div>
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

  async function onCreate(event: FormEvent) {
    event.preventDefault();
    const probe = await mutations.createProbe.mutateAsync({ name, location });
    if (probe.register_token && probe.install_command) {
      setCreated({ token: probe.register_token, command: probe.install_command });
    }
    setName("");
  }

  return (
    <div className="space-y-4">
      {isAdmin ? (
        <form className="flex flex-wrap items-end gap-2" onSubmit={onCreate}>
          <div>
            <Label htmlFor="probe-name">名称</Label>
            <Input id="probe-name" value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <select className="rounded-md border border-input bg-card px-2 py-2" value={location} onChange={(e) => setLocation(e.target.value)}>
            <option value="internal">internal</option>
            <option value="external">external</option>
          </select>
          <Button type="submit">创建 Probe</Button>
        </form>
      ) : null}
      {created ? (
        <StatusNotice title="注册令牌只显示一次" nextStep={`${created.token} 。安装命令：${created.command}`} />
      ) : null}
      <div className="overflow-x-auto rounded-md border border-border bg-card">
        <table className="w-full text-left text-sm">
          <thead className="border-b border-border text-muted-foreground">
            <tr>
              <th className="px-3 py-2">名称</th>
              <th className="px-3 py-2">类型</th>
              <th className="px-3 py-2">状态</th>
              <th className="px-3 py-2">最近心跳</th>
              <th className="px-3 py-2">Monitor</th>
            </tr>
          </thead>
          <tbody>
            {(probesQuery.data?.items ?? []).map((probe) => (
              <tr key={probe.id} className="border-b border-border/70">
                <td className="px-3 py-2">{probe.name}</td>
                <td className="px-3 py-2">{probe.location}</td>
                <td className={`px-3 py-2 ${probe.status === "offline" ? "text-destructive" : ""}`}>{probe.status}</td>
                <td className="px-3 py-2 font-data">{formatShanghai(probe.last_heartbeat_at)}</td>
                <td className="px-3 py-2 font-data">{probe.monitor_count}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

function StatusPanel() {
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
      public: false,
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
      {(pagesQuery.data?.items ?? []).map((page) => (
        <div key={page.id} className="rounded-md border border-border bg-card p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <p className="font-medium">{page.name}</p>
              <p className="font-data text-xs text-muted-foreground">/{page.public ? `status/${page.slug}` : "仅登录可见"}</p>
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
          <div className="mt-3 space-y-3">
            {(page.monitors ?? []).map((monitor) => (
              <div key={monitor.name} className="rounded-md border border-border/70 p-3">
                <div className="flex items-center justify-between gap-3">
                  <p className="text-sm font-medium">{monitor.name}</p>
                  <p className="text-sm">{statusLabel(monitor.status)}</p>
                </div>
                <div className="mt-2">
                  <HeartbeatBar beats={monitor.heartbeat ?? []} />
                </div>
              </div>
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}
