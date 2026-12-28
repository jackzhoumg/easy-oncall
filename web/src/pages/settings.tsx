import { emptyCopy, errorCopy, forbiddenCopy, StatusNotice } from "@/components/status-notice";
import type { SessionUser } from "@/lib/session";

export function SettingsPage({ user }: { user: SessionUser | null }) {
  const isAdmin = user?.role === "admin";

  return (
    <section className="space-y-4">
      <h1 className="text-2xl font-semibold">设置</h1>
      {isAdmin ? (
        <>
          <StatusNotice title="空列表" nextStep={emptyCopy.settings} />
          <StatusNotice title="加载失败时" nextStep={errorCopy.settings} />
        </>
      ) : (
        <StatusNotice title="无权限" nextStep={forbiddenCopy.settings} />
      )}
    </section>
  );
}
