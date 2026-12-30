import { X } from "lucide-react";
import { useEffect } from "react";
import { Button } from "@/components/ui/button";
import { IncidentWorkspace } from "@/features/incidents/workspace";
import { displayIncidentTitle } from "@/features/incidents/types";
import { useIncidentDetailQuery } from "@/features/incidents/queries";
import { useLocale } from "@/lib/i18n";

type IncidentDrawerProps = {
  incidentId: string | null;
  onClose: () => void;
  actionFailed?: boolean;
};

export function IncidentDrawer({ incidentId, onClose, actionFailed = false }: IncidentDrawerProps) {
  const { locale, t } = useLocale();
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
      className="fixed inset-0 z-40 flex justify-end bg-black/40"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <aside
        role="dialog"
        aria-modal="true"
        aria-label={locale === "en" ? "Incident details" : "故障详情"}
        className="overlay-panel flex h-full w-full flex-col md:w-[45%]"
        onClick={(event) => event.stopPropagation()}
      >
        <header className="flex items-start justify-between gap-3 border-b border-border px-5 py-4">
          <div className="min-w-0">
            <p className="text-xs text-muted-foreground">{locale === "en" ? "Incident details" : "故障详情"}</p>
            <h2 className="truncate text-base font-medium tracking-tight">
              {detailQuery.data?.title ? displayIncidentTitle(detailQuery.data.title, locale) : t("loading")}
            </h2>
          </div>
          <Button type="button" variant="ghost" size="icon-sm" onClick={onClose} aria-label={locale === "en" ? "Close details" : "关闭详情"} title={locale === "en" ? "Close details" : "关闭详情"}>
            <X className="size-4" />
          </Button>
        </header>
        <div className="flex-1 overflow-y-auto px-5 py-4">
          <IncidentWorkspace incidentId={incidentId} layout="drawer" actionFailed={actionFailed} />
        </div>
      </aside>
    </div>
  );
}
