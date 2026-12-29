import { useState } from "react";
import { forbiddenCopy, StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { ChannelsPanel } from "@/features/settings/channels";
import { IntegrationsPanel } from "@/features/settings/integrations";
import { ServicesPanel } from "@/features/settings/services";
import { InhibitionsPanel } from "@/features/settings/inhibitions";
import { KBPanel } from "@/features/settings/kb";
import { SilencesPanel } from "@/features/settings/silences";
import { TokensPanel } from "@/features/settings/tokens";
import { OIDCPanel } from "@/features/settings/oidc";
import { UsersPanel } from "@/features/settings/users";
import type { SessionUser } from "@/lib/session";

/** 设置页分区。用按钮切换，不写进路由，刷新后回到默认的“接入”。 */
const sections = [
  { id: "integrations", label: "接入" },
  { id: "services", label: "服务与路由" },
  { id: "channels", label: "通知渠道" },
  { id: "users", label: "用户绑定" },
  { id: "oidc", label: "单点登录" },
  { id: "silences", label: "静默" },
  { id: "inhibitions", label: "抑制" },
  { id: "kb", label: "知识库" },
  { id: "tokens", label: "机器令牌" },
] as const;

/** 分区 id 从 sections 推导，避免手写字符串和按钮列表对不上。 */
type SectionId = (typeof sections)[number]["id"];

/**
 * 设置页仅管理员可进。用本地 state 切换分区，而不是再拆一层路由，
 * 因为这些配置都在同一页完成，刷新后回到默认的“接入”即可。
 */
export function SettingsPage({ user }: { user: SessionUser | null }) {
  const isAdmin = user?.role === "admin";
  const [section, setSection] = useState<SectionId>("integrations");
  // 接入密钥只在创建成功后显示一次，所以状态放在页面层，切走分区再回来仍能看到。
  const [createdKey, setCreatedKey] = useState<string | null>(null);

  if (!isAdmin) {
    return (
      <section className="space-y-4">
        <h1 className="text-xl font-semibold">设置</h1>
        <StatusNotice title="无权限" nextStep={forbiddenCopy.settings} />
      </section>
    );
  }

  return (
    <section className="space-y-5">
      <div>
        <h1 className="text-xl font-semibold">设置</h1>
        <p className="mt-1 text-sm text-muted-foreground">设置区与值班台分开。接入配置以桌面为主。</p>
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
              {item.label}
            </Button>
          ))}
        </div>
        <div className="min-w-0">
      {/* 接入密钥状态放在页面层：切走再回来仍能看到刚创建的一次性 key。 */}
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
