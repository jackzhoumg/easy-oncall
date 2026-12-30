import { useEffect, useMemo, useState, type FormEvent } from "react";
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
  useScheduleLayersQuery,
  useScheduleListQuery,
  useScheduleMutations,
  useScheduleOnCallQuery,
  useScheduleUsersQuery,
  useTeamMutations,
  useTeamsQuery,
} from "@/features/schedules/queries";
import { MonthTimeline } from "@/features/schedules/month-timeline";
import { buildTimelineSlots } from "@/features/schedules/rotation";
import type { EscalationPolicy, EscalationStep, ScheduleDetail, ScheduleOverride, TeamItem } from "@/features/schedules/types";
import { WeekTimeline, type TimelineSlot } from "@/features/schedules/week-timeline";
import { ApiError } from "@/lib/api";
import { useLocale } from "@/lib/i18n";
import {
  formatShanghai,
  fromShanghaiInput,
  nextShanghaiDays,
  shanghaiMonthDays,
  shanghaiMonthLabel,
  toShanghaiInput,
} from "@/lib/time";

const selectClass = "h-8 rounded-lg border border-input bg-background px-2 text-sm";
const weekdayBits = [
  { bit: 2, label: "一" },
  { bit: 4, label: "二" },
  { bit: 8, label: "三" },
  { bit: 16, label: "四" },
  { bit: 32, label: "五" },
  { bit: 64, label: "六" },
  { bit: 1, label: "日" },
];

/** 把排班页加载错误翻译成提示。401/403 和普通失败要分开说，方便值班人知道下一步。 */
function pageError(error: unknown, loadTitle: string, loadNext: string) {
  if (error instanceof ApiError && error.kind === "unauthorized") {
    return { title: "登录已失效", nextStep: "重新登录后再查看排班。" };
  }
  if (error instanceof ApiError && error.kind === "forbidden") {
    return { title: "没有权限", nextStep: forbiddenCopy.generic };
  }
  return { title: loadTitle, nextStep: loadNext };
}

/** 把轮转枚举翻成页面文案。按小时轮转时带上间隔，方便核对配置。 */
function rotationLabel(schedule: ScheduleDetail, locale: "zh" | "en" = "zh") {
  if (schedule.rotation === "daily") return locale === "en" ? "Daily rotation" : "按天轮转";
  if (schedule.rotation === "weekly") return locale === "en" ? "Weekly rotation" : "按周轮转";
  return locale === "en" ? `Every ${schedule.interval_hours ?? "?"} hours` : `每 ${schedule.interval_hours ?? "?"} 小时轮转`;
}

/** 升级策略至少保留一级，默认通知排班、等待 5 分钟。 */
function emptyStep(): EscalationStep {
  return { step_order: 1, wait_seconds: 300, target_type: "schedule", target_id: "" };
}

/** 覆盖窗口已过结束时间则视为历史，只读。 */
function overrideEnded(override: ScheduleOverride, now = Date.now()) {
  return new Date(override.ends_at).getTime() <= now;
}

function formatHandoffCountdown(handoffAt: string | undefined, now: number) {
  if (!handoffAt) return "—";
  const target = new Date(handoffAt).getTime();
  if (Number.isNaN(target)) return "—";
  const remain = Math.max(0, target - now);
  const hours = Math.floor(remain / 3_600_000);
  const minutes = Math.floor((remain % 3_600_000) / 60_000);
  const seconds = Math.floor((remain % 60_000) / 1000);
  return `${String(hours).padStart(2, "0")}:${String(minutes).padStart(2, "0")}:${String(seconds).padStart(2, "0")}`;
}

/** 两个时间段有交集：覆盖开始早于时段结束，且覆盖结束晚于时段开始。 */
function slotOverlapsOverride(slot: TimelineSlot, override: ScheduleOverride) {
  const slotStart = new Date(slot.start).getTime();
  const slotEnd = new Date(slot.end).getTime();
  const start = new Date(override.starts_at).getTime();
  const end = new Date(override.ends_at).getTime();
  return start < slotEnd && end > slotStart;
}

/** 从后往前找，后写入的覆盖优先，和后端“后写覆盖先匹配”的规则对齐。 */
function findOverrideForSlot(overrides: ScheduleOverride[], slot: TimelineSlot) {
  if (!slot.override) return undefined;
  for (let index = overrides.length - 1; index >= 0; index -= 1) {
    const item = overrides[index];
    if (slotOverlapsOverride(slot, item)) return item;
  }
  return undefined;
}

/** 给时间轴上的覆盖段打上 ended，已结束的段不能再点进去改。 */
function markEndedSlots(slots: TimelineSlot[], overrides: ScheduleOverride[]) {
  return slots.map((slot) => {
    const match = findOverrideForSlot(overrides, slot);
    if (!match) return slot;
    return { ...slot, ended: overrideEnded(match) };
  });
}

/**
 * 排班页：周/月时间轴、临时覆盖、团队、升级策略。
 * 时间一律按 Asia/Shanghai 展示和提交。非管理员只能看，不能改。
 */
export function SchedulesPage() {
  const { t, locale } = useLocale();
  // React Query：页面挂载时并行拉当前用户、名单、排班、策略、团队、渠道。
  // 写操作成功后由 mutations 里的 invalidateQueries 刷新这些缓存。
  const meQuery = useMeQuery();
  const usersQuery = useScheduleUsersQuery();
  const schedulesQuery = useScheduleListQuery();
  const policiesQuery = useEscalationPoliciesQuery();
  const teamsQuery = useTeamsQuery();
  const channelsQuery = useChannelOptionsQuery();
  const mutations = useScheduleMutations();
  const policyMutations = usePolicyMutations();
  const teamMutations = useTeamMutations();
  const isAdmin = meQuery.data?.role === "admin";
  const [view, setView] = useState<"week" | "month">("week");
  const [horizon, setHorizon] = useState<7 | 14>(7);
  const [tab, setTab] = useState<"schedule" | "teams" | "policies">("schedule");
  // 默认看未来 7 天；需要时再展开到 14 天。月视图仍看当月。
  const weekDays = useMemo(() => nextShanghaiDays(horizon), [horizon]);
  const monthDays = useMemo(() => shanghaiMonthDays(), []);
  const days = view === "month" ? monthDays : weekDays;
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const schedules = schedulesQuery.data?.items ?? [];
  // 选中的排班若已被删除，回落到列表第一张，避免时间轴对着空 id 发请求。
  const activeId = selectedId && schedules.some((item) => item.id === selectedId) ? selectedId : (schedules[0]?.id ?? null);
  const selected = schedules.find((item) => item.id === activeId) ?? null;
  // 覆盖和当前值班人依赖选中排班；没有 id 时 hooks 内部 enabled: false，不会打空路径。
  const overridesQuery = useOverridesQuery(activeId ?? undefined);
  const layersQuery = useScheduleLayersQuery(activeId ?? undefined);
  const oncallQuery = useScheduleOnCallQuery(activeId ?? undefined);

  // 用户 id → 显示名。时间轴、覆盖列表、团队成员都用这张表，避免到处写 find。
  const usersById = useMemo(() => {
    const map = new Map<string, string>();
    for (const user of usersQuery.data?.items ?? []) {
      map.set(user.id, user.display_name);
    }
    return map;
  }, [usersQuery.data]);

  // 数据流：排班规则 + 覆盖列表 + 当前视图日期 → 时间轴片段，再给已结束覆盖打上只读标记。
  const slots = useMemo(() => {
    if (!selected) return [];
    const built = buildTimelineSlots(
      selected,
      overridesQuery.data ?? [],
      days,
      (userId) => usersById.get(userId) ?? userId,
      layersQuery.data?.items ?? [],
    );
    return markEndedSlots(built, overridesQuery.data ?? []);
  }, [days, layersQuery.data, overridesQuery.data, selected, usersById]);

  const [scheduleForm, setScheduleForm] = useState({
    name: "",
    rotation: "daily" as ScheduleDetail["rotation"],
    interval_hours: "8",
    starts_at: toShanghaiInput(new Date().toISOString()),
    participants: [] as string[],
    weekday_mask: 127,
    handoff_notify: false,
  });
  const [editingSchedule, setEditingSchedule] = useState(false);
  const [editingScheduleId, setEditingScheduleId] = useState<string | null>(null);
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
    notify_delay_seconds: "0",
    message_template: "",
    steps: [emptyStep()] as EscalationStep[],
  });
  const [layerDraft, setLayerDraft] = useState({
    name: "白班",
    start_hour: "9",
    end_hour: "21",
  });
  const [overrideNotice, setOverrideNotice] = useState<string | null>(null);
  const [teamForm, setTeamForm] = useState({ id: "", name: "", member_ids: [] as string[] });
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, []);

  /** 把当前排班填进表单。starts_at 从 UTC ISO 转成上海本地 datetime-local 值。 */
  function fillScheduleForm(schedule: ScheduleDetail) {
    setScheduleForm({
      name: schedule.name,
      rotation: schedule.rotation,
      interval_hours: String(schedule.interval_hours ?? 8),
      starts_at: toShanghaiInput(schedule.starts_at),
      participants: schedule.participants,
      weekday_mask: schedule.weekday_mask && schedule.weekday_mask > 0 ? schedule.weekday_mask : 127,
      handoff_notify: Boolean(schedule.handoff_notify),
    });
    setEditingSchedule(true);
    setEditingScheduleId(schedule.id);
  }

  /** 清空排班表单，回到“创建”模式。 */
  function resetScheduleForm() {
    setScheduleForm({
      name: "",
      rotation: "daily",
      interval_hours: "8",
      starts_at: toShanghaiInput(new Date().toISOString()),
      participants: [],
      weekday_mask: 127,
      handoff_notify: false,
    });
    setEditingSchedule(false);
    setEditingScheduleId(null);
  }

  /** 切换排班时清掉编辑态和覆盖草稿，避免把上一张表的表单提交到新表上。 */
  function selectSchedule(id: string) {
    if (id === activeId) return;
    setSelectedId(id);
    resetScheduleForm();
    setOverrideDraft(null);
    setOverrideNotice(null);
  }

  /** 创建或更新排班。成功后 mutation 会 invalidate 排班/值班人/覆盖缓存。 */
  async function submitSchedule(event: FormEvent) {
    event.preventDefault();
    const body = {
      name: scheduleForm.name.trim(),
      rotation: scheduleForm.rotation,
      interval_hours: scheduleForm.rotation === "hours" ? Number(scheduleForm.interval_hours) : undefined,
      participants: scheduleForm.participants,
      // 表单里是上海本地时间，提交前转成 UTC ISO。
      starts_at: fromShanghaiInput(scheduleForm.starts_at),
      weekday_mask: scheduleForm.weekday_mask,
      handoff_notify: scheduleForm.handoff_notify,
    };
    if (editingSchedule && editingScheduleId) {
      await mutations.updateSchedule.mutateAsync({ id: editingScheduleId, body });
    } else {
      const created = await mutations.createSchedule.mutateAsync(body);
      setSelectedId(created.id);
    }
    resetScheduleForm();
  }

  /** 管理员点时间轴某一段：已结束覆盖只读；否则打开覆盖表单，时间预填该段窗口。 */
  function openOverride(slot: TimelineSlot) {
    if (!isAdmin) return;
    const match = findOverrideForSlot(overridesQuery.data ?? [], slot);
    if (match && overrideEnded(match)) {
      setOverrideDraft(null);
      setOverrideNotice("历史覆盖只读。已结束的覆盖不能修改，如需调整请新建一条覆盖。");
      return;
    }
    if (slot.ended) {
      setOverrideDraft(null);
      setOverrideNotice("历史覆盖只读。已结束的覆盖不能修改，如需调整请新建一条覆盖。");
      return;
    }
    setOverrideNotice(null);
    setOverrideDraft({
      user_id: match?.user_id ?? usersQuery.data?.items[0]?.id ?? "",
      starts_at: toShanghaiInput(match?.starts_at ?? slot.start),
      ends_at: toShanghaiInput(match?.ends_at ?? slot.end),
      override: match,
    });
  }

  /** 保存临时覆盖。datetime-local 按 Asia/Shanghai 理解，提交前转成 UTC ISO。 */
  async function submitOverride(event: FormEvent) {
    event.preventDefault();
    if (!selected || !overrideDraft) return;
    if (overrideDraft.override && overrideEnded(overrideDraft.override)) {
      setOverrideDraft(null);
      setOverrideNotice("历史覆盖只读。已结束的覆盖不能修改，如需调整请新建一条覆盖。");
      return;
    }
    const body = {
      user_id: overrideDraft.user_id,
      starts_at: fromShanghaiInput(overrideDraft.starts_at),
      ends_at: fromShanghaiInput(overrideDraft.ends_at),
    };
    try {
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
      setOverrideNotice(null);
    } catch (error) {
      // 409 表示后端也认为这条覆盖已结束，前端按只读处理。
      if (error instanceof ApiError && error.status === 409) {
        setOverrideDraft(null);
        setOverrideNotice("历史覆盖只读。已结束的覆盖不能修改，如需调整请新建一条覆盖。");
      }
    }
  }

  /** 把已有团队填进表单，进入编辑模式。 */
  function fillTeam(team: TeamItem) {
    setTeamForm({ id: team.id, name: team.name, member_ids: team.member_ids ?? [] });
  }

  /** 清空团队表单，回到创建模式。 */
  function resetTeamForm() {
    setTeamForm({ id: "", name: "", member_ids: [] });
  }

  /** 创建或更新团队。成员用勾选的用户 id 列表提交。 */
  async function submitTeam(event: FormEvent) {
    event.preventDefault();
    const body = { name: teamForm.name.trim(), member_ids: teamForm.member_ids };
    if (teamForm.id) {
      await teamMutations.updateTeam.mutateAsync({ id: teamForm.id, body });
    } else {
      await teamMutations.createTeam.mutateAsync(body);
    }
    resetTeamForm();
  }

  /** 把已有升级策略填进表单。秒数字段转成字符串，方便 number input 绑定。 */
  function fillPolicy(policy: EscalationPolicy) {
    setPolicyForm({
      id: policy.id,
      name: policy.name,
      ack_timeout_seconds: String(policy.ack_timeout_seconds),
      ack_escalate_seconds: String(policy.ack_escalate_seconds),
      loop_last_level: policy.loop_last_level,
      app_channel_id: policy.app_channel_id ?? "",
      group_channel_id: policy.group_channel_id ?? "",
      notify_delay_seconds: String(policy.notify_delay_seconds ?? 0),
      message_template: policy.message_template ?? "",
      steps: policy.steps.length > 0 ? policy.steps : [emptyStep()],
    });
  }

  /** 创建或更新升级策略。应用渠道走私聊，群渠道走群通知。 */
  async function submitPolicy(event: FormEvent) {
    event.preventDefault();
    const body = {
      name: policyForm.name.trim(),
      ack_timeout_seconds: Number(policyForm.ack_timeout_seconds),
      ack_escalate_seconds: Number(policyForm.ack_escalate_seconds),
      loop_last_level: policyForm.loop_last_level,
      app_channel_id: policyForm.app_channel_id,
      group_channel_id: policyForm.group_channel_id,
      notify_delay_seconds: Number(policyForm.notify_delay_seconds) || 0,
      message_template: policyForm.message_template.trim(),
      // 提交时按当前数组顺序重写 step_order，避免删除中间一级后序号出现空洞。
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
      notify_delay_seconds: "0",
      message_template: "",
      steps: [emptyStep()],
    });
  }

  // 排班和用户名单是时间轴的前置数据；任一失败都挡住主内容，并提供重试。
  const loadError = schedulesQuery.error ?? usersQuery.error;
  const oncallName = oncallQuery.data?.user_id ? (usersById.get(oncallQuery.data.user_id) ?? oncallQuery.data.user_id) : null;
  const nextOncallName = oncallQuery.data?.next_user_id
    ? (usersById.get(oncallQuery.data.next_user_id) ?? oncallQuery.data.next_user_id)
    : null;
  const actionFailed =
    mutations.createSchedule.isError ||
    mutations.updateSchedule.isError ||
    mutations.deleteSchedule.isError ||
    policyMutations.createPolicy.isError ||
    policyMutations.updatePolicy.isError ||
    policyMutations.deletePolicy.isError ||
    teamMutations.createTeam.isError ||
    teamMutations.updateTeam.isError ||
    teamMutations.deleteTeam.isError;
  const overrideSaveFailed =
    (mutations.createOverride.isError || mutations.updateOverride.isError || mutations.deleteOverride.isError) &&
    !overrideNotice;

  return (
    <section className="space-y-5">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-lg font-medium tracking-tight">{t("schedulesTitle")}</h1>
          <p className="mt-1 text-sm text-muted-foreground">{t("schedulesLead")}</p>
        </div>
        <p className="font-data text-sm text-muted-foreground">Asia/Shanghai</p>
      </div>
      <div className="flex flex-wrap gap-2">
        {[
          { id: "schedule", label: t("scheduleTab") },
          { id: "teams", label: t("teamsTab") },
          { id: "policies", label: t("policiesTab") },
        ].map((item) => (
          <Button
            key={item.id}
            type="button"
            variant={tab === item.id ? "secondary" : "ghost"}
            onClick={() => setTab(item.id as "schedule" | "teams" | "policies")}
          >
            {item.label}
          </Button>
        ))}
      </div>

      {tab === "schedule" && (meQuery.isLoading || schedulesQuery.isLoading) ? (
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

      {overrideNotice ? <StatusNotice title="历史覆盖只读" nextStep={overrideNotice} /> : null}

      {overrideSaveFailed ? (
        <StatusNotice title="覆盖保存失败" nextStep="检查替班人和时间窗口后重试。已结束的覆盖只读，请新建一条覆盖。" />
      ) : null}

      {actionFailed ? (
        <StatusNotice title="排班保存失败" nextStep="检查填写内容后重试。若提示冲突，先解除升级策略引用再删除。" />
      ) : null}

      {tab === "schedule" && !loadError && !schedulesQuery.isLoading && schedules.length === 0 ? (
        <StatusNotice title="空列表" nextStep={emptyCopy.schedules} />
      ) : null}

      {tab === "schedule" ? (
      <>
      {/* 排班切换：点名称选中一张表，下面的值班人、时间轴、覆盖都跟着换。 */}
      {schedules.length > 0 ? (
        <div className="flex flex-wrap gap-2">
          {schedules.map((schedule) => (
            <Button
              key={schedule.id}
              type="button"
              variant={schedule.id === activeId ? "default" : "outline"}
              onClick={() => selectSchedule(schedule.id)}
            >
              {schedule.name}
            </Button>
          ))}
        </div>
      ) : null}

      {selected ? (
        <div className="space-y-4">
          {/* 当前值班人来自后端 /oncall，不是前端自己按轮转算，保证和通知目标一致。 */}
          <div className="surface flex flex-wrap items-center justify-between gap-4 px-4 py-3">
            <div className="flex min-w-0 flex-wrap items-center gap-6">
              <div>
                <p className="text-[11px] text-muted-foreground">{t("schedulePrimary")}</p>
                {oncallQuery.isLoading ? (
                  <p className="mt-1 text-sm text-muted-foreground">{t("loadingOncall")}</p>
                ) : oncallQuery.isError && oncallQuery.error instanceof ApiError && oncallQuery.error.status === 400 ? (
                  <StatusNotice
                    title="当前没有值班人"
                    nextStep="排班已存在，但此刻算不出值班人。请管理员检查参与人和开始时间。"
                  />
                ) : oncallQuery.isError ? (
                  <StatusNotice title="值班人加载失败" nextStep={errorCopy.oncall} />
                ) : (
                  <p className="mt-1 text-[15px] font-medium">{oncallName ?? "—"}</p>
                )}
              </div>
              <div>
                <p className="text-[11px] text-muted-foreground">{t("scheduleSecondary")}</p>
                <p className="mt-1 text-[15px] font-medium">{nextOncallName ?? "—"}</p>
              </div>
              <div>
                <p className="text-[11px] text-muted-foreground">{t("scheduleHandoff")}</p>
                <p className="mt-1 font-data text-[15px] tabular-nums">{formatHandoffCountdown(oncallQuery.data?.handoff_at, now)}</p>
                <p className="mt-0.5 font-data text-[11px] tabular-nums text-muted-foreground">{formatShanghai(oncallQuery.data?.handoff_at)}</p>
              </div>
            </div>
            <div className="flex items-center gap-2">
              <p className="hidden font-data text-xs text-muted-foreground md:block">
                {oncallQuery.data?.override ? "临时代班中 · " : ""}
                {rotationLabel(selected, locale)}
              </p>
              {isAdmin ? (
                <Button
                  type="button"
                  variant="outline"
                  onClick={() =>
                    setOverrideDraft({
                      user_id: usersQuery.data?.items[0]?.id ?? "",
                      starts_at: toShanghaiInput(new Date().toISOString()),
                      ends_at: toShanghaiInput(oncallQuery.data?.handoff_at ?? new Date(Date.now() + 8 * 3600_000).toISOString()),
                    })
                  }
                >
                  {t("override")}
                </Button>
              ) : null}
            </div>
          </div>

          {/* 周视图默认 7 天，月视图看当月；slots 会按 days 重新切段。 */}
          <div className="flex flex-wrap gap-2">
            <Button type="button" variant={view === "week" ? "default" : "outline"} onClick={() => setView("week")}>
              {t("weekView")}
            </Button>
            <Button type="button" variant={view === "month" ? "default" : "outline"} onClick={() => setView("month")}>
              {t("monthView")}
            </Button>
            {view === "week" ? (
              <>
                <Button type="button" variant={horizon === 7 ? "secondary" : "ghost"} onClick={() => setHorizon(7)}>
                  {t("last7Days")}
                </Button>
                <Button type="button" variant={horizon === 14 ? "secondary" : "ghost"} onClick={() => setHorizon(14)}>
                  {t("last14Days")}
                </Button>
              </>
            ) : null}
          </div>

          {overridesQuery.isError ? (
            <StatusNotice title="覆盖列表加载失败" nextStep="检查网络后重试，时间轴仍可按轮转规则查看。" />
          ) : null}

          {/* 时间轴：管理员可点未结束的段做覆盖；非管理员 onSelect 为 undefined，只读。 */}
          {view === "month" ? (
            <MonthTimeline
              monthLabel={shanghaiMonthLabel()}
              days={monthDays}
              slots={slots}
              onSelect={isAdmin ? openOverride : undefined}
            />
          ) : (
            <WeekTimeline days={weekDays} slots={slots} onSelect={isAdmin ? openOverride : undefined} />
          )}

          {!isAdmin ? (
            <StatusNotice title="只读排班" nextStep="排班由管理员维护。需要改值班或临时代班时，请联系管理员。" />
          ) : null}

          {/* 覆盖列表：已结束的只能看；未结束的管理员可改可删。时间用 formatShanghai 展示。 */}
          <div className="space-y-2">
            <h2 className="text-sm font-medium">{t("overrides")}</h2>
            {(overridesQuery.data ?? []).length === 0 && !overridesQuery.isError ? (
              <StatusNotice title={t("noOverrides")} nextStep={t("noOverridesNext")} />
            ) : (
              <ul className="divide-y divide-border surface">
                {(overridesQuery.data ?? []).map((item) => {
                  const ended = overrideEnded(item);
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

      {/* 覆盖表单：datetime-local 填的是上海本地时间，submitOverride 再转 UTC。 */}
      {overrideDraft && selected ? (
        <form className="space-y-3 surface p-4" onSubmit={(event) => void submitOverride(event)}>
          <h2 className="text-sm font-medium">{overrideDraft.override ? "修改临时代班" : "新建临时代班"}</h2>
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

      {/* 排班表单仅管理员可见。参与人顺序即轮转顺序，勾选先后会影响谁先值班。 */}
      {isAdmin ? (
        <form className="space-y-3 surface p-4" onSubmit={(event) => void submitSchedule(event)}>
          <h2 className="text-sm font-medium">{editingSchedule ? "编辑排班" : "创建排班"}</h2>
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
          <fieldset className="space-y-2">
            <legend className="text-sm font-medium">值班日</legend>
            <div className="flex flex-wrap gap-3">
              {weekdayBits.map((day) => (
                <label key={day.bit} className="flex items-center gap-2 text-sm">
                  <input
                    type="checkbox"
                    checked={(scheduleForm.weekday_mask & day.bit) !== 0}
                    onChange={(event) => {
                      const next = event.target.checked
                        ? scheduleForm.weekday_mask | day.bit
                        : scheduleForm.weekday_mask & ~day.bit;
                      setScheduleForm({ ...scheduleForm, weekday_mask: next || 127 });
                    }}
                  />
                  周{day.label}
                </label>
              ))}
            </div>
          </fieldset>
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={scheduleForm.handoff_notify}
              onChange={(event) => setScheduleForm({ ...scheduleForm, handoff_notify: event.target.checked })}
            />
            交接时通知群渠道
          </label>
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

      {selected && isAdmin ? (
        <section className="space-y-3 surface p-4">
          <h2 className="text-sm font-medium">白班 / 夜班分层</h2>
          <p className="text-sm text-muted-foreground">小时按 Asia/Shanghai。夜班可写成 21 到 9，跨过午夜。没有命中任何分层的小时，退回整张排班。</p>
          {(layersQuery.data?.items ?? []).length === 0 ? (
            <p className="text-sm text-muted-foreground">还没有分层，当前整张排班全天生效。</p>
          ) : (
            <ul className="divide-y divide-border">
              {(layersQuery.data?.items ?? []).map((layer) => (
                <li key={layer.id ?? layer.name} className="px-3 py-2 text-sm">
                  {layer.name} · {layer.start_hour}:00–{layer.end_hour}:00
                </li>
              ))}
            </ul>
          )}
          <div className="grid gap-3 md:grid-cols-3">
            <label className="space-y-1 text-sm">
              分层名称
              <Input value={layerDraft.name} onChange={(event) => setLayerDraft({ ...layerDraft, name: event.target.value })} />
            </label>
            <label className="space-y-1 text-sm">
              开始小时
              <Input value={layerDraft.start_hour} onChange={(event) => setLayerDraft({ ...layerDraft, start_hour: event.target.value })} />
            </label>
            <label className="space-y-1 text-sm">
              结束小时
              <Input value={layerDraft.end_hour} onChange={(event) => setLayerDraft({ ...layerDraft, end_hour: event.target.value })} />
            </label>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              onClick={() => {
                if (!selected) return;
                const next = [
                  ...(layersQuery.data?.items ?? []).map((layer) => ({
                    name: layer.name,
                    rotation: layer.rotation,
                    interval_hours: layer.interval_hours,
                    participants: layer.participants,
                    starts_at: layer.starts_at,
                    start_hour: layer.start_hour,
                    end_hour: layer.end_hour,
                    weekday_mask: layer.weekday_mask || 127,
                  })),
                  {
                    name: layerDraft.name.trim() || "分层",
                    rotation: selected.rotation,
                    interval_hours: selected.interval_hours,
                    participants: selected.participants,
                    starts_at: selected.starts_at,
                    start_hour: Number(layerDraft.start_hour) || 0,
                    end_hour: Number(layerDraft.end_hour) || 24,
                    weekday_mask: selected.weekday_mask || 127,
                  },
                ];
                void mutations.saveLayers.mutateAsync({ scheduleId: selected.id, items: next });
              }}
            >
              添加分层
            </Button>
            {(layersQuery.data?.items ?? []).length > 0 ? (
              <Button
                type="button"
                variant="outline"
                onClick={() => selected && void mutations.saveLayers.mutateAsync({ scheduleId: selected.id, items: [] })}
              >
                清空分层
              </Button>
            ) : null}
          </div>
        </section>
      ) : null}
      </>
      ) : null}

      {/* 团队：升级策略可以把某一级指到团队，所以排班页也要能维护成员。 */}
      {tab === "teams" ? (
      <section className="space-y-3">
        <h2 className="text-sm font-medium">团队</h2>
        {teamsQuery.isLoading ? <p className="text-sm text-muted-foreground">正在加载团队</p> : null}
        {teamsQuery.isError ? (
          <StatusNotice title="团队加载失败" nextStep="检查网络后重试，或请管理员确认团队接口可用。" />
        ) : null}
        {(teamsQuery.data?.items ?? []).length === 0 && !teamsQuery.isLoading && !teamsQuery.isError ? (
          <StatusNotice title="还没有团队" nextStep={emptyCopy.teams} />
        ) : (
          <ul className="divide-y divide-border surface">
            {(teamsQuery.data?.items ?? []).map((team) => (
              <li key={team.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm">
                <div>
                  <p className="font-medium">{team.name}</p>
                  <p className="font-data text-xs text-muted-foreground">
                    {(team.member_ids ?? []).length} 人
                    {(team.member_ids ?? []).length > 0
                      ? ` · ${(team.member_ids ?? []).map((id) => usersById.get(id) ?? id).join("、")}`
                      : ""}
                  </p>
                </div>
                {isAdmin ? (
                  <div className="flex gap-2">
                    <Button type="button" variant="outline" onClick={() => fillTeam(team)}>
                      编辑
                    </Button>
                    <Button
                      type="button"
                      variant="destructive"
                      onClick={() => void teamMutations.deleteTeam.mutateAsync(team.id)}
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
          <form className="space-y-3 surface p-4" onSubmit={(event) => void submitTeam(event)}>
            <h3 className="text-sm font-medium">{teamForm.id ? "编辑团队" : "创建团队"}</h3>
            <div className="space-y-1">
              <Label htmlFor="team-name">团队名称</Label>
              <Input
                id="team-name"
                value={teamForm.name}
                onChange={(event) => setTeamForm({ ...teamForm, name: event.target.value })}
                required
              />
            </div>
            <fieldset className="space-y-2">
              <legend className="text-sm font-medium">成员</legend>
              <div className="flex flex-wrap gap-3">
                {(usersQuery.data?.items ?? []).map((user) => (
                  <label key={user.id} className="flex items-center gap-2 text-sm">
                    <input
                      type="checkbox"
                      checked={teamForm.member_ids.includes(user.id)}
                      onChange={(event) => {
                        const next = event.target.checked
                          ? [...teamForm.member_ids, user.id]
                          : teamForm.member_ids.filter((id) => id !== user.id);
                        setTeamForm({ ...teamForm, member_ids: next });
                      }}
                    />
                    {user.display_name}
                  </label>
                ))}
              </div>
            </fieldset>
            <div className="flex gap-2">
              <Button type="submit">{teamForm.id ? "保存团队" : "创建团队"}</Button>
              {teamForm.id ? (
                <Button type="button" variant="outline" onClick={resetTeamForm}>
                  取消编辑
                </Button>
              ) : null}
            </div>
          </form>
        ) : (
          <StatusNotice title="只读团队" nextStep="团队由管理员维护。需要调整成员时，请联系管理员。" />
        )}
      </section>
      ) : null}

      {/* 升级策略：多级通知对象 + 等待秒数。服务绑定策略后，未认领故障会按级升级。 */}
      {tab === "policies" ? (
      <section className="space-y-3">
        <h2 className="text-sm font-medium">升级策略</h2>
        {policiesQuery.isError ? (
          <StatusNotice title="升级策略加载失败" nextStep="检查网络后重试，或请管理员确认策略接口可用。" />
        ) : null}
        {(policiesQuery.data?.items ?? []).length === 0 && !policiesQuery.isError ? (
          <StatusNotice title="还没有升级策略" nextStep="请管理员创建至少一级策略，再把它绑到服务上。" />
        ) : (
          <ul className="divide-y divide-border surface">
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
          <form className="space-y-3 surface p-4" onSubmit={(event) => void submitPolicy(event)}>
            <h3 className="text-sm font-medium">{policyForm.id ? "编辑升级策略" : "创建升级策略"}</h3>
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
              <div className="space-y-1">
                <Label htmlFor="notify-delay">通知延迟秒</Label>
                <Input
                  id="notify-delay"
                  className="font-data"
                  type="number"
                  value={policyForm.notify_delay_seconds}
                  onChange={(event) => setPolicyForm({ ...policyForm, notify_delay_seconds: event.target.value })}
                />
              </div>
              <div className="space-y-1 md:col-span-2">
                <Label htmlFor="message-template">消息模板</Label>
                <Input
                  id="message-template"
                  value={policyForm.message_template}
                  onChange={(event) => setPolicyForm({ ...policyForm, message_template: event.target.value })}
                  placeholder="{{title}} {{severity}} {{status}} {{url}}"
                />
              </div>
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
                        // 换对象类型时清空 target_id，避免把排班 ID 误提交给用户类型。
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
                    {step.target_type === "team" && (teamsQuery.data?.items ?? []).length === 0 ? (
                      <p className="text-xs text-muted-foreground">{emptyCopy.teams}</p>
                    ) : null}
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
                      notify_delay_seconds: "0",
                      message_template: "",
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
      ) : null}
    </section>
  );
}
