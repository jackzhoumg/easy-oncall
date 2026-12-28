import { useMemo, useState, type FormEvent } from "react";
import { emptyCopy, errorCopy, forbiddenCopy, StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useMeQuery } from "@/features/incidents/queries";
import {
  useChannelOptionsQuery,
  useEscalationPoliciesQuery,
  useOverridesQuery,
  usePolicyMutations,
  useScheduleListQuery,
  useScheduleMutations,
  useScheduleOnCallQuery,
  useScheduleUsersQuery,
  useTeamsQuery,
} from "@/features/schedules/queries";
import { buildTimelineSlots } from "@/features/schedules/rotation";
import type { EscalationPolicy, EscalationStep, ScheduleDetail, ScheduleOverride } from "@/features/schedules/types";
import { WeekTimeline, type TimelineSlot } from "@/features/schedules/week-timeline";
import { ApiError } from "@/lib/api";
import { formatShanghai, fromShanghaiInput, nextShanghaiDays, toShanghaiInput } from "@/lib/time";

const selectClass = "h-8 rounded-lg border border-input bg-background px-2 text-sm";

function pageError(error: unknown, loadTitle: string, loadNext: string) {
  if (error instanceof ApiError && error.kind === "unauthorized") {
    return { title: "登录已失效", nextStep: "重新登录后再查看排班。" };
  }
  if (error instanceof ApiError && error.kind === "forbidden") {
    return { title: "没有权限", nextStep: forbiddenCopy.generic };
  }
  return { title: loadTitle, nextStep: loadNext };
}

function rotationLabel(schedule: ScheduleDetail) {
  if (schedule.rotation === "daily") return "按天轮转";
  if (schedule.rotation === "weekly") return "按周轮转";
  return `每 ${schedule.interval_hours ?? "?"} 小时轮转`;
}

function emptyStep(): EscalationStep {
  return { step_order: 1, wait_seconds: 300, target_type: "schedule", target_id: "" };
}

export function SchedulesPage() {
  const meQuery = useMeQuery();
  const usersQuery = useScheduleUsersQuery();
  const schedulesQuery = useScheduleListQuery();
  const policiesQuery = useEscalationPoliciesQuery();
  const teamsQuery = useTeamsQuery();
  const channelsQuery = useChannelOptionsQuery();
  const mutations = useScheduleMutations();
  const policyMutations = usePolicyMutations();
  const isAdmin = meQuery.data?.role === "admin";
  const days = useMemo(() => nextShanghaiDays(14), []);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const schedules = schedulesQuery.data?.items ?? [];
  const activeId = selectedId && schedules.some((item) => item.id === selectedId) ? selectedId : (schedules[0]?.id ?? null);
  const selected = schedules.find((item) => item.id === activeId) ?? null;
  const overridesQuery = useOverridesQuery(activeId ?? undefined);
  const oncallQuery = useScheduleOnCallQuery(activeId ?? undefined);

  const usersById = useMemo(() => {
    const map = new Map<string, string>();
    for (const user of usersQuery.data?.items ?? []) {
      map.set(user.id, user.display_name);
    }
    return map;
  }, [usersQuery.data]);

  const slots = useMemo(() => {
    if (!selected) return [];
    return buildTimelineSlots(selected, overridesQuery.data ?? [], days, (userId) => usersById.get(userId) ?? userId);
  }, [days, overridesQuery.data, selected, usersById]);

  const [scheduleForm, setScheduleForm] = useState({
    name: "",
    rotation: "daily" as ScheduleDetail["rotation"],
    interval_hours: "8",
    starts_at: toShanghaiInput(new Date().toISOString()),
    participants: [] as string[],
  });
  const [editingSchedule, setEditingSchedule] = useState(false);
  const [overrideDraft, setOverrideDraft] = useState<{
    user_id: string;
    starts_at: string;
    ends_at: string;
    override?: ScheduleOverride;
  } | null>(null);
  const [policyForm, setPolicyForm] = useState({
    id: "",
    name: "",
    ack_timeout_seconds: "1800",
    ack_escalate_seconds: "900",
    loop_last_level: true,
    app_channel_id: "",
    group_channel_id: "",
    steps: [emptyStep()] as EscalationStep[],
  });

  function fillScheduleForm(schedule: ScheduleDetail) {
    setScheduleForm({
      name: schedule.name,
      rotation: schedule.rotation,
      interval_hours: String(schedule.interval_hours ?? 8),
      starts_at: toShanghaiInput(schedule.starts_at),
      participants: schedule.participants,
    });
    setEditingSchedule(true);
  }

  function resetScheduleForm() {
    setScheduleForm({
      name: "",
      rotation: "daily",
      interval_hours: "8",
      starts_at: toShanghaiInput(new Date().toISOString()),
      participants: [],
    });
    setEditingSchedule(false);
  }

  async function submitSchedule(event: FormEvent) {
    event.preventDefault();
    const body = {
      name: scheduleForm.name.trim(),
      rotation: scheduleForm.rotation,
      interval_hours: scheduleForm.rotation === "hours" ? Number(scheduleForm.interval_hours) : undefined,
      participants: scheduleForm.participants,
      starts_at: fromShanghaiInput(scheduleForm.starts_at),
    };
    if (editingSchedule && selected) {
      await mutations.updateSchedule.mutateAsync({ id: selected.id, body });
    } else {
      const created = await mutations.createSchedule.mutateAsync(body);
      setSelectedId(created.id);
    }
    resetScheduleForm();
  }

  function openOverride(slot: TimelineSlot) {
    if (!isAdmin) return;
    const match = (overridesQuery.data ?? []).find(
      (item) => item.starts_at === slot.start || (new Date(item.starts_at).toISOString() === slot.start && slot.override),
    );
    setOverrideDraft({
      user_id: match?.user_id ?? usersQuery.data?.items[0]?.id ?? "",
      starts_at: toShanghaiInput(slot.start),
      ends_at: toShanghaiInput(slot.end),
      override: match,
    });
  }

  async function submitOverride(event: FormEvent) {
    event.preventDefault();
    if (!selected || !overrideDraft) return;
    const body = {
      user_id: overrideDraft.user_id,
      starts_at: fromShanghaiInput(overrideDraft.starts_at),
      ends_at: fromShanghaiInput(overrideDraft.ends_at),
    };
    if (overrideDraft.override) {
      await mutations.updateOverride.mutateAsync({
        scheduleId: selected.id,
        overrideId: overrideDraft.override.id,
        body,
      });
    } else {
      await mutations.createOverride.mutateAsync({ scheduleId: selected.id, body });
    }
    setOverrideDraft(null);
  }

  function fillPolicy(policy: EscalationPolicy) {
    setPolicyForm({
      id: policy.id,
      name: policy.name,
      ack_timeout_seconds: String(policy.ack_timeout_seconds),
      ack_escalate_seconds: String(policy.ack_escalate_seconds),
      loop_last_level: policy.loop_last_level,
      app_channel_id: policy.app_channel_id ?? "",
      group_channel_id: policy.group_channel_id ?? "",
      steps: policy.steps.length > 0 ? policy.steps : [emptyStep()],
    });
  }

  async function submitPolicy(event: FormEvent) {
    event.preventDefault();
    const body = {
      name: policyForm.name.trim(),
      ack_timeout_seconds: Number(policyForm.ack_timeout_seconds),
      ack_escalate_seconds: Number(policyForm.ack_escalate_seconds),
      loop_last_level: policyForm.loop_last_level,
      app_channel_id: policyForm.app_channel_id,
      group_channel_id: policyForm.group_channel_id,
      steps: policyForm.steps.map((step, index) => ({
        step_order: index + 1,
        wait_seconds: Number(step.wait_seconds) || 300,
        target_type: step.target_type,
        target_id: step.target_id,
      })),
    };
    if (policyForm.id) {
      await policyMutations.updatePolicy.mutateAsync({ id: policyForm.id, body });
    } else {
      await policyMutations.createPolicy.mutateAsync(body);
    }
    setPolicyForm({
      id: "",
      name: "",
      ack_timeout_seconds: "1800",
      ack_escalate_seconds: "900",
      loop_last_level: true,
      app_channel_id: "",
      group_channel_id: "",
      steps: [emptyStep()],
    });
  }

  const loadError = schedulesQuery.error ?? usersQuery.error;
  const oncallName = oncallQuery.data?.user_id ? (usersById.get(oncallQuery.data.user_id) ?? oncallQuery.data.user_id) : null;
  const actionFailed =
    mutations.createSchedule.isError ||
    mutations.updateSchedule.isError ||
    mutations.deleteSchedule.isError ||
    mutations.createOverride.isError ||
    mutations.updateOverride.isError ||
    mutations.deleteOverride.isError ||
    policyMutations.createPolicy.isError ||
    policyMutations.updatePolicy.isError ||
    policyMutations.deletePolicy.isError;

  return (
    <section className="space-y-5">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold">排班</h1>
          <p className="mt-1 text-sm text-muted-foreground">
            周时间轴覆盖未来 14 天。点击某一段即可做临时覆盖。编辑以桌面为主。
          </p>
        </div>
        <p className="font-data text-sm text-muted-foreground">Asia/Shanghai</p>
      </div>

      {meQuery.isLoading || schedulesQuery.isLoading ? (
        <p className="text-sm text-muted-foreground">正在加载排班</p>
      ) : null}

      {loadError ? (
        <div className="space-y-2">
          <StatusNotice {...pageError(loadError, "排班加载失败", errorCopy.schedules)} />
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              void schedulesQuery.refetch();
              void usersQuery.refetch();
            }}
          >
            重试
          </Button>
        </div>
      ) : null}

      {actionFailed ? (
        <StatusNotice title="排班保存失败" nextStep="检查填写内容后重试。若提示冲突，先解除升级策略引用再删除。" />
      ) : null}

      {!loadError && !schedulesQuery.isLoading && schedules.length === 0 ? (
        <StatusNotice title="空列表" nextStep={emptyCopy.schedules} />
      ) : null}

      {schedules.length > 0 ? (
        <div className="flex flex-wrap gap-2">
          {schedules.map((schedule) => (
            <Button
              key={schedule.id}
              type="button"
              variant={schedule.id === activeId ? "default" : "outline"}
              onClick={() => setSelectedId(schedule.id)}
            >
              {schedule.name}
            </Button>
          ))}
        </div>
      ) : null}

      {selected ? (
        <div className="space-y-4">
          <div className="border border-border bg-card px-4 py-3">
            <p className="text-xs text-muted-foreground">当前值班人</p>
            {oncallQuery.isLoading ? (
              <p className="mt-1 text-sm text-muted-foreground">正在读取值班人</p>
            ) : oncallQuery.isError && oncallQuery.error instanceof ApiError && oncallQuery.error.status === 400 ? (
              <StatusNotice
                title="当前没有值班人"
                nextStep="排班已存在，但此刻算不出值班人。请管理员检查参与人和开始时间。"
              />
            ) : oncallQuery.isError ? (
              <StatusNotice title="值班人加载失败" nextStep={errorCopy.oncall} />
            ) : (
              <p className="mt-1 text-lg font-semibold">{oncallName ?? "—"}</p>
            )}
            <p className="mt-2 font-data text-xs text-muted-foreground">
              {rotationLabel(selected)} · 开始 {formatShanghai(selected.starts_at)}
            </p>
          </div>

          {overridesQuery.isError ? (
            <StatusNotice title="覆盖列表加载失败" nextStep="检查网络后重试，时间轴仍可按轮转规则查看。" />
          ) : (
            <WeekTimeline days={days} slots={slots} onSelect={isAdmin ? openOverride : undefined} />
          )}

          {!isAdmin ? (
            <StatusNotice title="只读排班" nextStep="排班由管理员维护。需要改值班或临时覆盖时，请联系管理员。" />
          ) : null}

          <div className="space-y-2">
            <h2 className="text-base font-semibold">临时覆盖</h2>
            {(overridesQuery.data ?? []).length === 0 ? (
              <StatusNotice title="还没有覆盖" nextStep="点击时间轴上的某一段，指定替班人和时间窗口。" />
            ) : (
              <ul className="divide-y divide-border border border-border bg-card">
                {(overridesQuery.data ?? []).map((item) => {
                  const ended = new Date(item.ends_at).getTime() <= Date.now();
                  return (
                    <li key={item.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm">
                      <div>
                        <p>{usersById.get(item.user_id) ?? item.user_id}</p>
                        <p className="font-data text-xs text-muted-foreground">
                          {formatShanghai(item.starts_at)} – {formatShanghai(item.ends_at)}
                          {ended ? " · 已结束，只读" : ""}
                        </p>
                      </div>
                      {isAdmin && !ended ? (
                        <div className="flex gap-2">
                          <Button
                            type="button"
                            variant="outline"
                            onClick={() =>
                              setOverrideDraft({
                                user_id: item.user_id,
                                starts_at: toShanghaiInput(item.starts_at),
                                ends_at: toShanghaiInput(item.ends_at),
                                override: item,
                              })
                            }
                          >
                            修改
                          </Button>
                          <Button
                            type="button"
                            variant="destructive"
                            onClick={() =>
                              void mutations.deleteOverride.mutateAsync({ scheduleId: selected.id, overrideId: item.id })
                            }
                          >
                            删除
                          </Button>
                        </div>
                      ) : null}
                    </li>
                  );
                })}
              </ul>
            )}
          </div>
        </div>
      ) : null}

      {overrideDraft && selected ? (
        <form className="space-y-3 border border-border bg-card p-4" onSubmit={(event) => void submitOverride(event)}>
          <h2 className="text-base font-semibold">{overrideDraft.override ? "修改临时覆盖" : "新建临时覆盖"}</h2>
          <div className="grid gap-3 md:grid-cols-3">
            <label className="space-y-1 text-sm">
              替班人
              <select
                className={`${selectClass} w-full`}
                value={overrideDraft.user_id}
                onChange={(event) => setOverrideDraft({ ...overrideDraft, user_id: event.target.value })}
              >
                {(usersQuery.data?.items ?? []).map((user) => (
                  <option key={user.id} value={user.id}>
                    {user.display_name}
                  </option>
                ))}
              </select>
            </label>
            <label className="space-y-1 text-sm">
              开始
              <Input
                type="datetime-local"
                className="font-data"
                value={overrideDraft.starts_at}
                onChange={(event) => setOverrideDraft({ ...overrideDraft, starts_at: event.target.value })}
              />
            </label>
            <label className="space-y-1 text-sm">
              结束
              <Input
                type="datetime-local"
                className="font-data"
                value={overrideDraft.ends_at}
                onChange={(event) => setOverrideDraft({ ...overrideDraft, ends_at: event.target.value })}
              />
            </label>
          </div>
          <div className="flex gap-2">
            <Button type="submit">保存覆盖</Button>
            <Button type="button" variant="outline" onClick={() => setOverrideDraft(null)}>
              取消
            </Button>
          </div>
        </form>
      ) : null}

      {isAdmin ? (
        <form className="space-y-3 border border-border bg-card p-4" onSubmit={(event) => void submitSchedule(event)}>
          <h2 className="text-base font-semibold">{editingSchedule ? "编辑排班" : "创建排班"}</h2>
          <div className="grid gap-3 md:grid-cols-2">
            <div className="space-y-1">
              <Label htmlFor="schedule-name">名称</Label>
              <Input
                id="schedule-name"
                value={scheduleForm.name}
                onChange={(event) => setScheduleForm({ ...scheduleForm, name: event.target.value })}
                required
              />
            </div>
            <label className="space-y-1 text-sm">
              轮转
              <select
                className={`${selectClass} w-full`}
                value={scheduleForm.rotation}
                onChange={(event) =>
                  setScheduleForm({ ...scheduleForm, rotation: event.target.value as ScheduleDetail["rotation"] })
                }
              >
                <option value="daily">按天</option>
                <option value="weekly">按周</option>
                <option value="hours">按小时</option>
              </select>
            </label>
            {scheduleForm.rotation === "hours" ? (
              <div className="space-y-1">
                <Label htmlFor="interval-hours">间隔小时</Label>
                <Input
                  id="interval-hours"
                  className="font-data"
                  type="number"
                  min={1}
                  value={scheduleForm.interval_hours}
                  onChange={(event) => setScheduleForm({ ...scheduleForm, interval_hours: event.target.value })}
                />
              </div>
            ) : null}
            <div className="space-y-1">
              <Label htmlFor="starts-at">开始时间</Label>
              <Input
                id="starts-at"
                className="font-data"
                type="datetime-local"
                value={scheduleForm.starts_at}
                onChange={(event) => setScheduleForm({ ...scheduleForm, starts_at: event.target.value })}
                required
              />
            </div>
          </div>
          <fieldset className="space-y-2">
            <legend className="text-sm font-medium">参与人</legend>
            <div className="flex flex-wrap gap-3">
              {(usersQuery.data?.items ?? []).map((user) => (
                <label key={user.id} className="flex items-center gap-2 text-sm">
                  <input
                    type="checkbox"
                    checked={scheduleForm.participants.includes(user.id)}
                    onChange={(event) => {
                      const next = event.target.checked
                        ? [...scheduleForm.participants, user.id]
                        : scheduleForm.participants.filter((id) => id !== user.id);
                      setScheduleForm({ ...scheduleForm, participants: next });
                    }}
                  />
                  {user.display_name}
                </label>
              ))}
            </div>
          </fieldset>
          <div className="flex flex-wrap gap-2">
            <Button type="submit">{editingSchedule ? "保存排班" : "创建排班"}</Button>
            {selected ? (
              <Button type="button" variant="outline" onClick={() => fillScheduleForm(selected)}>
                编辑当前排班
              </Button>
            ) : null}
            {editingSchedule ? (
              <Button type="button" variant="outline" onClick={resetScheduleForm}>
                取消编辑
              </Button>
            ) : null}
            {selected ? (
              <Button
                type="button"
                variant="destructive"
                onClick={() => void mutations.deleteSchedule.mutateAsync(selected.id)}
              >
                删除当前排班
              </Button>
            ) : null}
          </div>
        </form>
      ) : null}

      <section className="space-y-3">
        <h2 className="text-base font-semibold">升级策略</h2>
        {policiesQuery.isError ? (
          <StatusNotice title="升级策略加载失败" nextStep="检查网络后重试，或请管理员确认策略接口可用。" />
        ) : null}
        {(policiesQuery.data?.items ?? []).length === 0 && !policiesQuery.isError ? (
          <StatusNotice title="还没有升级策略" nextStep="请管理员创建至少一级策略，再把它绑到服务上。" />
        ) : (
          <ul className="divide-y divide-border border border-border bg-card">
            {(policiesQuery.data?.items ?? []).map((policy) => (
              <li key={policy.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm">
                <div>
                  <p className="font-medium">{policy.name}</p>
                  <p className="font-data text-xs text-muted-foreground">
                    {policy.steps.length} 级 · 认领超时 {policy.ack_timeout_seconds}s · 再升级 {policy.ack_escalate_seconds}s
                  </p>
                </div>
                {isAdmin ? (
                  <div className="flex gap-2">
                    <Button type="button" variant="outline" onClick={() => fillPolicy(policy)}>
                      编辑
                    </Button>
                    <Button
                      type="button"
                      variant="destructive"
                      onClick={() => void policyMutations.deletePolicy.mutateAsync(policy.id)}
                    >
                      删除
                    </Button>
                  </div>
                ) : null}
              </li>
            ))}
          </ul>
        )}

        {isAdmin ? (
          <form className="space-y-3 border border-border bg-card p-4" onSubmit={(event) => void submitPolicy(event)}>
            <h3 className="text-sm font-semibold">{policyForm.id ? "编辑升级策略" : "创建升级策略"}</h3>
            <div className="grid gap-3 md:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor="policy-name">名称</Label>
                <Input
                  id="policy-name"
                  value={policyForm.name}
                  onChange={(event) => setPolicyForm({ ...policyForm, name: event.target.value })}
                  required
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="ack-timeout">认领超时秒</Label>
                <Input
                  id="ack-timeout"
                  className="font-data"
                  type="number"
                  value={policyForm.ack_timeout_seconds}
                  onChange={(event) => setPolicyForm({ ...policyForm, ack_timeout_seconds: event.target.value })}
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor="ack-escalate">认领后再升级秒</Label>
                <Input
                  id="ack-escalate"
                  className="font-data"
                  type="number"
                  value={policyForm.ack_escalate_seconds}
                  onChange={(event) => setPolicyForm({ ...policyForm, ack_escalate_seconds: event.target.value })}
                />
              </div>
              <label className="flex items-center gap-2 text-sm">
                <input
                  type="checkbox"
                  checked={policyForm.loop_last_level}
                  onChange={(event) => setPolicyForm({ ...policyForm, loop_last_level: event.target.checked })}
                />
                最后一级后再跑一轮
              </label>
              <label className="space-y-1 text-sm">
                应用渠道
                <select
                  className={`${selectClass} w-full`}
                  value={policyForm.app_channel_id}
                  onChange={(event) => setPolicyForm({ ...policyForm, app_channel_id: event.target.value })}
                >
                  <option value="">不使用</option>
                  {(channelsQuery.data?.items ?? [])
                    .filter((channel) => channel.type === "wecom_app" || channel.type === "feishu_app")
                    .map((channel) => (
                      <option key={channel.id} value={channel.id}>
                        {channel.name}
                      </option>
                    ))}
                </select>
              </label>
              <label className="space-y-1 text-sm">
                群渠道
                <select
                  className={`${selectClass} w-full`}
                  value={policyForm.group_channel_id}
                  onChange={(event) => setPolicyForm({ ...policyForm, group_channel_id: event.target.value })}
                >
                  <option value="">不使用</option>
                  {(channelsQuery.data?.items ?? [])
                    .filter((channel) => channel.type === "wecom_bot" || channel.type === "feishu_bot")
                    .map((channel) => (
                      <option key={channel.id} value={channel.id}>
                        {channel.name}
                      </option>
                    ))}
                </select>
              </label>
            </div>
            <div className="space-y-2">
              {policyForm.steps.map((step, index) => (
                <div key={index} className="grid gap-2 md:grid-cols-4">
                  <label className="space-y-1 text-sm">
                    对象类型
                    <select
                      className={`${selectClass} w-full`}
                      value={step.target_type}
                      onChange={(event) => {
                        const steps = [...policyForm.steps];
                        steps[index] = { ...step, target_type: event.target.value as EscalationStep["target_type"], target_id: "" };
                        setPolicyForm({ ...policyForm, steps });
                      }}
                    >
                      <option value="schedule">排班</option>
                      <option value="user">用户</option>
                      <option value="team">团队</option>
                    </select>
                  </label>
                  <label className="space-y-1 text-sm">
                    对象
                    <select
                      className={`${selectClass} w-full`}
                      value={step.target_id}
                      onChange={(event) => {
                        const steps = [...policyForm.steps];
                        steps[index] = { ...step, target_id: event.target.value };
                        setPolicyForm({ ...policyForm, steps });
                      }}
                      required
                    >
                      <option value="">选择</option>
                      {step.target_type === "schedule"
                        ? schedules.map((schedule) => (
                            <option key={schedule.id} value={schedule.id}>
                              {schedule.name}
                            </option>
                          ))
                        : null}
                      {step.target_type === "user"
                        ? (usersQuery.data?.items ?? []).map((user) => (
                            <option key={user.id} value={user.id}>
                              {user.display_name}
                            </option>
                          ))
                        : null}
                      {step.target_type === "team"
                        ? (teamsQuery.data?.items ?? []).map((team) => (
                            <option key={team.id} value={team.id}>
                              {team.name}
                            </option>
                          ))
                        : null}
                    </select>
                  </label>
                  <label className="space-y-1 text-sm">
                    等待秒
                    <Input
                      className="font-data"
                      type="number"
                      value={step.wait_seconds}
                      onChange={(event) => {
                        const steps = [...policyForm.steps];
                        steps[index] = { ...step, wait_seconds: Number(event.target.value) };
                        setPolicyForm({ ...policyForm, steps });
                      }}
                    />
                  </label>
                  <div className="flex items-end">
                    <Button
                      type="button"
                      variant="outline"
                      onClick={() =>
                        setPolicyForm({
                          ...policyForm,
                          steps: policyForm.steps.filter((_, stepIndex) => stepIndex !== index),
                        })
                      }
                      disabled={policyForm.steps.length <= 1}
                    >
                      删除级别
                    </Button>
                  </div>
                </div>
              ))}
              <Button
                type="button"
                variant="outline"
                onClick={() =>
                  setPolicyForm({
                    ...policyForm,
                    steps: [...policyForm.steps, { ...emptyStep(), step_order: policyForm.steps.length + 1 }],
                  })
                }
              >
                增加一级
              </Button>
            </div>
            <div className="flex gap-2">
              <Button type="submit">{policyForm.id ? "保存策略" : "创建策略"}</Button>
              {policyForm.id ? (
                <Button
                  type="button"
                  variant="outline"
                  onClick={() =>
                    setPolicyForm({
                      id: "",
                      name: "",
                      ack_timeout_seconds: "1800",
                      ack_escalate_seconds: "900",
                      loop_last_level: true,
                      app_channel_id: "",
                      group_channel_id: "",
                      steps: [emptyStep()],
                    })
                  }
                >
                  取消编辑
                </Button>
              ) : null}
            </div>
          </form>
        ) : null}
      </section>
    </section>
  );
}
