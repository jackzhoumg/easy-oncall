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
import { isTypingTarget } from "@/lib/time";

function deskError(error: unknown) {
  if (error instanceof ApiError && error.kind === "unauthorized") {
    return { title: "登录已失效", nextStep: "重新登录后再查看值班台。" };
  }
  if (error instanceof ApiError && error.kind === "forbidden") {
    return { title: "没有权限", nextStep: forbiddenCopy.generic };
  }
  return { title: "值班台加载失败", nextStep: errorCopy.desk };
}

function isUncomputableOncall(error: unknown) {
  return error instanceof ApiError && error.status === 400;
}

function sortOldest(items: Incident[]) {
  return [...items].sort((a, b) => {
    const left = a.created_at ?? "";
    const right = b.created_at ?? "";
    if (left === right) return a.id.localeCompare(b.id);
    return left.localeCompare(right);
  });
}

export function DeskPage() {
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

  return (
    <section className="space-y-5">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold">值班台</h1>
          <p className="mt-1 text-sm text-muted-foreground">先看待认领和即将升级，行内即可认领或关闭。</p>
        </div>
        <p className="font-data text-sm text-muted-foreground">Asia/Shanghai</p>
      </div>

      <div className="border border-border bg-card px-4 py-3">
        <p className="text-xs text-muted-foreground">当前值班人</p>
        {schedulesQuery.isLoading ? (
          <p className="mt-1 text-sm text-muted-foreground">正在读取排班</p>
        ) : schedulesQuery.isError ? (
          <div className="mt-2 space-y-2">
            <StatusNotice title="排班加载失败" nextStep={errorCopy.schedules} />
            <Button type="button" variant="outline" onClick={() => void schedulesQuery.refetch()}>
              重试
            </Button>
          </div>
        ) : scheduleIds.length === 0 ? (
          <StatusNotice
            title="当前没有值班人"
            nextStep="请管理员创建排班。创建后这里会显示当前值班人，你也可以先处理下方故障。"
          />
        ) : oncallPending ? (
          <p className="mt-1 text-sm text-muted-foreground">正在读取值班人</p>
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
        ) : oncallNames.length === 0 ? (
          <StatusNotice
            title="当前没有值班人"
            nextStep="排班已存在，但此刻算不出值班人。请管理员检查参与人和开始时间，或先处理未认领故障。"
          />
        ) : (
          <p className="mt-1 text-lg font-semibold">{oncallNames.join("、")}</p>
        )}
      </div>

      {loading ? <p className="text-sm text-muted-foreground">正在加载值班台</p> : null}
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
