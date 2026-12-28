import { SeverityBadge, UnackedBadge } from "@/components/severity-badge";
import { emptyCopy, errorCopy, StatusNotice } from "@/components/status-notice";

export function DeskPage() {
  return (
    <section className="space-y-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold">值班台</h1>
          <p className="mt-1 text-sm text-muted-foreground">待认领和即将升级会放在这里，处理动作在后续任务接入。</p>
        </div>
        <p className="font-data text-sm text-muted-foreground">--:--:--</p>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <SeverityBadge severity="P1" />
        <SeverityBadge severity="P2" />
        <SeverityBadge severity="P3" />
        <UnackedBadge />
      </div>
      <StatusNotice title="当前没有待办" nextStep={emptyCopy.desk} />
      <StatusNotice title="加载失败时" nextStep={errorCopy.desk} />
    </section>
  );
}
