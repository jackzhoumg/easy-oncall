import { useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { useNavigate } from "react-router";
import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/command";
import { fetchOpenIncidents, incidentKeys } from "@/features/incidents/queries";
import { displayIncidentTitle } from "@/features/incidents/types";
import { monitorKeys } from "@/features/monitors/queries";
import type { Monitor } from "@/features/monitors/types";
import { apiJson, type ListResponse } from "@/lib/api";
import { useLocale } from "@/lib/i18n";

/**
 * 命令面板（command palette）：⌘K / Ctrl+K 打开，可搜页面或未关闭故障。
 * 故障列表只在面板打开时请求（enabled: open），避免壳层一挂载就打接口。
 * queryKey 复用 incidentKeys，这样认领后 invalidate 也能刷新面板里的结果。
 */
export function CommandPalette({ onLogout }: { onLogout?: () => void }) {
  const { locale, t } = useLocale();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const navigate = useNavigate();
  const pages = [
    { to: "/", label: t("navDesk") },
    { to: "/incidents", label: t("navIncidents") },
    { to: "/monitors", label: t("navMonitors") },
    { to: "/schedules", label: t("navSchedules") },
    { to: "/integrations", label: t("navIntegrations") },
    { to: "/stats", label: t("navStats") },
    { to: "/settings", label: t("navSettings") },
  ];
  // React Query：面板打开才拉未关闭故障。queryKey 复用 incidentKeys，认领后 invalidate 也能刷新这里。
  const incidentsQuery = useQuery({
    queryKey: [...incidentKeys.all, "open"],
    enabled: open,
    queryFn: fetchOpenIncidents,
  });
  const monitorsQuery = useQuery({
    queryKey: [...monitorKeys.all, "palette"],
    enabled: open,
    queryFn: () => apiJson<ListResponse<Monitor>>("/api/v1/monitors?page_size=100"),
  });

  // 全局监听 ⌘K / Ctrl+K。面板挂在 AppShell，所以每个业务页都能打开。
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key.toLowerCase() !== "k") return;
      if (!(event.metaKey || event.ctrlKey)) return;
      // 拦住浏览器默认的“搜索/地址栏”快捷键，改成开关命令面板。
      event.preventDefault();
      setOpen((current) => !current);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  // 顶栏搜索框点一下也打开面板，不必先记住快捷键。
  useEffect(() => {
    const openPalette = () => setOpen(true);
    window.addEventListener("easy-oncall-open-palette", openPalette);
    return () => window.removeEventListener("easy-oncall-open-palette", openPalette);
  }, []);

  const needle = query.trim().toLowerCase();
  const searchingIncidents = open && incidentsQuery.isLoading;
  // 页面名本地过滤，不打接口。
  const pageMatches = useMemo(() => {
    if (!needle) return pages;
    return pages.filter((page) => page.label.toLowerCase().includes(needle));
  }, [needle, pages]);

  // 故障在前端过滤：标题、告警名、id、级别、状态都能搜到。
  const monitorMatches = useMemo(() => {
    const items = monitorsQuery.data?.items ?? [];
    if (!needle) return items.slice(0, 6);
    return items.filter((item) => item.name.toLowerCase().includes(needle)).slice(0, 6);
  }, [monitorsQuery.data, needle]);

  const matches = useMemo(() => {
    const items = incidentsQuery.data ?? [];
    // 没输入时只展示前 8 条，避免面板被长列表撑满。
    if (!needle) return items.slice(0, 8);
    return items
      .filter((item) => {
        const haystack = `${item.title} ${item.alert_name ?? ""} ${item.id} ${item.severity} ${item.status}`.toLowerCase();
        return haystack.includes(needle);
      })
      .slice(0, 8);
  }, [incidentsQuery.data, needle]);

  return (
    <CommandDialog
      open={open}
      onOpenChange={setOpen}
      title={t("commandTitle")}
      description={t("commandPlaceholder")}
      // 自己做过滤，因为故障搜索要同时匹配标题、ID、级别，不能只靠 cmdk 默认的 value 匹配。
      shouldFilter={false}
    >
      <CommandInput placeholder={t("commandPlaceholder")} value={query} onValueChange={setQuery} />
      <CommandList>
        <CommandEmpty>
          {searchingIncidents ? t("commandSearching") : t("commandEmpty")}
        </CommandEmpty>
        {/* 页面组：选中后 navigate 并关掉面板。 */}
        <CommandGroup heading={t("commandPages")}>
          {pageMatches.map((page) => (
            <CommandItem
              key={page.to}
              value={page.label}
              onSelect={() => {
                navigate(page.to);
                setOpen(false);
              }}
            >
              {page.label}
            </CommandItem>
          ))}
        </CommandGroup>
        {/* 故障组：选中后跳到 /incidents?incident=，故障页会据此打开抽屉。 */}
        <CommandGroup heading={t("commandMonitors")}>
          {monitorMatches.map((monitor) => (
            <CommandItem
              key={monitor.id}
              value={monitor.name}
              onSelect={() => {
                navigate(`/monitors?monitor=${encodeURIComponent(monitor.id)}`);
                setOpen(false);
                setQuery("");
              }}
            >
              {monitor.name}
            </CommandItem>
          ))}
        </CommandGroup>
        <CommandGroup heading={t("commandIncidents")}>
          {searchingIncidents ? (
            <CommandItem value={t("commandSearching")} disabled>
              {t("commandSearching")}
            </CommandItem>
          ) : null}
          {incidentsQuery.isError ? (
            <CommandItem value={t("commandSearchFailed")} disabled>
              {t("commandSearchFailedNext")}
            </CommandItem>
          ) : null}
          {matches.map((incident) => (
            <CommandItem
              key={incident.id}
              value={`${incident.title} ${incident.id} ${incident.alert_name ?? ""} ${incident.severity} ${incident.status}`}
              onSelect={() => {
                // 用查询参数打开故障页抽屉，刷新后仍能回到同一条故障。
                navigate(`/incidents?incident=${encodeURIComponent(incident.id)}`);
                setOpen(false);
                setQuery("");
              }}
            >
              {displayIncidentTitle(incident.title, locale)}
              <span className="ml-2 font-data text-xs text-muted-foreground">{incident.severity}</span>
            </CommandItem>
          ))}
        </CommandGroup>
        {onLogout ? (
          <CommandGroup heading={t("commandAccount")}>
            <CommandItem
              value={t("logout")}
              onSelect={() => {
                setOpen(false);
                setQuery("");
                onLogout();
              }}
            >
              {t("logout")}
            </CommandItem>
          </CommandGroup>
        ) : null}
      </CommandList>
    </CommandDialog>
  );
}
