import { useEffect, useState } from "react";
import { useNavigate } from "react-router";
import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/command";

const pages = [
  { to: "/", label: "值班台" },
  { to: "/incidents", label: "故障" },
  { to: "/schedules", label: "排班" },
  { to: "/stats", label: "统计" },
  { to: "/settings", label: "设置" },
];

export function CommandPalette() {
  const [open, setOpen] = useState(false);
  const navigate = useNavigate();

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

  return (
    <CommandDialog open={open} onOpenChange={setOpen} title="命令面板" description="搜索故障或跳转页面">
      <CommandInput placeholder="搜索故障或跳转页面" />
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
          <CommandItem value="搜索故障" disabled>
            故障搜索将在处理页接入，先打开故障列表查看。
          </CommandItem>
        </CommandGroup>
      </CommandList>
    </CommandDialog>
  );
}
