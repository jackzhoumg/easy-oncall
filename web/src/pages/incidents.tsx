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
import { useLocale } from "@/lib/i18n";
import { isTypingTarget } from "@/lib/time";

/** 把故障列表加载错误翻译成提示。401 要重新登录，403 说明当前角色看不到这批数据。 */
function incidentsError(error: unknown) {
  if (error instanceof ApiError && error.kind === "unauthorized") {
    return { title: "登录已失效", nextStep: "重新登录后再处理故障。" };
  }
  if (error instanceof ApiError && error.kind === "forbidden") {
    return { title: "没有权限", nextStep: forbiddenCopy.generic };
  }
  return { title: "故障列表加载失败", nextStep: errorCopy.incidents };
}

/**
 * 故障列表页：筛选、分页、手工创建，并用 URL 查询参数 ?incident= 打开右侧抽屉。
 * 把选中故障写进 URL，刷新或从命令面板跳过来都能恢复同一条详情。
 */
export function IncidentsPage() {
  const { t } = useLocale();
  const [searchParams, setSearchParams] = useSearchParams();
  const [page, setPage] = useState(1);
  const [serviceId, setServiceId] = useState("");
  const [severity, setSeverity] = useState("");
  const [status, setStatus] = useState("Triggered");
  const [scope, setScope] = useState("all");
  const [query, setQuery] = useState("");
  const [createdFrom, setCreatedFrom] = useState("");
  const [createdTo, setCreatedTo] = useState("");
  const [showCreate, setShowCreate] = useState(false);
  const [showTime, setShowTime] = useState(false);
  const savedViewsKey = "easy-oncall-incident-views";
  const [savedViews, setSavedViews] = useState<Array<{ name: string; scope: string; status: string; severity: string; q: string }>>(
    () => {
      try {
        return JSON.parse(localStorage.getItem(savedViewsKey) ?? "[]") as Array<{
          name: string;
          scope: string;
          status: string;
          severity: string;
          q: string;
        }>;
      } catch {
        return [];
      }
    },
  );
  const [focusedId, setFocusedId] = useState<string | null>(null);
  const [savingView, setSavingView] = useState(false);
  const [viewName, setViewName] = useState("");
  const [createTitle, setCreateTitle] = useState("");
  const [createServiceId, setCreateServiceId] = useState("");
  const [createSeverity, setCreateSeverity] = useState("P2");
  // 幂等键：同一次创建如果因网络重试，后端能识别为同一请求，避免造出两条故障。
  const createKeyRef = useRef<string | null>(null);
  const selectedId = searchParams.get("incident");

  // React Query：服务/用户给筛选和转交用；列表带筛选进 queryKey，并按 refetchInterval 轮询。
  const servicesQuery = useServicesQuery();
  const usersQuery = useUsersQuery();
  const incidentsQuery = useIncidentsQuery({
    page,
    page_size: 20,
    service_id: serviceId || undefined,
    severity: severity || undefined,
    status: status || undefined,
    scope: scope === "all" ? undefined : scope,
    q: query.trim() || undefined,
    created_from: createdFrom ? new Date(createdFrom).toISOString() : undefined,
    created_to: createdTo ? new Date(createdTo).toISOString() : undefined,
  });
  // 选中故障若不在当前页，列表缓存找不到，再靠详情查询补齐抽屉数据。
  const detailQuery = useIncidentDetailQuery(selectedId);
  const mutations = useIncidentMutations();
  const resetAck = mutations.ack.reset;
  const resetResolve = mutations.resolve.reset;

  const items = incidentsQuery.data?.items ?? [];
  const total = incidentsQuery.data?.total ?? 0;
  const pageCount = Math.max(1, Math.ceil(total / 20));
  const actionFailed = mutations.ack.isError || mutations.resolve.isError;
  // 抽屉优先用本页列表里的故障；翻页后当前页没有这条时，退回详情查询结果。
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
    // 当前焦点不在本页结果里时，落到第一条，保证 A/R 快捷键总有目标。
    if (!focusedId || !items.some((item) => item.id === focusedId)) {
      setFocusedId(items[0].id);
    }
  }, [focusedId, incidentsQuery.isSuccess, items, selectedId]);

  // 换了一条故障时清掉上一次认领/关闭的错误，避免提示串到新抽屉上。
  useEffect(() => {
    resetAck();
    resetResolve();
  }, [selectedId, resetAck, resetResolve]);

  // 抽屉打开时 A 认领、R 关闭。输入框里打字不触发；mutation 会带上故障的 version。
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

  /** 把选中故障写进 URL ?incident=，命令面板跳转和刷新都能恢复同一条详情。 */
  function openIncident(id: string) {
    const next = new URLSearchParams(searchParams);
    next.set("incident", id);
    // 打开详情用 push，浏览器后退可以关掉抽屉。
    setSearchParams(next, { replace: false });
    setFocusedId(id);
  }

  /** 从 URL 去掉 incident 参数，抽屉随之关闭。 */
  function closeDrawer() {
    const next = new URLSearchParams(searchParams);
    next.delete("incident");
    // 关闭用 replace，避免历史栈里堆一串“打开/关闭”。
    setSearchParams(next, { replace: true });
  }

  /** 手工创建故障。同一把幂等键在成功前一直复用，网络重试不会造出两条。 */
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
          <h1 className="text-lg font-medium tracking-tight">{t("incidentsTitle")}</h1>
          <p className="mt-1 text-[13px] text-muted-foreground">{t("incidentsLead")}</p>
        </div>
        <div className="flex items-center gap-3">
          <p className="font-data text-sm tabular-nums text-muted-foreground">{total} {t("incidentCount")}</p>
          <Button type="button" variant="ghost" onClick={() => setShowCreate((current) => !current)}>
            {showCreate ? t("hideManual") : t("createManual")}
          </Button>
        </div>
      </div>

      <div className="flex flex-wrap gap-1">
        {[
          { id: "all", label: t("scopeAll") },
          { id: "mine", label: t("scopeMine") },
          { id: "my_teams", label: t("scopeTeams") },
        ].map((item) => (
          <Button
            key={item.id}
            type="button"
            variant={scope === item.id ? "secondary" : "ghost"}
            onClick={() => {
              setScope(item.id);
              setPage(1);
            }}
          >
            {item.label}
          </Button>
        ))}
        {savedViews.map((view) => (
          <Button
            key={view.name}
            type="button"
            variant="ghost"
            onClick={() => {
              setScope(view.scope);
              setStatus(view.status);
              setSeverity(view.severity);
              setQuery(view.q);
              setPage(1);
            }}
          >
            {view.name}
          </Button>
        ))}
        <Button
          type="button"
          variant="ghost"
          onClick={() => {
            setSavingView(true);
            setViewName(status === "Triggered" ? "未认领" : "当前筛选");
          }}
        >
          保存当前视图
        </Button>
      </div>
      {savingView ? (
        <form
          className="flex flex-wrap items-end gap-2"
          onSubmit={(event) => {
            event.preventDefault();
            const name = viewName.trim();
            if (!name) return;
            const next = [...savedViews.filter((view) => view.name !== name), { name, scope, status, severity, q: query }];
            setSavedViews(next);
            localStorage.setItem(savedViewsKey, JSON.stringify(next));
            setSavingView(false);
            setViewName("");
          }}
        >
          <label className="space-y-1 text-sm">
            视图名称
            <Input value={viewName} onChange={(event) => setViewName(event.target.value)} placeholder="例如 未认领 P1" />
          </label>
          <Button type="submit">保存视图</Button>
          <Button type="button" variant="ghost" onClick={() => setSavingView(false)}>
            取消
          </Button>
        </form>
      ) : null}

      {/* 手工创建默认收起，避免压过告警进来的故障列表。测试仍能通过标签找到输入框。 */}
      {showCreate ? (
        <form className="surface grid gap-4 p-5 md:grid-cols-4" onSubmit={(event) => void onCreate(event)}>
          <div className="space-y-1">
            <Label htmlFor="manual-incident-title">故障标题</Label>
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
      ) : null}

      {/* 筛选：改服务/级别/状态会回到第 1 页。时间范围默认收起，避免压过列表。 */}
      <div className="flex flex-wrap items-center gap-2">
        <label className="flex items-center gap-2 text-xs text-muted-foreground">
          <span className="sr-only">搜索</span>
          <Input
            aria-label="搜索"
            value={query}
            onChange={(event) => {
              setQuery(event.target.value);
              setPage(1);
            }}
            placeholder={t("filterSearch")}
            className="h-8 w-40"
          />
        </label>
        <label className="flex items-center gap-2 text-xs text-muted-foreground">
          {t("service")}
          <select
            value={serviceId}
            onChange={(event) => {
              setServiceId(event.target.value);
              setPage(1);
            }}
          >
            <option value="">{t("all")}</option>
            {(servicesQuery.data?.items ?? []).map((service) => (
              <option key={service.id} value={service.id}>
                {service.name}
              </option>
            ))}
          </select>
        </label>
        <label className="flex items-center gap-2 text-xs text-muted-foreground">
          {t("severity")}
          <select
            value={severity}
            onChange={(event) => {
              setSeverity(event.target.value);
              setPage(1);
            }}
          >
            <option value="">{t("all")}</option>
            <option value="P1">P1</option>
            <option value="P2">P2</option>
            <option value="P3">P3</option>
          </select>
        </label>
        <label className="flex items-center gap-2 text-xs text-muted-foreground">
          {t("status")}
          <select
            value={status}
            onChange={(event) => {
              setStatus(event.target.value);
              setPage(1);
            }}
          >
            <option value="">{t("all")}</option>
            <option value="Triggered">{t("unackedStatus")}</option>
            <option value="Acknowledged">{t("ackedStatus")}</option>
            <option value="Snoozed">{t("snoozedStatus")}</option>
            <option value="Resolved">{t("resolvedStatus")}</option>
            <option value="Suppressed">{t("suppressedStatus")}</option>
          </select>
        </label>
        <Button type="button" variant="ghost" size="sm" onClick={() => setShowTime((current) => !current)}>
          {showTime ? "收起时间" : "时间"}
        </Button>
      </div>
      {showTime ? (
        <div className="flex flex-wrap items-center gap-3">
          <label className="flex items-center gap-2 text-xs text-muted-foreground">
            开始时间
            <Input
              type="datetime-local"
              value={createdFrom}
              onChange={(event) => {
                setCreatedFrom(event.target.value);
                setPage(1);
              }}
              className="h-8"
            />
          </label>
          <label className="flex items-center gap-2 text-xs text-muted-foreground">
            结束时间
            <Input
              type="datetime-local"
              value={createdTo}
              onChange={(event) => {
                setCreatedTo(event.target.value);
                setPage(1);
              }}
              className="h-8"
            />
          </label>
        </div>
      ) : null}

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
        <StatusNotice
          title="空列表"
          nextStep={status === "Triggered" ? "当前没有未认领故障。把状态改成全部，可以查看已认领和已解决的记录。" : emptyCopy.incidents}
        />
      ) : null}

      {!incidentsQuery.isError && items.length > 0 ? (
        <>
          {/* 列表行内可认领、延时、关闭；点标题或整行打开右侧抽屉。 */}
          <IncidentList
            items={items}
            onOpen={openIncident}
            focusedId={focusedId}
            onFocusId={setFocusedId}
            // 抽屉打开时关掉列表快捷键，避免 A/R 同时打到列表和抽屉。
            hotkeys={!selectedId}
          />
          {/* 分页只改 page，筛选条件保持不变；每页 20 条和后端 page_size 对齐。 */}
          <div className="flex items-center gap-2">
            <Button type="button" variant="outline" disabled={page <= 1} onClick={() => setPage((current) => current - 1)}>
              上一页
            </Button>
            <span className="font-data text-sm tabular-nums text-muted-foreground">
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

      {/* 抽屉由 URL 驱动：incidentId 为 null 时组件自己不渲染。 */}
      <IncidentDrawer incidentId={selectedId} onClose={closeDrawer} actionFailed={actionFailed} />
    </section>
  );
}
