import { useState } from "react";
import { forbiddenCopy, StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { ServicesPanel } from "@/features/settings/services";
import { InhibitionsPanel } from "@/features/settings/inhibitions";
import { KBPanel } from "@/features/settings/kb";
import { SilencesPanel } from "@/features/settings/silences";
import { TokensPanel } from "@/features/settings/tokens";
import { OIDCPanel } from "@/features/settings/oidc";
import { UsersPanel } from "@/features/settings/users";
import { useLocale } from "@/lib/i18n";
import type { SessionUser } from "@/lib/session";

/** 设置页分区。用按钮切换，不写进路由，刷新后回到默认的“接入”。 */
const sections = [
  { id: "services", label: "settingsServices" },
  { id: "users", label: "settingsUsers" },
  { id: "oidc", label: "settingsOidc" },
  { id: "silences", label: "settingsSilences" },
  { id: "inhibitions", label: "settingsInhibitions" },
  { id: "kb", label: "settingsKb" },
  { id: "tokens", label: "settingsTokens" },
] as const;

/** 分区 id 从 sections 推导，避免手写字符串和按钮列表对不上。 */
type SectionId = (typeof sections)[number]["id"];

/**
 * 设置页仅管理员可进。用本地 state 切换分区，而不是再拆一层路由，
 * 因为这些配置都在同一页完成，刷新后回到默认的“接入”即可。
 */
export function SettingsPage({ user }: { user: SessionUser | null }) {
  const { t } = useLocale();
  const isAdmin = user?.role === "admin";
  const [section, setSection] = useState<SectionId>("services");

  if (!isAdmin) {
    return (
      <section className="space-y-4">
        <h1 className="text-lg font-medium tracking-tight">{t("settingsTitle")}</h1>
        <StatusNotice title={t("forbidden")} nextStep={forbiddenCopy.settings} />
      </section>
    );
  }

  return (
    <section className="space-y-5">
      <div>
        <h1 className="text-lg font-medium tracking-tight">{t("settingsTitle")}</h1>
        <p className="mt-1 text-sm text-muted-foreground">{t("settingsLead")}</p>
      </div>
      {/* 分区切换：一次只挂载当前面板，避免多个设置查询同时打满。桌面用左侧目录，手机仍横排。 */}
      <div className="grid gap-4 lg:grid-cols-[11rem_minmax(0,1fr)]">
        <div className="surface flex flex-wrap gap-1 p-2 lg:flex-col">
          {sections.map((item) => (
            <Button
              key={item.id}
              type="button"
              variant={section === item.id ? "default" : "ghost"}
              className="justify-start"
              onClick={() => setSection(item.id)}
            >
              {t(item.label)}
            </Button>
          ))}
        </div>
        <div className="min-w-0">
      {section === "services" ? <ServicesPanel /> : null}
      {section === "users" ? <UsersPanel /> : null}
      {section === "oidc" ? <OIDCPanel /> : null}
      {section === "silences" ? <SilencesPanel /> : null}
      {section === "inhibitions" ? <InhibitionsPanel /> : null}
      {section === "kb" ? <KBPanel /> : null}
      {section === "tokens" ? <TokensPanel /> : null}
        </div>
      </div>
    </section>
  );
}
