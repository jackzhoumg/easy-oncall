import { useQueries } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { errorCopy, forbiddenCopy, StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { IncidentDrawer } from "@/features/incidents/drawer";
import { DeskPanels } from "@/features/incidents/desk-panels";
import {
  useIncidentDetailQuery,
  useIncidentMutations,
  useMeQuery,
  useOpenIncidentsQuery,
  useSchedulesQuery,
  useUsersQuery,
} from "@/features/incidents/queries";
import { canAck, canResolve, isOpenIncident, type Incident } from "@/features/incidents/types";
import { ApiError, apiJson } from "@/lib/api";
import { useLocale } from "@/lib/i18n";
import { isTypingTarget } from "@/lib/time";

/** 把值班台主数据加载错误翻译成提示文案。401/403 和普通网络失败要分开说。 */
function deskError(error: unknown) {
  if (error instanceof ApiError && error.kind === "unauthorized") {
    return { title: "登录已失效", nextStep: "重新登录后再查看值班台。" };
  }
  if (error instanceof ApiError && error.kind === "forbidden") {
    return { title: "没有权限", nextStep: forbiddenCopy.generic };
  }
  return { title: "值班台加载失败", nextStep: errorCopy.desk };
}

/** 排班存在但此刻算不出值班人时，后端返回 400。这不是加载失败，应提示检查参与人。 */
function isUncomputableOncall(error: unknown) {
  return error instanceof ApiError && error.status === 400;
}

/** 未认领故障按创建时间从早到晚排，越早的越可能马上升级。 */
function sortOldest(items: Incident[]) {
  return [...items].sort((a, b) => {
    const left = a.created_at ?? "";
    const right = b.created_at ?? "";
    if (left === right) return a.id.localeCompare(b.id);
    return left.localeCompare(right);
  });
}

/**
 * 值班台首页：展示当前值班人，并把未关闭故障分成“即将升级 / 我的待办 / 进行中”。
 * 故障列表靠 React Query 的 refetchInterval 轮询，新告警进来后不必手动刷新。
 */
export function DeskPage() {
  const { t } = useLocale();
  const meQuery = useMeQuery();
  const usersQuery = useUsersQuery();
  const schedulesQuery = useSchedulesQuery();
  const incidentsQuery = useOpenIncidentsQuery();
  const mutations = useIncidentMutations();
  const [openId, setOpenId] = useState<string | null>(null);
  const [focusedId, setFocusedId] = useState<string | null>(null);
  const detailQuery = useIncidentDetailQuery(openId);

  const scheduleIds = schedulesQuery.data?.items.map((item) => item.id) ?? [];
  const oncallQueries = useQueries({
    queries: scheduleIds.map((id) => ({
      queryKey: ["oncall", id],
      queryFn: () => apiJson<{ user_id: string }>(`/api/v1/schedules/${id}/oncall`),
    })),
  });

  const usersById = useMemo(() => {
    const map = new Map<string, string>();
    for (const user of usersQuery.data?.items ?? []) {
      map.set(user.id, user.display_name);
    }
    return map;
  }, [usersQuery.data]);

  const oncallNames = oncallQueries
    .map((query) => query.data?.user_id)
    .filter((id): id is string => Boolean(id))
    .map((id) => usersById.get(id) ?? id);

  const incidents = incidentsQuery.data ?? [];
  const currentUserId = meQuery.data?.id;
  const mine = incidents.filter((item) => item.assignee_id === currentUserId && isOpenIncident(item.status));
  const escalating = sortOldest(incidents.filter((item) => item.status === "Triggered"));
  const open = incidents.filter((item) => isOpenIncident(item.status));
  const defaultFocusId = escalating[0]?.id ?? mine[0]?.id ?? open[0]?.id ?? null;
  const activeFocusId =
    focusedId && incidents.some((item) => item.id === focusedId) ? focusedId : defaultFocusId;
  const focused =
    [...escalating, ...mine, ...open].find((item) => item.id === activeFocusId) ??
    escalating[0] ??
    mine[0] ??
    open[0] ??
    null;
  const drawerIncident = openId
    ? (incidents.find((item) => item.id === openId) ?? detailQuery.data ?? null)
    : null;
  const resetAck = mutations.ack.reset;
  const resetResolve = mutations.resolve.reset;
  const resetSnooze = mutations.snooze.reset;

  useEffect(() => {
    resetAck();
    resetResolve();
    resetSnooze();
  }, [focusedId, openId, resetAck, resetResolve, resetSnooze]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (isTypingTarget(event.target)) return;
      if (event.metaKey || event.ctrlKey || event.altKey) return;
      const key = event.key.toLowerCase();
      if (key !== "a" && key !== "r") return;
      const target = openId ? drawerIncident : focused;
      if (!target) return;
      event.preventDefault();
      if (key === "a" && canAck(target.status)) mutations.ack.mutate(target);
      if (key === "r" && canResolve(target.status)) mutations.resolve.mutate(target);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [drawerIncident, focused, mutations.ack, mutations.resolve, openId]);

  const oncallPending =
    scheduleIds.length > 0 &&
    (oncallQueries.length < scheduleIds.length || oncallQueries.some((query) => query.isPending));
  const oncallError = oncallQueries.find((query) => query.error && !isUncomputableOncall(query.error))?.error;
  const loadError = meQuery.error ?? incidentsQuery.error;
  const loading = meQuery.isLoading || incidentsQuery.isLoading;
  const actionFailed = mutations.ack.isError || mutations.resolve.isError || mutations.snooze.isError;

  const oncallLabel = schedulesQuery.isLoading
    ? "正在读取排班"
    : scheduleIds.length === 0
      ? "当前没有值班人"
      : oncallPending
        ? "正在读取值班人"
        : oncallNames.length === 0
          ? "当前没有值班人"
          : oncallNames.join("、");

  return (
    <section className="space-y-5">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-lg font-medium tracking-tight">{t("deskTitle")}</h1>
          <p className="mt-1 text-[13px] text-muted-foreground">{t("deskLead")}</p>
        </div>
        <p className="font-data text-xs tabular-nums text-muted-foreground">{t("deskHotkeys")}</p>
      </div>

      <div className="flex flex-wrap items-end gap-x-10 gap-y-5 pb-1">
        <div className="min-w-40">
          <p className="text-xs text-muted-foreground">{t("currentOncall")}</p>
          {schedulesQuery.isError ? (
            <div className="mt-2 space-y-2">
              <StatusNotice title="排班加载失败" nextStep={errorCopy.schedules} />
              <Button type="button" variant="outline" onClick={() => void schedulesQuery.refetch()}>
                重试
              </Button>
            </div>
          ) : oncallError ? (
            <div className="mt-2 space-y-2">
              <StatusNotice title="值班人加载失败" nextStep={errorCopy.oncall} />
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  for (const query of oncallQueries) void query.refetch();
                }}
              >
                重试
              </Button>
            </div>
          ) : (
            <p className="mt-1 text-[15px] font-medium tracking-tight">{oncallLabel}</p>
          )}
          {scheduleIds.length === 0 && !schedulesQuery.isLoading && !schedulesQuery.isError ? (
            <p className="mt-1 text-xs leading-5 text-muted-foreground">请管理员创建排班。</p>
          ) : null}
          {scheduleIds.length > 0 && !oncallPending && !oncallError && oncallNames.length === 0 ? (
            <p className="mt-1 text-xs leading-5 text-muted-foreground">排班已存在，但此刻算不出值班人。请管理员检查参与人和开始时间，或先处理未认领故障。</p>
          ) : null}
        </div>
        {[
          { label: t("unacked"), count: escalating.length, target: "desk-escalating", hot: true },
          { label: t("assignedToMe"), count: mine.length, target: "desk-mine", hot: false },
          { label: t("stillOpen"), count: open.length, target: "desk-open", hot: false },
        ].map((item) => (
          <button
            key={item.label}
            type="button"
            className="text-left"
            onClick={() => document.getElementById(item.target)?.scrollIntoView({ behavior: "smooth", block: "start" })}
          >
            <span className="block text-xs text-muted-foreground">{item.label}</span>
            <span
              className={`mt-1 block font-data text-2xl tabular-nums tracking-tight ${
                item.hot && item.count > 0 ? "text-p1" : ""
              }`}
            >
              {item.count}
            </span>
          </button>
        ))}
      </div>

      {loading ? <p className="text-sm text-muted-foreground">{t("loadingDesk")}</p> : null}
      {actionFailed ? <StatusNotice title="处理失败" nextStep={errorCopy.action} /> : null}
      {loadError ? (
        <div className="space-y-2">
          <StatusNotice title={deskError(loadError).title} nextStep={deskError(loadError).nextStep} />
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              void meQuery.refetch();
              void incidentsQuery.refetch();
            }}
          >
            重试
          </Button>
        </div>
      ) : null}

      {!loadError && usersQuery.isError ? (
        <div className="space-y-2">
          <StatusNotice title="用户列表加载失败" nextStep={errorCopy.users} />
          <Button type="button" variant="outline" onClick={() => void usersQuery.refetch()}>
            重试
          </Button>
        </div>
      ) : null}

      {!loadError && !loading ? (
        <DeskPanels
          mine={mine}
          escalating={escalating}
          open={open}
          onOpen={setOpenId}
          focusedId={activeFocusId}
          onFocusId={setFocusedId}
        />
      ) : null}

      <IncidentDrawer incidentId={openId} onClose={() => setOpenId(null)} actionFailed={actionFailed} />
    </section>
  );
}
