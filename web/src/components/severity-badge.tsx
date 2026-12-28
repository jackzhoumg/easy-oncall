import { Badge } from "@/components/ui/badge";

const severityClass: Record<string, string> = {
  P1: "border-p1/40 bg-p1/10 text-p1",
  P2: "border-p2/40 bg-p2/10 text-p2",
  P3: "border-p3/40 bg-p3/10 text-p3",
};

export function SeverityBadge({ severity }: { severity: "P1" | "P2" | "P3" }) {
  return (
    <Badge variant="outline" className={severityClass[severity]}>
      {severity}
    </Badge>
  );
}

export function UnackedBadge() {
  return (
    <Badge variant="outline" className="border-unacked/40 bg-unacked/10 text-unacked">
      未认领
    </Badge>
  );
}
