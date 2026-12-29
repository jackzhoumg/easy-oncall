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
    <div className="rounded-md border border-border border-l-2 border-l-signal bg-card px-3 py-2.5">
      <p className="text-sm font-medium text-foreground">{title}</p>
      <p className="mt-0.5 text-sm leading-5 text-muted-foreground">{nextStep}</p>
    </div>
  );
}

/** 各页面空列表文案。空状态也要给出下一步，例如去接入告警或请管理员建排班。 */
export const emptyCopy = {
  desk: "当前没有待办。新故障进来后会出现在这里，先确认顶部值班人是否正确。",
  incidents: "还没有故障。接入告警后，新故障会出现在这里，回到值班台即可处理。",
  schedules: "还没有排班。请管理员创建值班表，创建后值班台顶部会显示当前值班人。",
  teams: "请管理员创建团队并加入成员，升级策略才能把团队作为通知对象。",
  stats: "还没有统计数据。处理几条故障后，这里会显示最近 7 天的 MTTA 和 MTTR。",
  settings: "还没有接入配置。管理员可在这里添加告警接入、通知渠道和用户。",
};

/** 加载失败文案。尽量指出“还能做什么”，例如故障仍可处理、先刷新用户列表再转交。 */
export const errorCopy = {
  login: "登录失败。检查 API 是否可用后重试。",
  session: "登录状态确认失败。检查 API 是否可用后重试。",
  desk: "值班台加载失败。检查网络后重试，或打开故障页查看列表。",
  incidents: "故障列表加载失败。检查网络后重试，或回到值班台看待办。",
  action: "刷新列表后重试，或打开详情确认当前状态。",
  oncall: "检查网络后重试，或先处理下方未认领故障。",
  users: "检查网络后重试。故障仍可处理；转交前请先刷新用户列表。",
  services: "检查网络后重试。故障仍可处理；按服务筛选前请先刷新服务列表。",
  schedules: "排班加载失败。检查网络后重试，或请管理员确认排班服务可用。",
  stats: "统计加载失败。检查网络后重试，值班处理不受影响。",
  settings: "设置加载失败。检查网络后重试，或请管理员确认配置接口可用。",
};

/** 403 无权限文案。设置页和普通页面分开，因为设置只能由管理员改。 */
export const forbiddenCopy = {
  settings: "你没有权限改设置。请联系管理员完成接入、渠道或用户配置。",
  generic: "你没有权限查看这项内容。请联系管理员开通，或回到值班台继续处理。",
};
