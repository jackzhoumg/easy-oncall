import { Badge } from "@/components/ui/badge";

// P1/P2/P3 用不同颜色，值班人扫一眼就能分出紧急程度。颜色定义在全局 CSS 变量里。
const severityClass: Record<string, string> = {
  P1: "border-transparent bg-p1 text-white dark:text-[#3b0a08]",
  P2: "border-transparent bg-p2 text-white dark:text-[#3a2404]",
  P3: "border-transparent bg-p3 text-white dark:text-[#041428]",
};

/** 故障级别徽章。只接受已知的 P1/P2/P3，调用方需先做类型收窄。 */
export function SeverityBadge({ severity }: { severity: "P1" | "P2" | "P3" }) {
  return (
    <Badge variant="outline" className={`rounded-sm px-1.5 font-data text-[11px] ${severityClass[severity]}`}>
      {severity}
    </Badge>
  );
}

/** 未认领徽章。Triggered 状态的故障需要尽快有人 ack，所以单独标出来。 */
export function UnackedBadge() {
  return (
    <Badge variant="outline" className="rounded-sm border-unacked/30 bg-unacked/12 font-medium text-unacked">
      未认领
    </Badge>
  );
}
