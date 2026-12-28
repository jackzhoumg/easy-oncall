import { emptyCopy, errorCopy, StatusNotice } from "@/components/status-notice";

export function SchedulesPage() {
  return (
    <section className="space-y-4">
      <h1 className="text-2xl font-semibold">排班</h1>
      <p className="font-data text-sm text-muted-foreground">未来 14 天 · 周时间轴稍后接入</p>
      <StatusNotice title="空列表" nextStep={emptyCopy.schedules} />
      <StatusNotice title="加载失败时" nextStep={errorCopy.schedules} />
    </section>
  );
}
