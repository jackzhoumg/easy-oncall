import { Check, Clock3, Undo2, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { SeverityDot } from "@/components/severity-badge";
import { errorCopy, StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
import { IncidentDrawer } from "@/features/incidents/drawer";
import { useIncidentMutations, useServicesQuery, useUsersQuery } from "@/features/incidents/queries";
import {
  canAck,
  canResolve,
  canSnooze,
  canUnack,
  displayIncidentTitle,
  incidentAttentionLabels,
  type Incident,
} from "@/features/incidents/types";
import { formatShanghaiShort, isTypingTarget } from "@/lib/time";

const snoozeDurations = [15, 30, 60] as const;

type IncidentListProps = {
  items: Incident[];
  onOpen?: (id: string) => void;
  focusedId?: string | null;
  onFocusId?: (id: string) => void;
  hotkeys?: boolean;
};

function initials(name: string) {
  return name.trim().slice(0, 1) || "·";
}

/**
 * 故障列表只保留级别色点、服务名、摘要、时间和处理人头像。
 * 认领/关闭等次要操作收在行悬停里，完整信息进右侧抽屉。
 */
export function IncidentList({ items, onOpen, focusedId, onFocusId, hotkeys = true }: IncidentListProps) {
  const mutations = useIncidentMutations();
  const servicesQuery = useServicesQuery();
  const usersQuery = useUsersQuery();
  const [internalFocus, setInternalFocus] = useState<string | null>(items[0]?.id ?? null);
  const [internalOpenId, setInternalOpenId] = useState<string | null>(null);
  const [snoozeFor, setSnoozeFor] = useState<string | null>(null);
  const controlled = focusedId !== undefined;
  const activeId = controlled ? focusedId : internalFocus;

  const servicesById = new Map((servicesQuery.data?.items ?? []).map((item) => [item.id, item.name]));
  const usersById = new Map((usersQuery.data?.items ?? []).map((item) => [item.id, item.display_name]));

  function focusIncident(id: string) {
    setInternalFocus(id);
    onFocusId?.(id);
  }

  function openIncident(id: string) {
    focusIncident(id);
    if (onOpen) onOpen(id);
    else setInternalOpenId(id);
  }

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

  return (
    <TooltipProvider>
      <div className="space-y-3">
      {actionFailed ? <StatusNotice title="处理失败" nextStep={errorCopy.action} /> : null}
      <div role="table" aria-label="故障列表" className="overflow-hidden rounded-xl bg-card shadow-[inset_0_0_0_1px_var(--border)]">
        {items.map((incident) => {
          const selected = incident.id === activeId;
          const serviceName = incident.service_id ? (servicesById.get(incident.service_id) ?? "—") : "—";
          const assigneeName = incident.assignee_id ? (usersById.get(incident.assignee_id) ?? "") : "";
          return (
            <div
              key={incident.id}
              role="row"
              tabIndex={0}
              aria-selected={selected}
              aria-label={incident.title}
              className={`group flex h-[52px] cursor-pointer items-center gap-3 border-b border-border px-4 last:border-b-0 ${
                selected ? "bg-muted/70" : "hover:bg-muted/40"
              }`}
              onClick={() => openIncident(incident.id)}
              onFocus={() => focusIncident(incident.id)}
            >
              <SeverityDot severity={incident.severity} />
              <span className="hidden w-24 shrink-0 truncate text-xs text-muted-foreground sm:block">{serviceName}</span>
              <button
                type="button"
                className="min-w-0 flex-1 truncate text-left text-[13px] font-medium text-foreground"
                onClick={(event) => {
                  event.stopPropagation();
                  openIncident(incident.id);
                }}
              >
                {displayIncidentTitle(incident.title)}
              </button>
              <span className="sr-only">
                {incidentAttentionLabels(incident).map((label) => (
                  <span key={label}>{label}</span>
                ))}
                {incident.occurrence_count && incident.occurrence_count > 1 ? <span>重复 {incident.occurrence_count}</span> : null}
              </span>
              <span className="hidden shrink-0 font-data text-xs tabular-nums text-muted-foreground md:inline">
                {formatShanghaiShort(incident.created_at)}
              </span>
              {assigneeName ? (
                <span
                  className="hidden size-6 shrink-0 items-center justify-center rounded-full bg-muted text-[10px] font-medium text-muted-foreground sm:inline-flex"
                  title={assigneeName}
                >
                  {initials(assigneeName)}
                </span>
              ) : (
                <span className="hidden size-6 shrink-0 sm:block" aria-hidden="true" />
              )}
              <div
                className="flex shrink-0 items-center gap-0.5 opacity-100 md:opacity-0 md:group-hover:opacity-100 md:group-focus-within:opacity-100"
                onClick={(event) => event.stopPropagation()}
              >
                {canAck(incident.status) ? (
                  <Tooltip>
                    <TooltipTrigger asChild>
                      <Button
                        type="button"
                        size="icon-xs"
                        variant="ghost"
                        aria-label="认领"
                        onClick={() => {
                          focusIncident(incident.id);
                          mutations.ack.mutate(incident);
                        }}
                      >
                        <Check className="size-3.5" />
                      </Button>
                    </TooltipTrigger>
                    <TooltipContent>认领</TooltipContent>
                  </Tooltip>
                ) : null}
                {canUnack(incident.status) ? (
                  <Tooltip>
                    <TooltipTrigger asChild>
                      <Button
                        type="button"
                        size="icon-xs"
                        variant="ghost"
                        aria-label="取消认领"
                        onClick={() => {
                          focusIncident(incident.id);
                          mutations.unack.mutate(incident);
                        }}
                      >
                        <Undo2 className="size-3.5" />
                      </Button>
                    </TooltipTrigger>
                    <TooltipContent>取消认领</TooltipContent>
                  </Tooltip>
                ) : null}
                {canSnooze(incident.status) ? (
                  snoozeFor === incident.id ? (
                    snoozeDurations.map((minutes) => (
                      <Button
                        key={minutes}
                        type="button"
                        size="xs"
                        variant="ghost"
                        onClick={() => {
                          mutations.snooze.mutate({ incident, duration_minutes: minutes });
                          setSnoozeFor(null);
                        }}
                      >
                        {minutes} 分钟
                      </Button>
                    ))
                  ) : (
                    <Tooltip>
                      <TooltipTrigger asChild>
                        <Button
                          type="button"
                          size="icon-xs"
                          variant="ghost"
                          aria-label="延时"
                          onClick={() => {
                            focusIncident(incident.id);
                            setSnoozeFor(incident.id);
                          }}
                        >
                          <Clock3 className="size-3.5" />
                        </Button>
                      </TooltipTrigger>
                      <TooltipContent>延时</TooltipContent>
                    </Tooltip>
                  )
                ) : null}
                {canResolve(incident.status) ? (
                  <Tooltip>
                    <TooltipTrigger asChild>
                      <Button
                        type="button"
                        size="icon-xs"
                        variant="ghost"
                        aria-label="关闭"
                        onClick={() => {
                          focusIncident(incident.id);
                          mutations.resolve.mutate(incident);
                        }}
                      >
                        <X className="size-3.5" />
                      </Button>
                    </TooltipTrigger>
                    <TooltipContent>关闭</TooltipContent>
                  </Tooltip>
                ) : null}
              </div>
            </div>
          );
        })}
        {onOpen ? null : (
          <IncidentDrawer
            incidentId={internalOpenId}
            onClose={() => setInternalOpenId(null)}
            actionFailed={actionFailed}
          />
        )}
      </div>
    </div>
    </TooltipProvider>
  );
}
