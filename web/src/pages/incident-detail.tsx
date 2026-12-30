import { Link, useParams } from "react-router";
import { StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { IncidentWorkspace } from "@/features/incidents/workspace";
import { displayIncidentTitle } from "@/features/incidents/types";
import { useIncidentDetailQuery } from "@/features/incidents/queries";

/**
 * 故障处理现场页。从列表、值班台或通知链接进来后，认领、转交、评论都在这一页完成。
 */
export function IncidentDetailPage() {
  const { id } = useParams();
  const detailQuery = useIncidentDetailQuery(id ?? null);

  if (!id) {
    return <StatusNotice title="找不到这条故障" nextStep="回到故障列表重新打开。" />;
  }

  return (
    <section className="space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <p className="text-xs text-muted-foreground">
            <Link className="hover:text-foreground" to="/incidents">
              故障
            </Link>
            {" / 处理现场"}
          </p>
          <h1 className="mt-1 text-lg font-medium tracking-tight">
            {detailQuery.data?.title ? displayIncidentTitle(detailQuery.data.title) : "正在加载故障"}
          </h1>
          {detailQuery.data ? (
            <p className="mt-1 text-[13px] text-muted-foreground">
              {detailQuery.data.severity} · {detailQuery.data.status === "Triggered" ? "未认领" : detailQuery.data.status === "Acknowledged" ? "已认领" : detailQuery.data.status === "Snoozed" ? "已延时" : detailQuery.data.status === "Resolved" ? "已关闭" : detailQuery.data.status}
            </p>
          ) : null}
        </div>
        <Button type="button" variant="ghost" asChild>
          <Link to="/incidents">返回列表</Link>
        </Button>
      </div>
      <IncidentWorkspace incidentId={id} layout="page" />
    </section>
  );
}
