import { useQueries } from "@tanstack/react-query";
import { Bell, Inbox, UserRound } from "lucide-react";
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
  // React Query：me 用来判断“我的待办”；未关闭故障走 refetchInterval 轮询，新告警会自己出现。
  const meQuery = useMeQuery();
  const usersQuery = useUsersQuery();
  const schedulesQuery = useSchedulesQuery();
  const incidentsQuery = useOpenIncidentsQuery();
  const mutations = useIncidentMutations();
  const [openId, setOpenId] = useState<string | null>(null);
  const [focusedId, setFocusedId] = useState<string | null>(null);
  const detailQuery = useIncidentDetailQuery(openId);

  const scheduleIds = schedulesQuery.data?.items.map((item) => item.id) ?? [];
  // 排班数量不固定，用 useQueries 并行请求每张表的当前值班人。
  const oncallQueries = useQueries({
    queries: scheduleIds.map((id) => ({
      queryKey: ["oncall", id],
      queryFn: () => apiJson<{ user_id: string }>(`/api/v1/schedules/${id}/oncall`),
    })),
  });

  // 用户 id → 显示名，把 /oncall 返回的 user_id 翻成页面上的人名。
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
  // 同一批未关闭故障切成三块：未认领（即将升级）、分给我的、全部进行中。
  const mine = incidents.filter((item) => item.assignee_id === currentUserId && isOpenIncident(item.status));
  const escalating = sortOldest(incidents.filter((item) => item.status === "Triggered"));
  const open = incidents.filter((item) => isOpenIncident(item.status));
  // 默认焦点优先给最早未认领的，其次是自己的待办，最后才是任意未关闭故障。
  const defaultFocusId = escalating[0]?.id ?? mine[0]?.id ?? open[0]?.id ?? null;
  const activeFocusId =
    focusedId && incidents.some((item) => item.id === focusedId) ? focusedId : defaultFocusId;
  const focused =
    [...escalating, ...mine, ...open].find((item) => item.id === activeFocusId) ??
    escalating[0] ??
    mine[0] ??
    open[0] ??
    null;
  // 抽屉优先用列表缓存里的故障；列表里暂时没有时，再退回详情查询结果。
  const drawerIncident = openId
    ? (incidents.find((item) => item.id === openId) ?? detailQuery.data ?? null)
    : null;
  const resetAck = mutations.ack.reset;
  const resetResolve = mutations.resolve.reset;
  const resetSnooze = mutations.snooze.reset;

  // 切换焦点或打开另一条故障时，清掉上一次操作的错误状态，避免提示串到新故障上。
  useEffect(() => {
    resetAck();
    resetResolve();
    resetSnooze();
  }, [focusedId, openId, resetAck, resetResolve, resetSnooze]);

  // 值班台快捷键：A 认领、R 关闭。mutation 会带上故障 version，做乐观并发控制。
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (isTypingTarget(event.target)) return;
      if (event.metaKey || event.ctrlKey || event.altKey) return;
      const key = event.key.toLowerCase();
      if (key !== "a" && key !== "r") return;
      // 抽屉打开时快捷键作用在抽屉里的故障，否则作用在当前焦点行。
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
    <section className="space-y-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold">值班台</h1>
          <p className="mt-1 max-w-xl text-sm text-muted-foreground">先看待认领和即将升级，行内即可认领或关闭。</p>
        </div>
        <p className="font-data text-xs text-muted-foreground">快捷键 A 认领，R 关闭</p>
      </div>

      {/* 状态卡：值班人和未关闭计数分开，点计数会滚到对应队列。 */}
      <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-4">
        <div className="surface px-4 py-3">
          <p className="text-xs font-medium text-muted-foreground">当前值班人</p>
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
              compact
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
              compact
              title="当前没有值班人"
              nextStep="排班已存在，但此刻算不出值班人。请管理员检查参与人和开始时间，或先处理未认领故障。"
            />
          ) : (
            <p className="mt-1 text-lg font-semibold tracking-tight">{oncallNames.join("、")}</p>
          )}
        </div>
        {[
          { label: "未认领", count: escalating.length, target: "desk-escalating", icon: Bell, tone: "text-unacked" },
          { label: "分给我", count: mine.length, target: "desk-mine", icon: UserRound, tone: "text-signal" },
          { label: "未关闭", count: open.length, target: "desk-open", icon: Inbox, tone: "text-p3" },
        ].map((item) => {
          const Icon = item.icon;
          return (
            <button
              key={item.label}
              type="button"
              className="surface flex items-center justify-between px-4 py-3.5 text-left hover:border-signal/40"
              onClick={() => document.getElementById(item.target)?.scrollIntoView({ behavior: "smooth", block: "start" })}
            >
              <span>
                <span className="block text-xs text-muted-foreground">{item.label}</span>
                <span className="mt-1 block font-data text-3xl tabular-nums">{item.count}</span>
              </span>
              <span className={`grid size-10 place-items-center rounded-lg bg-muted ${item.tone}`}>
                <Icon className="size-4" aria-hidden="true" />
              </span>
            </button>
          );
        })}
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

      {/* 三块面板共享焦点 id，A/R 快捷键才能作用到当前高亮行。 */}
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

      {/* 值班台抽屉用本地 state，不写 URL；关掉后仍停在值班台。 */}
      <IncidentDrawer incidentId={openId} onClose={() => setOpenId(null)} actionFailed={actionFailed} />
    </section>
  );
}
