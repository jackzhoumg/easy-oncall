import { useState, type FormEvent } from "react";
import { StatusNotice } from "@/components/status-notice";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useSettingsMutations, useUserDetailsQuery, type UserDetail } from "@/features/settings/queries";

const selectClass = "h-8 w-full rounded-lg border border-input bg-background px-2 text-sm";

/** 新建用户的空表单。角色默认 member，避免误建成管理员。 */
function defaultUserForm() {
  return {
    username: "",
    password: "",
    display_name: "",
    role: "member",
    wecom_userid: "",
    feishu_open_id: "",
    phone: "",
    email: "",
  };
}

/**
 * 用户与 IM 绑定。没有企微 userid / 飞书 open_id / 手机号时，应用私聊和群 @ 都发不出去。
 * 当前产品不支持解绑：已有绑定被清空时，前端直接拦住，不发请求。
 */
export function UsersPanel() {
  // React Query：用户详情列表。创建/更新成功后 invalidate ["users"]，故障页名单也会刷新。
  const usersQuery = useUserDetailsQuery();
  const mutations = useSettingsMutations();
  const [editing, setEditing] = useState<UserDetail | null>(null);
  const [unbindBlocked, setUnbindBlocked] = useState(false);
  const [form, setForm] = useState(defaultUserForm);

  /** 清空用户表单，并关掉解绑拦截提示。 */
  function resetForm() {
    setEditing(null);
    setUnbindBlocked(false);
    setForm(defaultUserForm());
  }

  /** 进入编辑。密码留空，提交时表示不改密码。 */
  function fill(user: UserDetail) {
    setEditing(user);
    setUnbindBlocked(false);
    setForm({
      username: user.username,
      password: "",
      display_name: user.display_name,
      role: user.role,
      wecom_userid: user.wecom_userid ?? "",
      feishu_open_id: user.feishu_open_id ?? "",
      phone: user.phone ?? "",
      email: user.email ?? "",
    });
  }

  /** 已有 IM 绑定被清空时返回 true。当前产品不支持解绑，提交前拦住。 */
  function clearedExistingBinding(user: UserDetail) {
    return (
      (Boolean(user.wecom_userid) && form.wecom_userid.trim() === "") ||
      (Boolean(user.feishu_open_id) && form.feishu_open_id.trim() === "") ||
      (Boolean(user.phone) && form.phone.trim() === "")
    );
  }

  /** 创建用户或保存绑定。编辑时先检查是否试图解绑。 */
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (editing) {
      if (clearedExistingBinding(editing)) {
        setUnbindBlocked(true);
        return;
      }
      setUnbindBlocked(false);
      await mutations.updateUser.mutateAsync({
        id: editing.id,
        body: {
          display_name: form.display_name,
          role: form.role,
          // 编辑时密码留空表示不改密码。
          password: form.password || undefined,
          wecom_userid: form.wecom_userid,
          feishu_open_id: form.feishu_open_id,
          phone: form.phone,
          email: form.email,
        },
      });
    } else {
      await mutations.createUser.mutateAsync({
        username: form.username.trim(),
        password: form.password,
        display_name: form.display_name.trim(),
        role: form.role,
        wecom_userid: form.wecom_userid,
        feishu_open_id: form.feishu_open_id,
        phone: form.phone,
        email: form.email,
      });
    }
    resetForm();
  }

  const items = usersQuery.data?.items ?? [];

  return (
    <section className="space-y-3">
      <div>
        <h2 className="text-base font-semibold">用户绑定</h2>
        <p className="mt-1 text-sm text-muted-foreground">绑定邮箱、企业微信 userid、飞书 open_id 和手机号后，才能匹配公司账号并收到应用私聊或被群机器人 @。</p>
      </div>
      {usersQuery.isLoading ? <p className="text-sm text-muted-foreground">正在加载用户</p> : null}
      {usersQuery.isError ? <StatusNotice title="用户加载失败" nextStep="检查网络后重试，或确认用户接口可用。" /> : null}
      {/* 用户列表：一眼能看出企微 / 飞书 / 手机是否已绑定，没绑就收不到对应通知。 */}
      {items.length > 0 ? (
        <ul className="divide-y divide-border rounded-md border border-border bg-card">
          {items.map((item) => (
            <li key={item.id} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm">
              <div>
                <p className="font-medium">
                  {item.display_name}
                  <span className="ml-2 font-data text-xs text-muted-foreground">{item.role}</span>
                </p>
                <p className="font-data text-xs text-muted-foreground">
                  {item.username} · 邮箱 {item.email || "未绑定"} · 企微 {item.wecom_userid || "未绑定"} · 飞书 {item.feishu_open_id || "未绑定"} · 手机{" "}
                  {item.phone || "未绑定"}
                </p>
              </div>
              <Button type="button" variant="outline" onClick={() => fill(item)}>
                编辑绑定
              </Button>
            </li>
          ))}
        </ul>
      ) : !usersQuery.isLoading && !usersQuery.isError ? (
        <StatusNotice title="还没有用户" nextStep="先创建管理员和值班成员，再绑定 IM 身份。" />
      ) : null}
      {/* 用户表单：新建要填用户名和密码；编辑时用户名不可改。 */}
      <form className="grid gap-3 rounded-md border border-border bg-card p-4 md:grid-cols-2" onSubmit={(event) => void submit(event)}>
        {!editing ? (
          <div className="space-y-1">
            <Label htmlFor="user-username">用户名</Label>
            <Input
              id="user-username"
              value={form.username}
              onChange={(event) => setForm({ ...form, username: event.target.value })}
              required
            />
          </div>
        ) : null}
        <div className="space-y-1">
          <Label htmlFor="user-display">显示名</Label>
          <Input
            id="user-display"
            value={form.display_name}
            onChange={(event) => setForm({ ...form, display_name: event.target.value })}
            required
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="user-password">{editing ? "新密码（可选）" : "密码"}</Label>
          <Input
            id="user-password"
            type="password"
            value={form.password}
            onChange={(event) => setForm({ ...form, password: event.target.value })}
            required={!editing}
          />
        </div>
        <label className="space-y-1 text-sm">
          角色
          <select className={selectClass} value={form.role} onChange={(event) => setForm({ ...form, role: event.target.value })}>
            <option value="member">member</option>
            <option value="admin">admin</option>
          </select>
        </label>
        <div className="space-y-1">
          <Label htmlFor="user-wecom">企业微信 userid</Label>
          <Input
            id="user-wecom"
            value={form.wecom_userid}
            onChange={(event) => setForm({ ...form, wecom_userid: event.target.value })}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="user-feishu">飞书 open_id</Label>
          <Input
            id="user-feishu"
            value={form.feishu_open_id}
            onChange={(event) => setForm({ ...form, feishu_open_id: event.target.value })}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="user-phone">手机号</Label>
          <Input id="user-phone" className="font-data" value={form.phone} onChange={(event) => setForm({ ...form, phone: event.target.value })} />
        </div>
        <div className="space-y-1">
          <Label htmlFor="user-email">邮箱</Label>
          <Input
            id="user-email"
            className="font-data"
            value={form.email}
            onChange={(event) => setForm({ ...form, email: event.target.value })}
          />
        </div>
        <div className="flex gap-2 md:col-span-2">
          <Button type="submit">{editing ? "保存绑定" : "创建用户"}</Button>
          {editing ? (
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                resetForm();
              }}
            >
              取消编辑
            </Button>
          ) : null}
        </div>
      </form>
      {unbindBlocked ? (
        <StatusNotice
          title="暂不支持解绑"
          nextStep="清空已有绑定不会生效。请改成新的企业微信 userid、飞书 open_id 或手机号后再保存。"
        />
      ) : null}
      {mutations.createUser.isError || mutations.updateUser.isError ? (
        <StatusNotice title="用户保存失败" nextStep="检查用户名是否重复，以及角色是否为 admin 或 member。" />
      ) : null}
    </section>
  );
}
