import { createColumnHelper, tableFeatures, useTable } from "@tanstack/react-table";
import { useEffect, useMemo, useRef, useState } from "react";
import { SeverityBadge, UnackedBadge } from "@/components/severity-badge";
import { errorCopy, StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { IncidentDrawer } from "@/features/incidents/drawer";
import { useIncidentMutations } from "@/features/incidents/queries";
import {
  canAck,
  canResolve,
  canSnooze,
  canUnack,
  incidentAttentionLabels,
  statusLabel,
  type Incident,
} from "@/features/incidents/types";

/** 状态芯片颜色。未认领用警示色，已关闭和已抑制退回中性，避免整表都在喊。 */
const statusChipClass: Record<string, string> = {
  Triggered: "border border-unacked/30 bg-unacked/15 text-unacked",
  Acknowledged: "border border-signal/30 bg-signal/15 text-signal",
  Snoozed: "border border-p3/30 bg-p3/15 text-p3",
  Resolved: "border border-border bg-muted text-muted-foreground",
  Suppressed: "border border-border bg-muted text-muted-foreground",
};
import { formatShanghai, isTypingTarget } from "@/lib/time";

const features = tableFeatures({});
const helper = createColumnHelper<typeof features, Incident>();
/** 行内延时可选的分钟数，和抽屉里的选项保持一致。 */
const snoozeDurations = [15, 30, 60] as const;

/**
 * 列表入参。focusedId 有值时走受控焦点；onOpen 缺省时列表自己挂抽屉。
 * hotkeys 为 false 时关掉 A/R，避免值班台多块列表抢键盘。
 */
type IncidentListProps = {
  items: Incident[];
  onOpen?: (id: string) => void;
  focusedId?: string | null;
  onFocusId?: (id: string) => void;
  hotkeys?: boolean;
};

/** 列单元格通过 ref 调用的动作集合。这样 columns 可以空依赖，又总能拿到最新 mutation。 */
type ListActions = {
  openIncident: (id: string) => void;
  focusIncident: (id: string) => void;
  ack: (incident: Incident) => void;
  unack: (incident: Incident) => void;
  resolve: (incident: Incident) => void;
  snooze: (incident: Incident, duration_minutes: number) => void;
  snoozeFor: string | null;
  setSnoozeFor: (id: string | null) => void;
};

/** 已知级别画徽章；未知字符串原样显示，避免旧数据把表格渲染崩掉。 */
function SeverityCell({ severity }: { severity: string }) {
  if (severity === "P1" || severity === "P2" || severity === "P3") {
    return <SeverityBadge severity={severity} />;
  }
  return <span className="font-data text-xs">{severity}</span>;
}

/**
 * 高密度故障表。支持受控焦点（父组件传入 focusedId）和自管焦点。
 * 列定义用 useMemo 空依赖，真正的点击处理走 actionsRef，避免 columns 每次重建导致表格闪烁。
 */
export function IncidentList({ items, onOpen, focusedId, onFocusId, hotkeys = true }: IncidentListProps) {
  // 行内认领/关闭/延时走同一套 mutation：带 version，成功后 invalidate 列表和详情。
  const mutations = useIncidentMutations();
  const [internalFocus, setInternalFocus] = useState<string | null>(items[0]?.id ?? null);
  const [internalOpenId, setInternalOpenId] = useState<string | null>(null);
  const [snoozeFor, setSnoozeFor] = useState<string | null>(null);
  const controlled = focusedId !== undefined;
  const activeId = controlled ? focusedId : internalFocus;
  // 列 cell 闭包里读最新动作，而不是把 mutations 放进 columns 依赖。
  const actionsRef = useRef<ListActions | null>(null);

  /** 更新焦点。受控模式下同时通知父组件，值班台三块面板才能共用一个 focusedId。 */
  function focusIncident(id: string) {
    setInternalFocus(id);
    onFocusId?.(id);
  }

  /** 打开详情：父组件接管时写 URL 或本地 state；否则列表自己打开抽屉。 */
  function openIncident(id: string) {
    focusIncident(id);
    if (onOpen) onOpen(id);
    else setInternalOpenId(id);
  }

  actionsRef.current = {
    openIncident,
    focusIncident,
    ack: (incident) => mutations.ack.mutate(incident),
    unack: (incident) => mutations.unack.mutate(incident),
    resolve: (incident) => mutations.resolve.mutate(incident),
    snooze: (incident, duration_minutes) => mutations.snooze.mutate({ incident, duration_minutes }),
    snoozeFor,
    setSnoozeFor,
  };

  const focused =
    items.find((item) => item.id === activeId) ?? (controlled && activeId ? null : items[0] ?? null);
  const actionFailed = mutations.ack.isError || mutations.resolve.isError || mutations.snooze.isError;
  const resetAck = mutations.ack.reset;
  const resetResolve = mutations.resolve.reset;
  const resetSnooze = mutations.snooze.reset;
  const actionPending = mutations.ack.isPending || mutations.resolve.isPending || mutations.snooze.isPending;
  const actionPendingRef = useRef(actionPending);
  const previousTargetRef = useRef<string | null>(null);
  const actionTargetKey = `${activeId ?? ""}:${internalOpenId ?? ""}`;
  actionPendingRef.current = actionPending;

  useEffect(() => {
    if (previousTargetRef.current === null) {
      previousTargetRef.current = actionTargetKey;
      return;
    }
    if (previousTargetRef.current === actionTargetKey) return;
    previousTargetRef.current = actionTargetKey;
    // 请求还在飞时不要 reset，否则会把正在进行的 mutation 状态清掉。
    if (actionPendingRef.current) return;
    resetAck();
    resetResolve();
    resetSnooze();
  }, [actionTargetKey, resetAck, resetResolve, resetSnooze]);

  useEffect(() => {
    if (!items.length) {
      setInternalFocus(null);
      return;
    }
    if (!activeId || !items.some((item) => item.id === activeId)) {
      const nextId = items[0].id;
      setInternalFocus(nextId);
      if (!controlled || !focusedId) {
        onFocusId?.(nextId);
      }
    }
  }, [activeId, controlled, focusedId, items, onFocusId]);

  // 列表快捷键：A 认领、R 关闭当前焦点行。输入框和组合键不触发。
  useEffect(() => {
    if (!hotkeys) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (isTypingTarget(event.target)) return;
      if (event.metaKey || event.ctrlKey || event.altKey) return;
      const key = event.key.toLowerCase();
      if (key !== "a" && key !== "r") return;
      if (!focused) return;
      event.preventDefault();
      if (key === "a" && canAck(focused.status)) {
        mutations.ack.mutate(focused);
      }
      if (key === "r" && canResolve(focused.status)) {
        mutations.resolve.mutate(focused);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [focused, hotkeys, mutations.ack, mutations.resolve]);

  // 列定义只建一次。创建时间用 formatShanghai（Asia/Shanghai）；行内按钮从 actionsRef 取最新处理函数。
  const columns = useMemo(
    () =>
      helper.columns([
        helper.accessor("severity", {
          header: "级别",
          cell: (info) => <SeverityCell severity={String(info.getValue() ?? "")} />,
        }),
        helper.accessor("title", {
          header: "故障",
          cell: (info) => {
            const incident = info.row.original;
            return (
              <div className="flex min-w-0 flex-col gap-1">
                <button
                  type="button"
                  className="truncate text-left text-sm font-medium hover:underline"
                  onClick={(event) => {
                    event.stopPropagation();
                    actionsRef.current?.openIncident(incident.id);
                  }}
                >
                  {incident.title}
                </button>
                <div className="flex flex-wrap items-center gap-2">
                  {incident.status === "Triggered" ? <UnackedBadge /> : null}
                  {incidentAttentionLabels(incident).map((label) => (
                    <span key={label} className="text-xs font-medium text-signal">
                      {label}
                    </span>
                  ))}
                  {incident.occurrence_count && incident.occurrence_count > 1 ? (
                    <span className="font-data text-xs text-muted-foreground">重复 {incident.occurrence_count}</span>
                  ) : null}
                </div>
              </div>
            );
          },
        }),
        helper.accessor("occurrence_count", {
          header: "次数",
          cell: (info) => (
            <span className="hidden font-data text-xs md:inline">
              {info.getValue() && info.getValue()! > 0 ? info.getValue() : "—"}
            </span>
          ),
        }),
        helper.accessor("status", {
          header: "状态",
          cell: (info) => {
            const status = String(info.getValue());
            return (
              <span className={`inline-flex rounded-sm px-1.5 py-0.5 text-xs font-medium ${statusChipClass[status] ?? "border border-border bg-muted text-muted-foreground"}`}>
                {statusLabel[status] ?? status}
              </span>
            );
          },
        }),
        helper.accessor("created_at", {
          header: "创建",
          cell: (info) => (
            <span className="hidden font-data text-xs text-muted-foreground lg:inline">
              {formatShanghai(info.getValue())}
            </span>
          ),
        }),
        helper.display({
          id: "actions",
          header: "处理",
          cell: (info) => {
            const incident = info.row.original;
            const actions = actionsRef.current;
            return (
              <div className="flex flex-wrap items-center justify-end gap-1" onClick={(event) => event.stopPropagation()}>
                {canAck(incident.status) ? (
                  <Button
                    type="button"
                    size="sm"
                    onClick={() => {
                      actions?.focusIncident(incident.id);
                      actions?.ack(incident);
                    }}
                  >
                    认领
                  </Button>
                ) : null}
                {canUnack(incident.status) ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      actions?.focusIncident(incident.id);
                      actions?.unack(incident);
                    }}
                  >
                    取消认领
                  </Button>
                ) : null}
                {canSnooze(incident.status) ? (
                  actions?.snoozeFor === incident.id ? (
                    snoozeDurations.map((minutes) => (
                      <Button
                        key={minutes}
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() => {
                          actions.snooze(incident, minutes);
                          actions.setSnoozeFor(null);
                        }}
                      >
                        {minutes} 分钟
                      </Button>
                    ))
                  ) : (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => {
                        actions?.focusIncident(incident.id);
                        actions?.setSnoozeFor(incident.id);
                      }}
                    >
                      延时
                    </Button>
                  )
                ) : null}
                {canResolve(incident.status) ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      actions?.focusIncident(incident.id);
                      actions?.resolve(incident);
                    }}
                  >
                    关闭
                  </Button>
                ) : null}
              </div>
            );
          },
        }),
      ]),
    [],
  );

  // TanStack Table：用故障 id 当行 id，轮询刷新后焦点行不会因为数组下标变化而跳走。
  const table = useTable({
    features,
    columns,
    data: items,
    getRowId: (row) => row.id,
  });

  return (
    <div className="space-y-2">
      {actionFailed ? <StatusNotice title="处理失败" nextStep={errorCopy.action} /> : null}
      <div className="overflow-x-auto rounded-lg border border-border bg-background/40">
        <table className="w-full border-collapse text-left">
        <thead className="border-b border-border bg-muted/80">
          {table.getHeaderGroups().map((headerGroup) => (
            <tr key={headerGroup.id}>
              {headerGroup.headers.map((header) => (
                <th
                  key={header.id}
                  className={`px-2 py-2 text-xs font-medium text-muted-foreground md:px-3 ${
                    header.id === "occurrence_count" ? "hidden md:table-cell" : ""
                  } ${header.id === "created_at" ? "hidden lg:table-cell" : ""}`}
                >
                  {header.isPlaceholder ? null : <table.FlexRender header={header} />}
                </th>
              ))}
            </tr>
          ))}
        </thead>
        {/* 点整行打开详情；行内按钮 stopPropagation，避免点“认领”时也打开抽屉。 */}
        <tbody>
          {table.getRowModel().rows.map((row) => {
            const selected = row.original.id === activeId;
            return (
              <tr
                key={row.id}
                tabIndex={0}
                aria-selected={selected}
                className={`cursor-pointer border-b border-border last:border-b-0 ${selected ? "bg-accent shadow-[inset_3px_0_0_0_var(--signal)]" : "hover:bg-muted/50"}`}
                onClick={() => {
                  actionsRef.current?.openIncident(row.original.id);
                }}
                onFocus={() => actionsRef.current?.focusIncident(row.original.id)}
              >
                {row.getAllCells().map((cell) => (
                  <td
                    key={cell.id}
                    className={`px-2 py-2 align-top md:px-3 ${
                      cell.column.id === "occurrence_count" ? "hidden md:table-cell" : ""
                    } ${cell.column.id === "created_at" ? "hidden lg:table-cell" : ""}`}
                  >
                    <table.FlexRender cell={cell} />
                  </td>
                ))}
              </tr>
            );
          })}
        </tbody>
      </table>
        {/* 父组件没接管打开逻辑时，列表自己挂一个抽屉，方便单独使用。 */}
        {onOpen ? null : (
          <IncidentDrawer
            incidentId={internalOpenId}
            onClose={() => setInternalOpenId(null)}
            actionFailed={actionFailed}
          />
        )}
      </div>
    </div>
  );
}
