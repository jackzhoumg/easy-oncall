import { useEffect, useState, type FormEvent } from "react";
import { Link } from "react-router";
import { SeverityBadge, UnackedBadge } from "@/components/severity-badge";
import { StatusNotice, errorCopy, forbiddenCopy } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { ApiError } from "@/lib/api";
import { formatShanghai } from "@/lib/time";
import { useIncidentDetailQuery, useIncidentMutations, useSchedulesQuery, useUsersQuery } from "@/features/incidents/queries";
import {
  canAck,
  canResolve,
  canSnooze,
  canUnack,
  eventLabel,
  incidentAttentionLabels,
  statusLabel,
  type IncidentEvent,
} from "@/features/incidents/types";

/** 抽屉里可选的延时分钟数。延时后故障进入 Snoozed，到期会再回到待处理。 */
const snoozeDurations = [15, 30, 60] as const;

/** 抽屉入参。incidentId 为 null 表示关闭；actionFailed 让父页面的快捷键失败也能显示在抽屉底部。 */
type IncidentDrawerProps = {
  incidentId: string | null;
  onClose: () => void;
  actionFailed?: boolean;
};

/** 评论正文存在事件 detail.body 里，结构不对就当空字符串。 */
function commentBody(event: IncidentEvent) {
  if (!event.detail || typeof event.detail !== "object") return "";
  const body = (event.detail as { body?: unknown }).body;
  return typeof body === "string" ? body : "";
}

/** 把详情加载错误翻译成提示。401/403 和普通失败分开说。 */
function drawerError(error: unknown) {
  if (error instanceof ApiError && error.kind === "unauthorized") {
    return { title: "登录已失效", nextStep: "重新登录后再打开这条故障。" };
  }
  if (error instanceof ApiError && error.kind === "forbidden") {
    return { title: "没有权限", nextStep: forbiddenCopy.generic };
  }
  return { title: "详情加载失败", nextStep: "检查网络后重试，或关闭抽屉回到列表继续处理。" };
}

/**
 * 故障详情抽屉（drawer）：从右侧滑出，不离开当前列表。
 * incidentId 为 null 时不渲染。点遮罩或按 Escape 关闭。
 */
export function IncidentDrawer({ incidentId, onClose, actionFailed: parentActionFailed = false }: IncidentDrawerProps) {
  // React Query：详情按 incidentId 拉；没有 id 时 enabled: false。用户和排班给转交下拉用。
  const detailQuery = useIncidentDetailQuery(incidentId);
  const usersQuery = useUsersQuery();
  const schedulesQuery = useSchedulesQuery();
  const mutations = useIncidentMutations();
  const [comment, setComment] = useState("");
  const [assigneeId, setAssigneeId] = useState("");
  const [scheduleId, setScheduleId] = useState("");
  const actionFailed =
    parentActionFailed ||
    mutations.ack.isError ||
    mutations.resolve.isError ||
    mutations.snooze.isError ||
    mutations.reassign.isError ||
    mutations.unack.isError ||
    mutations.comment.isError;
  // 旧数据可能缺 events/alerts，这里补成空数组，后面的时间线和关联 Alert 才能安全 map。
  const incident = detailQuery.data
    ? {
        ...detailQuery.data,
        events: detailQuery.data.events ?? [],
        alerts: detailQuery.data.alerts ?? [],
      }
    : undefined;

  // 换了一条故障时重置表单，避免把上一条的评论或转交对象带到新故障上。
  useEffect(() => {
    setComment("");
    setAssigneeId(incident?.assignee_id ?? "");
    setScheduleId("");
  }, [incident?.assignee_id, incidentId]);

  const resetAck = mutations.ack.reset;
  const resetResolve = mutations.resolve.reset;
  const resetSnooze = mutations.snooze.reset;
  const resetReassign = mutations.reassign.reset;
  const resetUnack = mutations.unack.reset;
  const resetComment = mutations.comment.reset;

  // 换故障时清掉 mutation 错误状态，避免上一条的失败提示留在新抽屉里。
  useEffect(() => {
    resetAck();
    resetResolve();
    resetSnooze();
    resetReassign();
    resetUnack();
    resetComment();
  }, [incidentId, resetAck, resetResolve, resetSnooze, resetReassign, resetUnack, resetComment]);

  // Escape 关闭抽屉，和点遮罩是同一条 onClose 路径。
  useEffect(() => {
    if (!incidentId) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [incidentId, onClose]);

  if (!incidentId) return null;

  /** 提交评论。成功后 mutation invalidate 详情，时间线会重新拉到这条评论。 */
  async function onComment(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const body = comment.trim();
    if (!body || !incidentId) return;
    await mutations.comment.mutateAsync({ id: incidentId, body });
    setComment("");
  }

  return (
    <div
      className="fixed inset-0 z-40 flex justify-end bg-[#101820]/35"
      onMouseDown={(event) => {
        // 只在点到遮罩本身时关闭，点抽屉内部不能冒泡关掉。
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <aside
        role="dialog"
        aria-modal="true"
        aria-label="故障详情"
        className="flex h-full w-full max-w-xl flex-col border-l border-border bg-card shadow-[-18px_0_40px_rgba(0,0,0,0.28)]"
        onClick={(event) => event.stopPropagation()}
      >
        <header className="flex items-start justify-between gap-3 border-b border-border px-4 py-3">
          <div className="min-w-0">
            <p className="text-xs text-muted-foreground">故障详情</p>
            <h2 className="truncate text-lg font-semibold">{incident?.title ?? "正在加载"}</h2>
          </div>
          <Button type="button" variant="outline" onClick={onClose}>
            关闭详情
          </Button>
        </header>
        <div className="flex-1 space-y-5 overflow-y-auto px-4 py-4">
          {detailQuery.isError ? (
            <StatusNotice title={drawerError(detailQuery.error).title} nextStep={drawerError(detailQuery.error).nextStep} />
          ) : null}
          {detailQuery.isLoading ? <p className="text-sm text-muted-foreground">正在加载故障详情</p> : null}
          {incident ? (
            <>
              <div className="flex flex-wrap items-center gap-2">
                {incident.severity === "P1" || incident.severity === "P2" || incident.severity === "P3" ? (
                  <SeverityBadge severity={incident.severity} />
                ) : null}
                {incident.status === "Triggered" ? <UnackedBadge /> : null}
                <span className="inline-flex rounded-sm border border-border bg-muted px-1.5 py-0.5 text-xs font-medium">
                  {statusLabel[incident.status] ?? incident.status}
                </span>
                {incidentAttentionLabels(incident).map((label) => (
                  <span key={label} className="text-xs font-medium text-signal">
                    {label}
                  </span>
                ))}
                {incident.occurrence_count && incident.occurrence_count > 1 ? (
                  <span className="font-data text-xs text-muted-foreground">重复 {incident.occurrence_count}</span>
                ) : null}
              </div>
              {incident.fingerprint?.startsWith("monitor:") ? (
                <Link className="text-sm underline" to={`/monitors?monitor=${encodeURIComponent(incident.fingerprint.split(":")[1] ?? "")}`}>
                  查看对应 Monitor
                </Link>
              ) : null}
              {/* 时间一律 formatShanghai，按 Asia/Shanghai 展示，避免值班人按浏览器本地时区误读。 */}
              <dl className="grid grid-cols-2 gap-3 text-sm">
                <div>
                  <dt className="text-muted-foreground">创建</dt>
                  <dd className="font-data">{formatShanghai(incident.created_at)}</dd>
                </div>
                <div>
                  <dt className="text-muted-foreground">更新</dt>
                  <dd className="font-data">{formatShanghai(incident.updated_at)}</dd>
                </div>
                <div>
                  <dt className="text-muted-foreground">认领</dt>
                  <dd className="font-data">{formatShanghai(incident.acknowledged_at)}</dd>
                </div>
                <div>
                  <dt className="text-muted-foreground">延时至</dt>
                  <dd className="font-data">{formatShanghai(incident.snoozed_until)}</dd>
                </div>
              </dl>
              {/* 抽屉动作：按状态机决定按钮。mutation 带 version，等服务端确认后再刷新，不做乐观更新。 */}
              <div className="flex flex-wrap gap-2">
                {canAck(incident.status) ? (
                  <Button type="button" onClick={() => mutations.ack.mutate(incident)}>
                    认领
                  </Button>
                ) : null}
                {canUnack(incident.status) ? (
                  <Button type="button" variant="outline" onClick={() => mutations.unack.mutate(incident)}>
                    取消认领
                  </Button>
                ) : null}
                {canSnooze(incident.status)
                  ? snoozeDurations.map((minutes) => (
                      <Button
                        key={minutes}
                        type="button"
                        variant="outline"
                        onClick={() => mutations.snooze.mutate({ incident, duration_minutes: minutes })}
                      >
                        延时 {minutes} 分钟
                      </Button>
                    ))
                  : null}
                {canResolve(incident.status) ? (
                  <Button type="button" variant="outline" onClick={() => mutations.resolve.mutate(incident)}>
                    关闭
                  </Button>
                ) : null}
              </div>
              {/* 转交：可以交给具体用户，也可以交给一张排班，由后端解析当前值班人。 */}
              <div className="space-y-2">
                <Label htmlFor="reassign-user">转交</Label>
                {usersQuery.isError ? (
                  <div className="space-y-2">
                    <StatusNotice title="用户列表加载失败" nextStep={errorCopy.users} />
                    <Button type="button" variant="outline" onClick={() => void usersQuery.refetch()}>
                      重试
                    </Button>
                  </div>
                ) : (
                  <div className="flex flex-wrap gap-2">
                    <select
                      id="reassign-user"
                      className="h-8 min-w-40 rounded-lg border border-input bg-background px-2 text-sm"
                      value={assigneeId}
                      onChange={(event) => setAssigneeId(event.target.value)}
                    >
                      <option value="">选择处理人</option>
                      {(usersQuery.data?.items ?? []).map((user) => (
                        <option key={user.id} value={user.id}>
                          {user.display_name}
                        </option>
                      ))}
                    </select>
                    <Button
                      type="button"
                      variant="outline"
                      disabled={!assigneeId}
                      onClick={() => mutations.reassign.mutate({ incident, assignee_id: assigneeId })}
                    >
                      转交
                    </Button>
                  </div>
                )}
                <div className="flex flex-wrap gap-2">
                  <select
                    id="reassign-schedule"
                    aria-label="转交给排班"
                    className="h-8 min-w-40 rounded-lg border border-input bg-background px-2 text-sm"
                    value={scheduleId}
                    onChange={(event) => setScheduleId(event.target.value)}
                  >
                    <option value="">选择排班</option>
                    {(schedulesQuery.data?.items ?? []).map((schedule) => (
                      <option key={schedule.id} value={schedule.id}>
                        {schedule.name}
                      </option>
                    ))}
                  </select>
                  <Button
                    type="button"
                    variant="outline"
                    disabled={!scheduleId}
                    onClick={() => mutations.reassign.mutate({ incident, schedule_id: scheduleId })}
                  >
                    转交给排班
                  </Button>
                </div>
              </div>
              {/* 知识库推荐：后端按服务和告警标签做精确匹配，值班人打开抽屉就能先看到处理步骤。 */}
              <section className="space-y-2">
                <h3 className="text-sm font-medium">推荐处理</h3>
                {(incident.recommendations ?? []).length === 0 ? (
                  <p className="text-sm text-muted-foreground">没有匹配的知识库文章。可在设置里按服务和告警名补充。</p>
                ) : (
                  <ul className="space-y-2">
                    {(incident.recommendations ?? []).map((article) => (
                      <li key={article.id} className="rounded-md border border-border px-3 py-2">
                        <p className="text-sm font-medium">{article.title}</p>
                        <p className="mt-1 whitespace-pre-wrap text-sm text-muted-foreground">{article.body}</p>
                      </li>
                    ))}
                  </ul>
                )}
              </section>
              {/* 时间线：认领、升级、通知、评论都记在 events 里，按接口返回顺序展示。 */}
              <section className="space-y-2">
                <h3 className="text-sm font-medium">时间线</h3>
                {incident.events.length === 0 ? (
                  <p className="text-sm text-muted-foreground">还没有事件。认领或评论后会出现在这里。</p>
                ) : (
                  <ol className="space-y-2">
                    {incident.events.map((event) => (
                      <li key={event.id} className="border-l-2 border-border px-3 py-1.5">
                        <p className="text-sm">
                          {eventLabel[event.action] ?? event.action}
                          {event.action === "comment" && commentBody(event) ? `：${commentBody(event)}` : ""}
                        </p>
                        <p className="font-data text-xs text-muted-foreground">{formatShanghai(event.created_at)}</p>
                      </li>
                    ))}
                  </ol>
                )}
              </section>
              {/* 关联 Alert：同一 fingerprint 的原始告警被聚合进这条故障，用来核对降噪结果。 */}
              <section className="space-y-2">
                <h3 className="text-sm font-medium">关联 Alert</h3>
                {incident.alerts.length === 0 ? (
                  <p className="text-sm text-muted-foreground">没有关联 Alert。若这是手工故障，可继续在时间线里处理。</p>
                ) : (
                  <ul className="space-y-2">
                    {incident.alerts.map((alert) => (
                      <li key={alert.id} className="rounded-md border border-border px-3 py-2">
                        <p className="text-sm">{alert.title}</p>
                        <p className="font-data text-xs text-muted-foreground">
                          {alert.severity} · {alert.status} · {alert.fingerprint}
                        </p>
                      </li>
                    ))}
                  </ul>
                )}
              </section>
              {/* 评论从 events 里筛 action === comment，和上面的时间线共用同一份详情数据。 */}
              <section className="space-y-2">
                <h3 className="text-sm font-medium">评论</h3>
                <ul className="space-y-2">
                  {incident.events
                    .filter((event) => event.action === "comment")
                    .map((event) => (
                      <li key={event.id} className="rounded-md border border-border px-3 py-2 text-sm">
                        {commentBody(event) || "（空评论）"}
                      </li>
                    ))}
                </ul>
                <form className="space-y-2" onSubmit={onComment}>
                  <Label htmlFor="incident-comment">写下处理记录</Label>
                  <Textarea
                    id="incident-comment"
                    value={comment}
                    onChange={(event) => setComment(event.target.value)}
                    placeholder="记录已做的排查或下一步"
                  />
                  <Button type="submit" disabled={!comment.trim() || mutations.comment.isPending}>
                    提交评论
                  </Button>
                </form>
              </section>
            </>
          ) : null}
          {detailQuery.isError ? (
            <Button type="button" variant="outline" onClick={() => detailQuery.refetch()}>
              重试
            </Button>
          ) : null}
          {!detailQuery.isError && !detailQuery.isLoading && !incident ? (
            <StatusNotice title="找不到这条故障" nextStep="回到列表刷新后再打开，或确认故障是否已被关闭。" />
          ) : null}
        </div>
        {actionFailed ? (
          <div className="border-t border-border px-4 py-2">
            <StatusNotice title="处理失败" nextStep={errorCopy.action} />
          </div>
        ) : null}
      </aside>
    </div>
  );
}
