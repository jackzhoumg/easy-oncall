import { useEffect, useState, type FormEvent } from "react";
import { Link } from "react-router";
import { SeverityBadge, StatusPill, UnackedBadge } from "@/components/severity-badge";
import { StatusNotice, errorCopy, forbiddenCopy } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { ApiError } from "@/lib/api";
import { tx, useLocale } from "@/lib/i18n";
import { formatShanghai } from "@/lib/time";
import { useIncidentDetailQuery, useIncidentMutations, useSchedulesQuery, useServicesQuery, useUsersQuery } from "@/features/incidents/queries";
import {
  alertStatusLabel,
  canAck,
  canResolve,
  canSnooze,
  canUnack,
  eventLabel,
  incidentAttentionLabels,
  incidentDuration,
  statusLabel,
  type IncidentAlert,
  type IncidentDetail,
  type IncidentEvent,
} from "@/features/incidents/types";

/** 延时分钟数。延时后故障进入 Snoozed，到期会再回到待处理。 */
const snoozeDurations = [15, 30, 60] as const;

type IncidentWorkspaceProps = {
  incidentId: string;
  layout?: "drawer" | "page";
  actionFailed?: boolean;
};

/** 评论正文存在事件 detail.body 里，结构不对就当空字符串。 */
function commentBody(event: IncidentEvent) {
  if (!event.detail || typeof event.detail !== "object") return "";
  const body = (event.detail as { body?: unknown }).body;
  return typeof body === "string" ? body : "";
}

/** 把详情加载错误翻译成提示。401/403 和普通失败分开说。 */
function workspaceError(error: unknown) {
  if (error instanceof ApiError && error.kind === "unauthorized") {
    return { title: "登录已失效", nextStep: "重新登录后再打开这条故障。" };
  }
  if (error instanceof ApiError && error.kind === "forbidden") {
    return { title: "没有权限", nextStep: forbiddenCopy.generic };
  }
  return { title: "详情加载失败", nextStep: "检查网络后重试，或回到列表继续处理。" };
}

/** 同一 fingerprint 的告警合成一组，方便看这条故障到底被哪些原始告警撑起来。 */
function groupAlerts(alerts: IncidentAlert[]) {
  const groups = new Map<string, IncidentAlert[]>();
  for (const alert of alerts) {
    const key = alert.fingerprint || alert.id;
    const list = groups.get(key) ?? [];
    list.push(alert);
    groups.set(key, list);
  }
  return [...groups.entries()];
}

/**
 * 故障处理现场：状态、时长、处理人、动作、推荐、时间线和关联告警。
 * 抽屉和独立详情页共用这一块，避免两套按钮状态机走偏。
 */
export function IncidentWorkspace({ incidentId, layout = "drawer", actionFailed: parentActionFailed = false }: IncidentWorkspaceProps) {
  const { locale } = useLocale();
  const detailQuery = useIncidentDetailQuery(incidentId);
  const usersQuery = useUsersQuery();
  const schedulesQuery = useSchedulesQuery();
  const servicesQuery = useServicesQuery();
  const mutations = useIncidentMutations();
  const [comment, setComment] = useState("");
  const [assigneeId, setAssigneeId] = useState("");
  const [scheduleId, setScheduleId] = useState("");
  const [tab, setTab] = useState<"overview" | "alerts" | "timeline">("overview");
  const actionFailed =
    parentActionFailed ||
    mutations.ack.isError ||
    mutations.resolve.isError ||
    mutations.snooze.isError ||
    mutations.reassign.isError ||
    mutations.unack.isError ||
    mutations.comment.isError;
  const incident = detailQuery.data
    ? {
        ...detailQuery.data,
        events: detailQuery.data.events ?? [],
        alerts: detailQuery.data.alerts ?? [],
      }
    : undefined;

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

  useEffect(() => {
    resetAck();
    resetResolve();
    resetSnooze();
    resetReassign();
    resetUnack();
    resetComment();
  }, [incidentId, resetAck, resetResolve, resetSnooze, resetReassign, resetUnack, resetComment]);

  async function onComment(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const body = comment.trim();
    if (!body) return;
    await mutations.comment.mutateAsync({ id: incidentId, body });
    setComment("");
  }

  const usersById = new Map((usersQuery.data?.items ?? []).map((user) => [user.id, user.display_name]));
  const serviceName = (servicesQuery.data?.items ?? []).find((item) => item.id === incident?.service_id)?.name;
  const assigneeName = incident?.assignee_id ? (usersById.get(incident.assignee_id) ?? incident.assignee_id) : "未指定";
  const sourceName = incident?.alerts.find((alert) => alert.integration_name)?.integration_name;

  return (
    <div className={layout === "page" ? "grid gap-6 lg:grid-cols-[minmax(0,1.4fr)_minmax(16rem,0.7fr)]" : "space-y-5"}>
      {detailQuery.isError ? (
        <StatusNotice title={workspaceError(detailQuery.error).title} nextStep={workspaceError(detailQuery.error).nextStep} />
      ) : null}
      {detailQuery.isLoading ? <p className="text-sm text-muted-foreground">正在加载故障详情</p> : null}
      {incident ? (
        <>
          <div className="space-y-5">
            <IncidentSummary
              incident={incident}
              serviceName={serviceName}
              assigneeName={assigneeName}
              showPageLink={layout === "drawer"}
            />
            <IncidentActions
              incident={incident}
              mutations={mutations}
              usersQuery={usersQuery}
              schedulesQuery={schedulesQuery}
              assigneeId={assigneeId}
              scheduleId={scheduleId}
              onAssigneeId={setAssigneeId}
              onScheduleId={setScheduleId}
            />
            {layout === "page" ? (
              <div className="flex flex-wrap gap-2">
                {[
                  { id: "overview", label: "总览" },
                  { id: "alerts", label: "关联告警" },
                  { id: "timeline", label: "时间线" },
                ].map((item) => (
                  <Button
                    key={item.id}
                    type="button"
                    variant={tab === item.id ? "secondary" : "ghost"}
                    onClick={() => setTab(item.id as "overview" | "alerts" | "timeline")}
                  >
                    {item.label}
                  </Button>
                ))}
              </div>
            ) : null}
            {layout === "page" && tab !== "overview" ? null : (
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
            )}
            {actionFailed ? <StatusNotice title="处理失败" nextStep={errorCopy.action} /> : null}
          </div>
          <div className="space-y-5">
            {layout === "page" ? (
              <section className="surface space-y-2 p-5 text-sm">
                <h3 className="text-sm font-medium">综合信息</h3>
                <p>处理人 {assigneeName}</p>
                <p>服务 {serviceName ?? "—"}</p>
                <p>来源 {sourceName ?? (incident.fingerprint?.startsWith("manual") ? "手动创建" : "告警接入")}</p>
                <p className="font-data text-xs text-muted-foreground">创建 {formatShanghai(incident.created_at)}</p>
                <p className="font-data text-xs text-muted-foreground">认领 {formatShanghai(incident.acknowledged_at)}</p>
              </section>
            ) : null}
            {layout === "page" && tab === "alerts" ? null : (
            <section className="space-y-2">
              <h3 className="text-sm font-medium">时间线</h3>
              {incident.events.length === 0 ? (
                <p className="text-sm text-muted-foreground">还没有事件。认领或评论后会出现在这里。</p>
              ) : (
                <ol className="space-y-2">
                  {incident.events.map((event) => (
                    <li key={event.id} className="border-l border-border px-3 py-1.5">
                      <p className="text-sm">
                        {eventLabel(event.action, locale)}
                        {event.action === "comment" && commentBody(event) ? `：${commentBody(event)}` : ""}
                      </p>
                      <p className="font-data text-xs text-muted-foreground">{formatShanghai(event.created_at)}</p>
                    </li>
                  ))}
                </ol>
              )}
            </section>
            )}
            {layout === "page" && tab === "timeline" ? null : (
            <section className="space-y-2">
              <h3 className="text-sm font-medium">关联告警</h3>
              {incident.alerts.length === 0 ? (
                <p className="text-sm text-muted-foreground">没有关联告警。若这是手工故障，可继续在时间线里处理。</p>
              ) : (
                <ul className="space-y-2">
                  {groupAlerts(incident.alerts).map(([fingerprint, alerts]) => (
                    <li key={fingerprint} className="rounded-md border border-border px-3 py-2">
                      <p className="text-sm">{alerts[0]?.title}</p>
                      <p className="font-data text-xs text-muted-foreground">
                        {alerts[0]?.severity} · {alertStatusLabel(alerts[0]?.status ?? "", locale)} · {fingerprint}
                        {alerts[0]?.integration_name ? ` · ${alerts[0].integration_name}` : ""}
                        {alerts.length > 1 ? ` · ${alerts.length} 条` : ""}
                      </p>
                    </li>
                  ))}
                </ul>
              )}
            </section>
            )}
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
                <Label htmlFor={`incident-comment-${incidentId}`}>写下处理记录</Label>
                <Textarea
                  id={`incident-comment-${incidentId}`}
                  value={comment}
                  onChange={(event) => setComment(event.target.value)}
                  placeholder="记录已做的排查或下一步"
                />
                <Button type="submit" disabled={!comment.trim() || mutations.comment.isPending}>
                  提交评论
                </Button>
              </form>
            </section>
          </div>
        </>
      ) : null}
      {!detailQuery.isError && !detailQuery.isLoading && !incident ? (
        <StatusNotice title="找不到这条故障" nextStep="回到列表刷新后再打开，或确认故障是否已被关闭。" />
      ) : null}
      {detailQuery.isError ? (
        <Button type="button" variant="outline" onClick={() => detailQuery.refetch()}>
          重试
        </Button>
      ) : null}
    </div>
  );
}

/** 现场页顶部摘要：级别、状态、服务、处理人、持续时长。 */
function IncidentSummary({
  incident,
  serviceName,
  assigneeName,
  showPageLink,
}: {
  incident: IncidentDetail;
  serviceName?: string;
  assigneeName: string;
  showPageLink: boolean;
}) {
  const { locale } = useLocale();
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        {incident.severity === "P1" || incident.severity === "P2" || incident.severity === "P3" ? (
          <SeverityBadge severity={incident.severity} />
        ) : null}
        {incident.status === "Triggered" ? (
          <UnackedBadge />
        ) : incident.status === "Resolved" ? (
          <StatusPill status={incident.status} />
        ) : (
          <span className="inline-flex rounded-full border border-white/10 bg-white/5 px-2 py-0.5 text-[11px] text-muted-foreground">
            {statusLabel(incident.status, locale)}
          </span>
        )}
        {incidentAttentionLabels(incident, locale).map((label) => (
          <span key={label} className="text-xs text-muted-foreground">
            {label}
          </span>
        ))}
        {incident.occurrence_count && incident.occurrence_count > 1 ? (
          <span className="font-data text-xs text-muted-foreground">重复 {incident.occurrence_count}</span>
        ) : null}
      </div>
      {showPageLink ? (
        <Link className="text-[13px] text-muted-foreground hover:text-foreground" to={`/incidents/${incident.id}`}>
          打开处理现场
        </Link>
      ) : null}
      {incident.fingerprint?.startsWith("monitor:") ? (
        <Link className="text-[13px] text-muted-foreground hover:text-foreground" to={`/monitors?monitor=${encodeURIComponent(incident.fingerprint.split(":")[1] ?? "")}`}>
          {tx(locale, "查看对应检查项", "Open related check")}
        </Link>
      ) : null}
      <dl className="grid grid-cols-2 gap-3 text-sm">
        <div>
          <dt className="text-muted-foreground">故障 ID</dt>
          <dd className="truncate font-data text-xs tabular-nums">{incident.id}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">指纹</dt>
          <dd className="truncate font-data text-xs tabular-nums">{incident.fingerprint ?? "—"}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">服务</dt>
          <dd className="font-data text-[13px]">{serviceName ?? incident.service_id ?? "—"}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">处理人</dt>
          <dd>{assigneeName}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">持续</dt>
          <dd className="font-data">{incidentDuration(incident.created_at, incident.resolved_at)}</dd>
        </div>
        <div>
          <dt className="text-muted-foreground">创建</dt>
          <dd className="font-data">{formatShanghai(incident.created_at)}</dd>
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
    </div>
  );
}

/** 认领、延时、关闭和转交。按钮是否出现由状态机决定，提交时带 version。 */
function IncidentActions({
  incident,
  mutations,
  usersQuery,
  schedulesQuery,
  assigneeId,
  scheduleId,
  onAssigneeId,
  onScheduleId,
}: {
  incident: IncidentDetail;
  mutations: ReturnType<typeof useIncidentMutations>;
  usersQuery: ReturnType<typeof useUsersQuery>;
  schedulesQuery: ReturnType<typeof useSchedulesQuery>;
  assigneeId: string;
  scheduleId: string;
  onAssigneeId: (id: string) => void;
  onScheduleId: (id: string) => void;
}) {
  const { locale, t } = useLocale();
  return (
    <>
      <div className="flex flex-wrap gap-2">
        {canAck(incident.status) ? (
          <Button type="button" onClick={() => mutations.ack.mutate(incident)}>
            {t("ack")}
          </Button>
        ) : null}
        {canUnack(incident.status) ? (
          <Button type="button" variant="outline" onClick={() => mutations.unack.mutate(incident)}>
            {t("unack")}
          </Button>
        ) : null}
        {canSnooze(incident.status)
          ? snoozeDurations.map((minutes) => (
              <Button
                key={minutes}
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => mutations.snooze.mutate({ incident, duration_minutes: minutes })}
              >
                {tx(locale, `延时 ${minutes} 分钟`, `Snooze ${minutes} min`)}
              </Button>
            ))
          : null}
        {canResolve(incident.status) ? (
          <Button type="button" variant="outline" onClick={() => mutations.resolve.mutate(incident)}>
            {t("resolve")}
          </Button>
        ) : null}
      </div>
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
              onChange={(event) => onAssigneeId(event.target.value)}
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
            onChange={(event) => onScheduleId(event.target.value)}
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
    </>
  );
}
