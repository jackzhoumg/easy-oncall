import { tx, useLocale, type Locale } from "@/lib/i18n";

type StatusNoticeProps = {
  title: string;
  nextStep: string;
  /** 值班台空面板用紧凑样式，避免三块空提示把真正的故障表挤下去。 */
  compact?: boolean;
};

/**
 * 空状态 / 错误 / 无权限的统一提示。
 * title 说明发生了什么，nextStep 告诉值班人下一步该做什么，避免只丢一句“失败了”。
 */
export function StatusNotice({ title, nextStep, compact = false }: StatusNoticeProps) {
  if (compact) {
    return (
      <div className="px-1 py-1">
        <p className="text-sm text-foreground">{title}</p>
        <p className="mt-0.5 text-xs leading-5 text-muted-foreground">{nextStep}</p>
      </div>
    );
  }
  return (
    <div className="rounded-md border border-border bg-card px-4 py-3">
      <p className="text-[13px] font-medium text-foreground">{title}</p>
      <p className="mt-0.5 text-[13px] leading-5 text-muted-foreground">{nextStep}</p>
    </div>
  );
}

function copy(locale: Locale) {
  return {
    empty: {
      desk: tx(locale, "当前没有待办。新故障进入后会出现在这里，请先确认顶部值班人是否正确。", "Your queue is empty. New incidents will appear here. Confirm the person on call first."),
      incidents: tx(locale, "还没有故障。接入告警后，新故障会出现在这里。", "No incidents yet. After alerts are connected, new incidents will appear here."),
      schedules: tx(locale, "还没有排班。请管理员创建值班表，创建后值班台顶部会显示当前值班人。", "No schedules yet. Ask an administrator to create a roster."),
      teams: tx(locale, "请管理员创建团队并加入成员，升级策略才能把团队作为通知对象。", "Ask an administrator to create a team and add members before using it in escalation."),
      stats: tx(locale, "当前时间范围内还没有数据。处理若干故障后，这里会显示趋势和负载。", "No data in this window yet. After a few incidents, trend and load will appear here."),
      settings: tx(locale, "还没有配置。管理员可在这里添加服务、用户和静默规则。", "Nothing is configured yet. Administrators can add services, users, and silences here."),
    },
    error: {
      login: tx(locale, "登录失败。请确认 API 可用后重试。", "Sign-in failed. Confirm the API is reachable, then retry."),
      session: tx(locale, "无法确认登录状态。请确认 API 可用后重试。", "Could not confirm the session. Confirm the API is reachable, then retry."),
      desk: tx(locale, "值班台加载失败。请检查网络后重试，或打开故障页查看列表。", "Could not load on-call. Check the network, then retry, or open Incidents."),
      incidents: tx(locale, "故障列表加载失败。请检查网络后重试，或回到值班台查看待办。", "Could not load incidents. Check the network, then retry, or return to On-call."),
      action: tx(locale, "请刷新列表后重试，或打开详情确认当前状态。", "Refresh the list and retry, or open the incident to confirm its status."),
      oncall: tx(locale, "请检查网络后重试，或先处理下方未认领故障。", "Check the network and retry, or handle the unacknowledged incidents below."),
      users: tx(locale, "请检查网络后重试。故障仍可处理；转交前请先刷新用户列表。", "Check the network and retry. Incidents can still be handled; refresh users before reassigning."),
      services: tx(locale, "请检查网络后重试。故障仍可处理；按服务筛选前请先刷新服务列表。", "Check the network and retry. Incidents can still be handled; refresh services before filtering."),
      schedules: tx(locale, "排班加载失败。请检查网络后重试，或请管理员确认排班服务可用。", "Could not load schedules. Check the network, then retry."),
      stats: tx(locale, "分析数据加载失败。请检查网络后重试，值班处理不受影响。", "Could not load analytics. Check the network and retry. Incident response is unaffected."),
      settings: tx(locale, "设置加载失败。请检查网络后重试，或请管理员确认配置接口可用。", "Could not load settings. Check the network, then retry."),
    },
    forbidden: {
      settings: tx(locale, "你没有权限修改设置。请联系管理员完成用户、单点登录或静默配置。", "You cannot change settings. Ask an administrator to update users, SSO, or silences."),
      generic: tx(locale, "你没有权限查看这项内容。请联系管理员开通，或回到值班台继续处理。", "You cannot view this content. Ask an administrator for access, or return to On-call."),
    },
  };
}

export function useStatusCopy() {
  const { locale } = useLocale();
  return copy(locale);
}

const fallback = copy("zh");

/** 各页面空列表文案。空状态也要给出下一步，例如去接入告警或请管理员建排班。 */
export const emptyCopy = fallback.empty;

/** 加载失败文案。尽量指出“还能做什么”，例如故障仍可处理、先刷新用户列表再转交。 */
export const errorCopy = fallback.error;

/** 403 无权限文案。设置页和普通页面分开，因为设置只能由管理员改。 */
export const forbiddenCopy = fallback.forbidden;
