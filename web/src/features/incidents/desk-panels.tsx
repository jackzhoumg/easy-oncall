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

function Panel({
  title,
  hint,
  items,
  emptyTitle,
  emptyNext,
  onOpen,
  focusedId,
  onFocusId,
}: {
  title: string;
  hint: string;
  items: Incident[];
  emptyTitle: string;
  emptyNext: string;
  onOpen: (id: string) => void;
  focusedId: string | null;
  onFocusId: (id: string) => void;
}) {
  return (
    <section className="space-y-2">
      <div className="flex flex-wrap items-end justify-between gap-2">
        <h2 className="text-base font-semibold">{title}</h2>
        <p className="font-data text-xs text-muted-foreground">{items.length} 条</p>
      </div>
      <p className="text-sm text-muted-foreground">{hint}</p>
      {items.length === 0 ? (
        <StatusNotice title={emptyTitle} nextStep={emptyNext} />
      ) : (
        <IncidentList items={items} onOpen={onOpen} focusedId={focusedId} onFocusId={onFocusId} hotkeys={false} />
      )}
    </section>
  );
}

export function DeskPanels({ mine, escalating, open, onOpen, focusedId, onFocusId }: DeskPanelsProps) {
  return (
    <div className="space-y-6">
      <Panel
        title="我的待办"
        hint="分配给你、尚未关闭的故障。"
        items={mine}
        emptyTitle="当前没有待办"
        emptyNext={emptyCopy.desk}
        onOpen={onOpen}
        focusedId={focusedId}
        onFocusId={onFocusId}
      />
      <Panel
        title="即将升级"
        hint="仍未认领的故障，按创建时间从早到晚排列。"
        items={escalating}
        emptyTitle="没有即将升级的故障"
        emptyNext="新的未认领故障会出现在这里。先处理最早的一条，避免继续升级。"
        onOpen={onOpen}
        focusedId={focusedId}
        onFocusId={onFocusId}
      />
      <Panel
        title="进行中故障"
        hint="所有尚未关闭的故障。"
        items={open}
        emptyTitle="没有进行中故障"
        emptyNext="接入告警后，未关闭故障会出现在这里。可打开故障页按服务筛选。"
        onOpen={onOpen}
        focusedId={focusedId}
        onFocusId={onFocusId}
      />
    </div>
  );
}
