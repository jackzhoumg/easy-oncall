import { SeverityBadge, UnackedBadge } from "@/components/severity-badge";
import { emptyCopy, errorCopy, StatusNotice } from "@/components/status-notice";

export function IncidentsPage() {
  return (
    <section className="space-y-4">
      <h1 className="text-2xl font-semibold">故障</h1>
      <div className="flex flex-wrap items-center gap-2">
        <SeverityBadge severity="P1" />
        <SeverityBadge severity="P2" />
        <SeverityBadge severity="P3" />
        <UnackedBadge />
        <span className="font-data text-sm text-muted-foreground">0 条</span>
      </div>
      <StatusNotice title="空列表" nextStep={emptyCopy.incidents} />
      <StatusNotice title="加载失败时" nextStep={errorCopy.incidents} />
    </section>
  );
}
