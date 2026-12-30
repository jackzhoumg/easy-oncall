import { emptyCopy, StatusNotice } from "@/components/status-notice";
import { IncidentList } from "@/features/incidents/list";
import type { Incident } from "@/features/incidents/types";
import { useLocale } from "@/lib/i18n";

type DeskPanelsProps = {
  mine: Incident[];
  escalating: Incident[];
  open: Incident[];
  onOpen: (id: string) => void;
  focusedId: string | null;
  onFocusId: (id: string) => void;
};

/** 值班台里的一块故障面板。hotkeys 关掉，因为快捷键由 DeskPage 统一处理。 */
function Panel({
  id,
  title,
  items,
  emptyTitle,
  emptyNext,
  hot,
  onOpen,
  focusedId,
  onFocusId,
}: {
  id: string;
  title: string;
  items: Incident[];
  emptyTitle: string;
  emptyNext: string;
  hot?: boolean;
  onOpen: (id: string) => void;
  focusedId: string | null;
  onFocusId: (id: string) => void;
}) {
  return (
    <section id={id} className="space-y-3">
      <div className="flex items-baseline justify-between gap-3 px-1">
        <h2 className="text-[13px] font-medium text-foreground">{title}</h2>
        <p className={`font-data text-xs tabular-nums ${hot && items.length > 0 ? "text-p1" : "text-muted-foreground"}`}>
          {items.length}
        </p>
      </div>
      {items.length === 0 ? (
        <StatusNotice compact title={emptyTitle} nextStep={emptyNext} />
      ) : (
        <IncidentList items={items} onOpen={onOpen} focusedId={focusedId} onFocusId={onFocusId} hotkeys={false} />
      )}
    </section>
  );
}

/** 值班台三块面板：即将升级、我的待办、进行中。焦点 id 在三块之间共享。 */
export function DeskPanels({ mine, escalating, open, onOpen, focusedId, onFocusId }: DeskPanelsProps) {
  const { t } = useLocale();
  const shown = new Set([...escalating, ...mine].map((item) => item.id));
  const remaining = open.filter((item) => !shown.has(item.id));
  const allEmpty = mine.length === 0 && escalating.length === 0 && open.length === 0;
  if (allEmpty) {
    return (
      <div className="space-y-4">
        <section id="desk-escalating" />
        <section id="desk-mine" />
        <section id="desk-open" />
        <StatusNotice title={t("noIncidents")} nextStep={t("noIncidentsNext")} />
      </div>
    );
  }

  return (
    <div className="grid gap-5 xl:grid-cols-[minmax(0,1.2fr)_minmax(0,0.8fr)]">
      <div className="space-y-5">
        <Panel
          id="desk-escalating"
          title={t("escalating")}
          items={escalating}
          emptyTitle={t("noEscalating")}
          emptyNext={t("noEscalatingNext")}
          hot
          onOpen={onOpen}
          focusedId={focusedId}
          onFocusId={onFocusId}
        />
        <Panel
          id="desk-mine"
          title={t("myTodos")}
          items={mine}
          emptyTitle={t("noTodos")}
          emptyNext={emptyCopy.desk}
          onOpen={onOpen}
          focusedId={focusedId}
          onFocusId={onFocusId}
        />
      </div>
      <Panel
        id="desk-open"
        title={t("inProgress")}
        items={remaining}
        emptyTitle={t("noOpen")}
        emptyNext={t("noOpenNext")}
        onOpen={onOpen}
        focusedId={focusedId}
        onFocusId={onFocusId}
      />
    </div>
  );
}
