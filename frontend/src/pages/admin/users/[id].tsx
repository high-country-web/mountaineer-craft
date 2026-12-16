import { NameStyle } from "@/components/name-style";
import { useEffect, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/router";
import { Box, Button, Heading, Text } from "@chakra-ui/react";
import AdminLayout from "@/components/admin-layout";
import { isAdminUsers, type WebsiteUser } from "@/lib/admin-users";

export default function AdminUserPage() {
  const { query } = useRouter();
  const [user, setUser] = useState<WebsiteUser | null>(null);
  const [error, setError] = useState("");
  const [refresh, setRefresh] = useState(0);
  useEffect(() => {
    if (typeof query.id !== "string") return;
    let disposed = false;
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), 20000);
    async function load() {
      setUser(null);
      setError("");
      try {
        const response = await fetch(`/api/admin/users/${encodeURIComponent(query.id as string)}`, {
          cache: "no-store",
          signal: controller.signal,
        });
        if (response.status === 404) throw new Error("This website user could not be found.");
        if (!response.ok)
          throw new Error("Couldn’t load this user. Check your admin access and try again.");
        const data: unknown = await response.json();
        if (!isAdminUsers({ users: [data], total: 1, page: 0 }))
          throw new Error("User information is unavailable.");
        if (!disposed) setUser(data as WebsiteUser);
      } catch (failure) {
        if (!disposed)
          setError(failure instanceof Error ? failure.message : "User information is unavailable.");
      } finally {
        clearTimeout(timeout);
      }
    }
    void load();
    return () => {
      disposed = true;
      controller.abort();
      clearTimeout(timeout);
    };
  }, [query.id, refresh]);
  return (
    <AdminLayout
      title={user?.username ?? "User details"}
      description="Website sign-in history and linked Minecraft account."
    >
      <Link href="/admin/users" style={{ color: "#ffcc00", textDecoration: "underline" }}>
        ← All users
      </Link>
      <Box
        mt={5}
        p={{ base: 5, md: 7 }}
        bg="#141414"
        border="1px solid #ffffff20"
        borderRadius="10px"
      >
        {error ? (
          <Text role="alert" color="#ffba93">
            {error}
          </Text>
        ) : !user ? (
          <Text role="status">Loading user…</Text>
        ) : (
          <>
            <Heading as="h2" fontSize="22px" mb={5}>
              Account details
            </Heading>
            <Box as="dl">
              {[
                ["Discord username", user.username],
                ["Discord ID", user.id],
                ["First sign-in", new Date(user.first_login).toLocaleString()],
                ["Last sign-in", new Date(user.last_login).toLocaleString()],
                ["Sign-ins", user.login_count.toLocaleString()],
                [
                  "Minecraft UUID",
                  user.minecraft_uuid || (user.link_checked_at ? "Not linked" : "Not checked"),
                ],
                [
                  "Minecraft link checked",
                  user.link_checked_at
                    ? new Date(user.link_checked_at).toLocaleString()
                    : "Not checked",
                ],
              ].map(([label, value]) => (
                <Box key={label} py={3} borderTop="1px solid #ffffff15">
                  <Text as="dt" color="#bbbbbb" fontSize="14px">
                    {label}
                  </Text>
                  <Text as="dd" overflowWrap="anywhere" mt={1}>
                    {value}
                  </Text>
                </Box>
              ))}
            </Box>
            <NameStyle key={user.id} admin={user.id} name={user.username} />
          </>
        )}
        <Button
          mt={5}
          onClick={() => setRefresh((value) => value + 1)}
          variant="outline"
          color="inherit"
        >
          Refresh user
        </Button>
      </Box>
    </AdminLayout>
  );
}

export { getAdminPageProps as getServerSideProps } from "@/lib/admin-page";
