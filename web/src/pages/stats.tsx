import { emptyCopy, errorCopy, StatusNotice } from "@/components/status-notice";

export function StatsPage() {
  return (
    <section className="space-y-4">
      <h1 className="text-2xl font-semibold">统计</h1>
      <p className="font-data text-sm text-muted-foreground">默认窗口 7 天 · MTTA -- · MTTR --</p>
      <StatusNotice title="空列表" nextStep={emptyCopy.stats} />
      <StatusNotice title="加载失败时" nextStep={errorCopy.stats} />
    </section>
  );
}
