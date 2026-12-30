import { Check, Clock3, Undo2, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { SeverityBadge, SeverityBar } from "@/components/severity-badge";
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
  incidentLiveDuration,
  type Incident,
} from "@/features/incidents/types";
import { useLocale } from "@/lib/i18n";
import { isTypingTarget } from "@/lib/time";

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
 * 高密度故障列表：左侧状态条、级别胶囊、标题、动态时长、处理人头像。
 * 认领/静默/关闭收在行悬停里，完整信息进右侧抽屉。
 */
export function IncidentList({ items, onOpen, focusedId, onFocusId, hotkeys = true }: IncidentListProps) {
  const { locale, t } = useLocale();
  const mutations = useIncidentMutations();
  const servicesQuery = useServicesQuery();
  const usersQuery = useUsersQuery();
  const [internalFocus, setInternalFocus] = useState<string | null>(items[0]?.id ?? null);
  const [internalOpenId, setInternalOpenId] = useState<string | null>(null);
  const [snoozeFor, setSnoozeFor] = useState<string | null>(null);
  const [now, setNow] = useState(() => Date.now());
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
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, []);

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

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (isTypingTarget(event.target)) return;
      if (event.metaKey || event.ctrlKey || event.altKey) return;
      if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
      if (!items.length) return;
      event.preventDefault();
      const index = Math.max(0, items.findIndex((item) => item.id === activeId));
      const nextIndex = event.key === "ArrowDown" ? Math.min(items.length - 1, index + 1) : Math.max(0, index - 1);
      const nextId = items[nextIndex]?.id;
      if (!nextId) return;
      focusIncident(nextId);
      document.querySelector<HTMLElement>(`[data-incident-id="${nextId}"]`)?.focus();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [activeId, items]);

  return (
    <TooltipProvider>
      <div className="space-y-3">
      {actionFailed ? <StatusNotice title={locale === "en" ? "Action failed" : "处理失败"} nextStep={errorCopy.action} /> : null}
      <div role="table" aria-label={locale === "en" ? "Incident list" : "故障列表"} className="overflow-hidden rounded-md border border-border bg-card">
        {items.map((incident) => {
          const selected = incident.id === activeId;
          const serviceName = incident.service_id ? (servicesById.get(incident.service_id) ?? "—") : "—";
          const assigneeName = incident.assignee_id ? (usersById.get(incident.assignee_id) ?? "") : "";
          const pulse = incident.status === "Triggered" && incident.severity === "P1";
          return (
            <div
              key={incident.id}
              role="row"
              tabIndex={0}
              data-incident-id={incident.id}
              aria-selected={selected}
              aria-label={incident.title}
              className={`group flex min-h-[44px] cursor-pointer items-center gap-3 border-b border-border px-4 py-2.5 last:border-b-0 hover:border-white/15 ${
                selected ? "bg-white/[0.04]" : "hover:bg-white/[0.03]"
              }`}
              onClick={() => openIncident(incident.id)}
              onFocus={() => focusIncident(incident.id)}
            >
              <SeverityBar severity={incident.severity} pulse={pulse} />
              <SeverityBadge severity={incident.severity} />
              <span className="hidden w-24 shrink-0 truncate font-data text-xs text-muted-foreground sm:block">{serviceName}</span>
              <button
                type="button"
                className="min-w-0 flex-1 truncate text-left text-[13px] font-medium text-foreground"
                onClick={(event) => {
                  event.stopPropagation();
                  openIncident(incident.id);
                }}
              >
                {displayIncidentTitle(incident.title, locale)}
              </button>
              <span className="sr-only">
                {incidentAttentionLabels(incident, locale).map((label) => (
                  <span key={label}>{label}</span>
                ))}
                {incident.occurrence_count && incident.occurrence_count > 1 ? <span>{locale === "en" ? `Repeated ${incident.occurrence_count}` : `重复 ${incident.occurrence_count}`}</span> : null}
              </span>
              <span className="hidden shrink-0 font-data text-xs tabular-nums text-muted-foreground md:inline">
                {incidentLiveDuration(incident.created_at, incident.resolved_at, now)}
              </span>
              {assigneeName ? (
                <span
                  className="hidden size-6 shrink-0 items-center justify-center rounded-full border border-border bg-muted text-[10px] font-medium text-muted-foreground sm:inline-flex"
                  title={assigneeName}
                >
                  {initials(assigneeName)}
                </span>
              ) : (
                <span className="hidden size-6 shrink-0 sm:block" aria-hidden="true" />
              )}
              <div
                className="flex shrink-0 items-center gap-0.5 opacity-100 transition-opacity md:opacity-0 md:group-hover:opacity-100 md:group-focus-within:opacity-100"
                onClick={(event) => event.stopPropagation()}
              >
                {canAck(incident.status) ? (
                  <Tooltip>
                    <TooltipTrigger asChild>
                      <Button
                        type="button"
                        size="xs"
                        variant="ghost"
                        aria-label={t("ack")}
                        onClick={() => {
                          focusIncident(incident.id);
                          mutations.ack.mutate(incident);
                        }}
                      >
                        <Check className="size-3.5" />
                        {t("ack")}
                      </Button>
                    </TooltipTrigger>
                    <TooltipContent>{t("ack")} A</TooltipContent>
                  </Tooltip>
                ) : null}
                {canUnack(incident.status) ? (
                  <Tooltip>
                    <TooltipTrigger asChild>
                      <Button
                        type="button"
                        size="icon-xs"
                        variant="ghost"
                        aria-label={t("unack")}
                        onClick={() => {
                          focusIncident(incident.id);
                          mutations.unack.mutate(incident);
                        }}
                      >
                        <Undo2 className="size-3.5" />
                      </Button>
                    </TooltipTrigger>
                    <TooltipContent>{t("unack")}</TooltipContent>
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
                        {minutes} {locale === "en" ? "min" : "分钟"}
                      </Button>
                    ))
                  ) : (
                    <Tooltip>
                      <TooltipTrigger asChild>
                        <Button
                          type="button"
                          size="xs"
                          variant="ghost"
                          aria-label={t("mute")}
                          onClick={() => {
                            focusIncident(incident.id);
                            setSnoozeFor(incident.id);
                          }}
                        >
                          <Clock3 className="size-3.5" />
                          {t("mute")}
                        </Button>
                      </TooltipTrigger>
                      <TooltipContent>{t("mute")}</TooltipContent>
                    </Tooltip>
                  )
                ) : null}
                <Tooltip>
                  <TooltipTrigger asChild>
                    <Button
                      type="button"
                      size="xs"
                      variant="ghost"
                      aria-label={t("escalate")}
                      onClick={() => openIncident(incident.id)}
                    >
                      {t("escalate")}
                    </Button>
                  </TooltipTrigger>
                    <TooltipContent>{locale === "en" ? "Open details to reassign or wait for escalation" : "打开详情后转交或等待升级"}</TooltipContent>
                </Tooltip>
                {canResolve(incident.status) ? (
                  <Tooltip>
                    <TooltipTrigger asChild>
                      <Button
                        type="button"
                        size="xs"
                        variant="ghost"
                        aria-label={t("resolve")}
                        onClick={() => {
                          focusIncident(incident.id);
                          mutations.resolve.mutate(incident);
                        }}
                      >
                        <X className="size-3.5" />
                        {t("resolve")}
                      </Button>
                    </TooltipTrigger>
                    <TooltipContent>{t("resolve")} R</TooltipContent>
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
