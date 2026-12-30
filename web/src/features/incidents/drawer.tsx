import { X } from "lucide-react";
import { useEffect } from "react";
import { Button } from "@/components/ui/button";
import { IncidentWorkspace } from "@/features/incidents/workspace";
import { displayIncidentTitle } from "@/features/incidents/types";
import { useIncidentDetailQuery } from "@/features/incidents/queries";

type IncidentDrawerProps = {
  incidentId: string | null;
  onClose: () => void;
  actionFailed?: boolean;
};

export function IncidentDrawer({ incidentId, onClose, actionFailed = false }: IncidentDrawerProps) {
  const detailQuery = useIncidentDetailQuery(incidentId);

  useEffect(() => {
    if (!incidentId) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [incidentId, onClose]);

  if (!incidentId) return null;

  return (
    <div
      className="fixed inset-0 z-40 flex justify-end bg-black/20 backdrop-blur-[2px]"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <aside
        role="dialog"
        aria-modal="true"
        aria-label="故障详情"
        className="flex h-full w-full max-w-lg flex-col bg-card shadow-[-24px_0_48px_rgba(0,0,0,0.18)]"
        onClick={(event) => event.stopPropagation()}
      >
        <header className="flex items-start justify-between gap-3 px-6 py-5">
          <div className="min-w-0">
            <p className="text-xs text-muted-foreground">故障详情</p>
            <h2 className="truncate text-base font-medium tracking-tight">
              {detailQuery.data?.title ? displayIncidentTitle(detailQuery.data.title) : "正在加载"}
            </h2>
          </div>
          <Button type="button" variant="ghost" size="icon-sm" onClick={onClose} aria-label="关闭详情" title="关闭详情">
            <X className="size-4" />
          </Button>
        </header>
        <div className="flex-1 overflow-y-auto px-6 pb-6">
          <IncidentWorkspace incidentId={incidentId} layout="drawer" actionFailed={actionFailed} />
        </div>
      </aside>
    </div>
  );
}
