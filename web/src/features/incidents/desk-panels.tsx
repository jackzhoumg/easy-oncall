import { emptyCopy, StatusNotice } from "@/components/status-notice";
import { IncidentList } from "@/features/incidents/list";
import type { Incident } from "@/features/incidents/types";

/** 值班台面板入参。三块列表共用 focusedId，快捷键才能作用到当前高亮行。 */
type DeskPanelsProps = {
  mine: Incident[];
  escalating: Incident[];
  open: Incident[];
  onOpen: (id: string) => void;
  focusedId: string | null;
  onFocusId: (id: string) => void;
};

/** 值班台里的一块故障面板。hotkeys 关掉，因为快捷键由 DeskPage 统一处理，避免三块列表抢键盘。 */
function Panel({
  id,
  title,
  hint,
  items,
  emptyTitle,
  emptyNext,
  onOpen,
  focusedId,
  onFocusId,
}: {
  id: string;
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
    <section id={id} className="surface space-y-3 p-4">
      <div className="flex items-baseline justify-between gap-3">
        <div className="min-w-0">
          <h2 className="text-sm font-semibold">{title}</h2>
          {items.length > 0 ? <p className="mt-0.5 text-xs text-muted-foreground">{hint}</p> : null}
        </div>
        <p className="font-data text-sm tabular-nums text-foreground">{items.length} 条</p>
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
  return (
    <div className="space-y-4">
      {/* 即将升级放最上面：未认领越久越可能按策略升到下一级。 */}
      <Panel
        id="desk-escalating"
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
        id="desk-mine"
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
        id="desk-open"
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
