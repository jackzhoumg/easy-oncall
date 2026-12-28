import { useEffect, useRef, useState, type FormEvent } from "react";
import { useSearchParams } from "react-router";
import { emptyCopy, errorCopy, forbiddenCopy, StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { IncidentDrawer } from "@/features/incidents/drawer";
import { IncidentList } from "@/features/incidents/list";
import {
  useIncidentDetailQuery,
  useIncidentMutations,
  useIncidentsQuery,
  useServicesQuery,
  useUsersQuery,
} from "@/features/incidents/queries";
import { canAck, canResolve } from "@/features/incidents/types";
import { ApiError } from "@/lib/api";
import { isTypingTarget } from "@/lib/time";

function incidentsError(error: unknown) {
  if (error instanceof ApiError && error.kind === "unauthorized") {
    return { title: "登录已失效", nextStep: "重新登录后再处理故障。" };
  }
  if (error instanceof ApiError && error.kind === "forbidden") {
    return { title: "没有权限", nextStep: forbiddenCopy.generic };
  }
  return { title: "故障列表加载失败", nextStep: errorCopy.incidents };
}

export function IncidentsPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const [page, setPage] = useState(1);
  const [serviceId, setServiceId] = useState("");
  const [severity, setSeverity] = useState("");
  const [status, setStatus] = useState("");
  const [focusedId, setFocusedId] = useState<string | null>(null);
  const [createTitle, setCreateTitle] = useState("");
  const [createServiceId, setCreateServiceId] = useState("");
  const [createSeverity, setCreateSeverity] = useState("P2");
  const createKeyRef = useRef<string | null>(null);
  const selectedId = searchParams.get("incident");

  const servicesQuery = useServicesQuery();
  const usersQuery = useUsersQuery();
  const incidentsQuery = useIncidentsQuery({
    page,
    page_size: 20,
    service_id: serviceId || undefined,
    severity: severity || undefined,
    status: status || undefined,
  });
  const detailQuery = useIncidentDetailQuery(selectedId);
  const mutations = useIncidentMutations();
  const resetAck = mutations.ack.reset;
  const resetResolve = mutations.resolve.reset;

  const items = incidentsQuery.data?.items ?? [];
  const total = incidentsQuery.data?.total ?? 0;
  const pageCount = Math.max(1, Math.ceil(total / 20));
  const actionFailed = mutations.ack.isError || mutations.resolve.isError;
  const drawerIncident = selectedId
    ? (items.find((item) => item.id === selectedId) ?? detailQuery.data ?? null)
    : null;

  useEffect(() => {
    if (selectedId) {
      setFocusedId(selectedId);
      return;
    }
    if (!incidentsQuery.isSuccess) return;
    if (items.length === 0) {
      setFocusedId(null);
      return;
    }
    if (!focusedId || !items.some((item) => item.id === focusedId)) {
      setFocusedId(items[0].id);
    }
  }, [focusedId, incidentsQuery.isSuccess, items, selectedId]);

  useEffect(() => {
    resetAck();
    resetResolve();
  }, [selectedId, resetAck, resetResolve]);

  useEffect(() => {
    if (!selectedId) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (isTypingTarget(event.target)) return;
      if (event.metaKey || event.ctrlKey || event.altKey) return;
      const key = event.key.toLowerCase();
      if (key !== "a" && key !== "r") return;
      if (!drawerIncident) return;
      event.preventDefault();
      if (key === "a" && canAck(drawerIncident.status)) mutations.ack.mutate(drawerIncident);
      if (key === "r" && canResolve(drawerIncident.status)) mutations.resolve.mutate(drawerIncident);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [drawerIncident, mutations.ack, mutations.resolve, selectedId]);

  function openIncident(id: string) {
    const next = new URLSearchParams(searchParams);
    next.set("incident", id);
    setSearchParams(next, { replace: false });
    setFocusedId(id);
  }

  function closeDrawer() {
    const next = new URLSearchParams(searchParams);
    next.delete("incident");
    setSearchParams(next, { replace: true });
  }

  async function onCreate(event: FormEvent) {
    event.preventDefault();
    const title = createTitle.trim();
    if (!title || !createServiceId) return;
    if (!createKeyRef.current) {
      createKeyRef.current = crypto.randomUUID();
    }
    await mutations.create.mutateAsync({
      service_id: createServiceId,
      title,
      severity: createSeverity,
      idempotency_key: createKeyRef.current,
    });
    createKeyRef.current = null;
    setCreateTitle("");
  }

  return (
    <section className="space-y-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold">故障</h1>
          <p className="mt-1 text-sm text-muted-foreground">高密度列表。行内可认领、延时、关闭，详情从右侧打开。</p>
        </div>
        <p className="font-data text-sm text-muted-foreground">{total} 条</p>
      </div>

      <form className="grid gap-3 border border-border bg-card p-4 md:grid-cols-4" onSubmit={(event) => void onCreate(event)}>
        <div className="space-y-1">
          <Label htmlFor="manual-incident-title">手工创建故障</Label>
          <Input
            id="manual-incident-title"
            value={createTitle}
            onChange={(event) => setCreateTitle(event.target.value)}
            placeholder="故障标题"
            required
          />
        </div>
        <label className="space-y-1 text-sm">
          创建服务
          <select
            className="h-8 w-full rounded-lg border border-input bg-background px-2 text-sm"
            value={createServiceId}
            onChange={(event) => setCreateServiceId(event.target.value)}
            required
          >
            <option value="">选择服务</option>
            {(servicesQuery.data?.items ?? []).map((service) => (
              <option key={service.id} value={service.id}>
                {service.name}
              </option>
            ))}
          </select>
        </label>
        <label className="space-y-1 text-sm">
          创建级别
          <select
            className="h-8 w-full rounded-lg border border-input bg-background px-2 text-sm"
            value={createSeverity}
            onChange={(event) => setCreateSeverity(event.target.value)}
          >
            <option value="P1">P1</option>
            <option value="P2">P2</option>
            <option value="P3">P3</option>
          </select>
        </label>
        <div className="flex items-end">
          <Button type="submit" disabled={mutations.create.isPending}>
            创建故障
          </Button>
        </div>
      </form>

      <div className="flex flex-wrap gap-2">
        <label className="flex items-center gap-2 text-sm">
          服务
          <select
            className="h-8 rounded-lg border border-input bg-background px-2 text-sm"
            value={serviceId}
            onChange={(event) => {
              setServiceId(event.target.value);
              setPage(1);
            }}
          >
            <option value="">全部</option>
            {(servicesQuery.data?.items ?? []).map((service) => (
              <option key={service.id} value={service.id}>
                {service.name}
              </option>
            ))}
          </select>
        </label>
        <label className="flex items-center gap-2 text-sm">
          级别
          <select
            className="h-8 rounded-lg border border-input bg-background px-2 text-sm"
            value={severity}
            onChange={(event) => {
              setSeverity(event.target.value);
              setPage(1);
            }}
          >
            <option value="">全部</option>
            <option value="P1">P1</option>
            <option value="P2">P2</option>
            <option value="P3">P3</option>
          </select>
        </label>
        <label className="flex items-center gap-2 text-sm">
          状态
          <select
            className="h-8 rounded-lg border border-input bg-background px-2 text-sm"
            value={status}
            onChange={(event) => {
              setStatus(event.target.value);
              setPage(1);
            }}
          >
            <option value="">全部</option>
            <option value="Triggered">未认领</option>
            <option value="Acknowledged">已认领</option>
            <option value="Snoozed">已延时</option>
            <option value="Resolved">已关闭</option>
            <option value="Suppressed">已抑制</option>
          </select>
        </label>
      </div>

      {incidentsQuery.isLoading ? <p className="text-sm text-muted-foreground">正在加载故障列表</p> : null}
      {actionFailed ? <StatusNotice title="处理失败" nextStep={errorCopy.action} /> : null}
      {incidentsQuery.isError ? (
        <div className="space-y-2">
          <StatusNotice title={incidentsError(incidentsQuery.error).title} nextStep={incidentsError(incidentsQuery.error).nextStep} />
          <Button type="button" variant="outline" onClick={() => incidentsQuery.refetch()}>
            重试
          </Button>
        </div>
      ) : null}

      {servicesQuery.isError ? (
        <div className="space-y-2">
          <StatusNotice title="服务列表加载失败" nextStep={errorCopy.services} />
          <Button type="button" variant="outline" onClick={() => void servicesQuery.refetch()}>
            重试
          </Button>
        </div>
      ) : null}

      {usersQuery.isError ? (
        <div className="space-y-2">
          <StatusNotice title="用户列表加载失败" nextStep={errorCopy.users} />
          <Button type="button" variant="outline" onClick={() => void usersQuery.refetch()}>
            重试
          </Button>
        </div>
      ) : null}

      {!incidentsQuery.isLoading && !incidentsQuery.isError && items.length === 0 ? (
        <StatusNotice title="空列表" nextStep={emptyCopy.incidents} />
      ) : null}

      {!incidentsQuery.isError && items.length > 0 ? (
        <>
          <IncidentList
            items={items}
            onOpen={openIncident}
            focusedId={focusedId}
            onFocusId={setFocusedId}
            hotkeys={!selectedId}
          />
          <div className="flex items-center gap-2">
            <Button type="button" variant="outline" disabled={page <= 1} onClick={() => setPage((current) => current - 1)}>
              上一页
            </Button>
            <span className="font-data text-sm text-muted-foreground">
              {page} / {pageCount}
            </span>
            <Button
              type="button"
              variant="outline"
              disabled={page >= pageCount}
              onClick={() => setPage((current) => current + 1)}
            >
              下一页
            </Button>
          </div>
        </>
      ) : null}

      <IncidentDrawer incidentId={selectedId} onClose={closeDrawer} actionFailed={actionFailed} />
    </section>
  );
}
