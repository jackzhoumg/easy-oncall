import { useState } from "react";
import { forbiddenCopy, StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { ChannelsPanel } from "@/features/settings/channels";
import { IntegrationsPanel } from "@/features/settings/integrations";
import { ServicesPanel } from "@/features/settings/services";
import { SilencesPanel } from "@/features/settings/silences";
import { UsersPanel } from "@/features/settings/users";
import type { SessionUser } from "@/lib/session";

const sections = [
  { id: "integrations", label: "接入" },
  { id: "services", label: "服务与路由" },
  { id: "channels", label: "通知渠道" },
  { id: "users", label: "用户绑定" },
  { id: "silences", label: "静默" },
] as const;

type SectionId = (typeof sections)[number]["id"];

export function SettingsPage({ user }: { user: SessionUser | null }) {
  const isAdmin = user?.role === "admin";
  const [section, setSection] = useState<SectionId>("integrations");
  const [createdKey, setCreatedKey] = useState<string | null>(null);

  if (!isAdmin) {
    return (
      <section className="space-y-4">
        <h1 className="text-2xl font-semibold">设置</h1>
        <StatusNotice title="无权限" nextStep={forbiddenCopy.settings} />
      </section>
    );
  }

  return (
    <section className="space-y-5">
      <div>
        <h1 className="text-2xl font-semibold">设置</h1>
        <p className="mt-1 text-sm text-muted-foreground">设置区与值班台分开。接入配置以桌面为主。</p>
      </div>
      <div className="flex flex-wrap gap-2">
        {sections.map((item) => (
          <Button
            key={item.id}
            type="button"
            variant={section === item.id ? "default" : "outline"}
            onClick={() => setSection(item.id)}
          >
            {item.label}
          </Button>
        ))}
      </div>
      {section === "integrations" ? (
        <IntegrationsPanel
          createdKey={createdKey}
          onCreatedKey={setCreatedKey}
          onDismissCreatedKey={() => setCreatedKey(null)}
        />
      ) : null}
      {section === "services" ? <ServicesPanel /> : null}
      {section === "channels" ? <ChannelsPanel /> : null}
      {section === "users" ? <UsersPanel /> : null}
      {section === "silences" ? <SilencesPanel /> : null}
    </section>
  );
}
