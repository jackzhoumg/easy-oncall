import { emptyCopy, StatusNotice } from "@/components/status-notice";
import { IncidentList } from "@/features/incidents/list";
import type { Incident } from "@/features/incidents/types";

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
  onOpen,
  focusedId,
  onFocusId,
}: {
  id: string;
  title: string;
  items: Incident[];
  emptyTitle: string;
  emptyNext: string;
  onOpen: (id: string) => void;
  focusedId: string | null;
  onFocusId: (id: string) => void;
}) {
  return (
    <section id={id} className="space-y-3">
      <div className="flex items-baseline justify-between gap-3 px-1">
        <h2 className="text-[13px] font-medium text-foreground">{title}</h2>
        <p className={`font-data text-xs tabular-nums ${title === "即将升级" && items.length > 0 ? "text-p1" : "text-muted-foreground"}`}>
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
  const shown = new Set([...escalating, ...mine].map((item) => item.id));
  const remaining = open.filter((item) => !shown.has(item.id));
  const allEmpty = mine.length === 0 && escalating.length === 0 && open.length === 0;
  if (allEmpty) {
    return (
      <div className="space-y-4">
        <section id="desk-escalating" />
        <section id="desk-mine" />
        <section id="desk-open" />
        <StatusNotice title="现在没有待处理故障" nextStep="新告警进来后会出现在这里。也可以先去排班页确认当前值班人。" />
      </div>
    );
  }

  return (
    <div className="grid gap-8 xl:grid-cols-[minmax(0,1.2fr)_minmax(0,0.8fr)]">
      <div className="space-y-8">
        <Panel
          id="desk-escalating"
          title="即将升级"
          items={escalating}
          emptyTitle="没有即将升级的故障"
          emptyNext="新的未认领故障会出现在这里。"
          onOpen={onOpen}
          focusedId={focusedId}
          onFocusId={onFocusId}
        />
        <Panel
          id="desk-mine"
          title="我的待办"
          items={mine}
          emptyTitle="当前没有待办"
          emptyNext={emptyCopy.desk}
          onOpen={onOpen}
          focusedId={focusedId}
          onFocusId={onFocusId}
        />
      </div>
      <Panel
        id="desk-open"
        title="进行中故障"
        items={remaining}
        emptyTitle="没有进行中故障"
        emptyNext="已认领且未分给你的故障会出现在这里。"
        onOpen={onOpen}
        focusedId={focusedId}
        onFocusId={onFocusId}
      />
    </div>
  );
}
