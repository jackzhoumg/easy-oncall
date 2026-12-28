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
import type { Incident } from "@/features/incidents/types";
import { apiJson, type ListResponse } from "@/lib/api";

const pages = [
  { to: "/", label: "值班台" },
  { to: "/incidents", label: "故障" },
  { to: "/schedules", label: "排班" },
  { to: "/stats", label: "统计" },
  { to: "/settings", label: "设置" },
];

export function CommandPalette() {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const navigate = useNavigate();
  const incidentsQuery = useQuery({
    queryKey: ["incidents", "palette"],
    enabled: open,
    queryFn: () => apiJson<ListResponse<Incident>>("/api/v1/incidents?page=1&page_size=100"),
  });

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key.toLowerCase() !== "k") return;
      if (!(event.metaKey || event.ctrlKey)) return;
      event.preventDefault();
      setOpen((current) => !current);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  const matches = useMemo(() => {
    const items = incidentsQuery.data?.items ?? [];
    const needle = query.trim().toLowerCase();
    if (!needle) return items.slice(0, 8);
    return items
      .filter((item) => {
        const haystack = `${item.title} ${item.alert_name ?? ""} ${item.id} ${item.severity} ${item.status}`.toLowerCase();
        return haystack.includes(needle);
      })
      .slice(0, 8);
  }, [incidentsQuery.data, query]);

  return (
    <CommandDialog open={open} onOpenChange={setOpen} title="命令面板" description="搜索故障或跳转页面">
      <CommandInput placeholder="搜索故障或跳转页面" value={query} onValueChange={setQuery} />
      <CommandList>
        <CommandEmpty>没有匹配结果。换个关键词，或从左侧入口进入对应页面。</CommandEmpty>
        <CommandGroup heading="页面">
          {pages.map((page) => (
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
        <CommandGroup heading="故障">
          {incidentsQuery.isError ? (
            <CommandItem value="故障搜索失败" disabled>
              故障搜索失败。关闭面板后检查网络，或打开故障列表查看。
            </CommandItem>
          ) : null}
          {matches.map((incident) => (
            <CommandItem
              key={incident.id}
              value={`${incident.title} ${incident.id}`}
              onSelect={() => {
                navigate(`/incidents?incident=${encodeURIComponent(incident.id)}`);
                setOpen(false);
                setQuery("");
              }}
            >
              {incident.title}
              <span className="ml-2 font-data text-xs text-muted-foreground">{incident.severity}</span>
            </CommandItem>
          ))}
        </CommandGroup>
      </CommandList>
    </CommandDialog>
  );
}
