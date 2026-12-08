export type WebsiteUser = {
  id: string;
  username: string;
  first_login: string;
  last_login: string;
  login_count: number;
  minecraft_uuid: string;
  link_checked_at: string;
};
export type AdminUsers = { users: WebsiteUser[]; total: number; page: number };
export function isAdminUsers(value: unknown): value is AdminUsers {
  if (!value || typeof value !== "object") return false;
  const report = value as AdminUsers;
  return (
    Number.isSafeInteger(report.total) &&
    report.total >= 0 &&
    Number.isSafeInteger(report.page) &&
    report.page >= 0 &&
    Array.isArray(report.users) &&
    report.users.length <= 50 &&
    report.users.every(
      (user) =>
        user &&
        /^[0-9]{17,20}$/.test(user.id) &&
        typeof user.username === "string" &&
        [user.first_login, user.last_login].every(
          (date) => typeof date === "string" && Number.isFinite(Date.parse(date)),
        ) &&
        Number.isSafeInteger(user.login_count) &&
        user.login_count >= 1 &&
        typeof user.minecraft_uuid === "string" &&
        typeof user.link_checked_at === "string",
    )
  );
}
