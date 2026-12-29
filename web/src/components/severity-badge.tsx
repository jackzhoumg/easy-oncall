import { Badge } from "@/components/ui/badge";

// P1/P2/P3 用不同颜色，值班人扫一眼就能分出紧急程度。颜色定义在全局 CSS 变量里。
const severityClass: Record<string, string> = {
  P1: "border-p1/40 bg-p1/10 text-p1",
  P2: "border-p2/40 bg-p2/10 text-p2",
  P3: "border-p3/40 bg-p3/10 text-p3",
};

/** 故障级别徽章。只接受已知的 P1/P2/P3，调用方需先做类型收窄。 */
export function SeverityBadge({ severity }: { severity: "P1" | "P2" | "P3" }) {
  return (
    <Badge variant="outline" className={severityClass[severity]}>
      {severity}
    </Badge>
  );
}

/** 未认领徽章。Triggered 状态的故障需要尽快有人 ack，所以单独标出来。 */
export function UnackedBadge() {
  return (
    <Badge variant="outline" className="border-unacked/40 bg-unacked/10 text-unacked">
      未认领
    </Badge>
  );
}
