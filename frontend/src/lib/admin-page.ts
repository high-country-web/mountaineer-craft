import type { GetServerSideProps } from "next";
import { fetchMemberSession, readCookie, SESSION_COOKIE } from "@/lib/auth-server";

export const getAdminPageProps: GetServerSideProps = async ({ req, res, resolvedUrl }) => {
  res.setHeader("Cache-Control", "private, no-store");
  const next = encodeURIComponent(resolvedUrl);
  const redirect = (path: string) => ({
    redirect: { destination: `${path}?next=${next}`, permanent: false },
  });
  const token = readCookie(req.headers.cookie, SESSION_COOKIE);
  if (!token) return redirect("/login");
  try {
    const response = await fetchMemberSession(token);
    if (response.status === 401) return redirect("/login");
    if (response.status === 403) return redirect("/join-discord");
    if (!response.ok) return redirect("/access-unavailable");
    const member = await response.json();
    if (member.in_guild !== true || member.is_admin !== true)
      return { redirect: { destination: "/me", permanent: false } };
    return { props: {} };
  } catch {
    return redirect("/access-unavailable");
  }
};
