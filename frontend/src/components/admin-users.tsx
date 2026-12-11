import { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { Box, Button, Flex, Heading, Text } from "@chakra-ui/react";
import { isAdminUsers, type AdminUsers } from "@/lib/admin-users";

export default function AdminUsersCard() {
  const [data, setData] = useState<AdminUsers | null>(null);
  const [page, setPage] = useState(0);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const load = useCallback(async () => {
    setBusy(true);
    try {
      const response = await fetch(`/api/admin/users?page=${page}`, {
        cache: "no-store",
        signal: AbortSignal.timeout(20000),
      });
      if (!response.ok)
        throw new Error(
          "Couldn’t load website users. Check your admin access and database connection.",
        );
      const users: unknown = await response.json();
      if (!isAdminUsers(users)) throw new Error("Website user information is unavailable.");
      setData(users);
      setError("");
    } catch (failure) {
      setError(
        failure instanceof Error ? failure.message : "Website user information is unavailable.",
      );
    } finally {
      setBusy(false);
    }
  }, [page]);
  useEffect(() => {
    const initial = window.setTimeout(() => void load(), 0);
    return () => window.clearTimeout(initial);
  }, [load]);
  return (
    <Box
      p={{ base: 5, md: 7 }}
      border="1px solid #ffffff20"
      borderRadius="10px"
      bg="#141414"
      mb={8}
    >
      <Flex justify="space-between" align="center" wrap="wrap" gap={3} mb={3}>
        <Heading as="h2" fontSize="22px">
          Website users{data ? ` (${data.total})` : ""}
        </Heading>
        <Button
          onClick={() => void load()}
          disabled={busy}
          variant="outline"
          color="inherit"
          borderColor="#ffffff40"
        >
          {busy ? "Loading…" : "Refresh users"}
        </Button>
      </Flex>
      <Text color="#bbbbbb" mb={4}>
        People who have signed in, newest login first. Records begin with the first sign-in after
        this feature is deployed.
      </Text>
      {error && (
        <Text role="alert" color="#ffba93" mb={4}>
          {error}
        </Text>
      )}
      <Box overflowX="auto">
        <table style={{ width: "100%", borderCollapse: "collapse", textAlign: "left" }}>
          <thead>
            <tr>
              {["Discord user", "First sign-in", "Last sign-in", "Sign-ins", "Minecraft link"].map(
                (label) => (
                  <th key={label} style={{ padding: "12px", whiteSpace: "nowrap" }}>
                    {label}
                  </th>
                ),
              )}
            </tr>
          </thead>
          <tbody>
            {data?.users.map((user) => (
              <tr key={user.id} style={{ borderTop: "1px solid #ffffff20" }}>
                <td style={{ padding: "12px" }}>
                  <Link
                    href={`/admin/users/${user.id}`}
                    style={{ color: "#ffcc00", textDecoration: "underline" }}
                  >
                    {user.username}
                  </Link>
                  <Text color="#bbbbbb" fontSize="12px">
                    {user.id}
                  </Text>
                </td>
                <td style={{ padding: "12px" }}>{new Date(user.first_login).toLocaleString()}</td>
                <td style={{ padding: "12px" }}>{new Date(user.last_login).toLocaleString()}</td>
                <td style={{ padding: "12px" }}>{user.login_count}</td>
                <td style={{ padding: "12px" }}>
                  <Text fontSize="13px">
                    {user.minecraft_uuid || (user.link_checked_at ? "Not linked" : "Not checked")}
                  </Text>
                  {user.link_checked_at && (
                    <Text color="#bbbbbb" fontSize="12px">
                      Checked {new Date(user.link_checked_at).toLocaleString()}
                    </Text>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </Box>
      {data && !data.users.length && (
        <Text color="#bbbbbb" my={4}>
          No website users on this page yet.
        </Text>
      )}
      <Flex gap={3} align="center" mt={4}>
        <Button
          onClick={() => setPage(page - 1)}
          disabled={busy || page === 0}
          variant="outline"
          color="inherit"
        >
          Previous
        </Button>
        <Text>Page {(data?.page ?? page) + 1}</Text>
        <Button
          onClick={() => setPage(page + 1)}
          disabled={busy || !data || (page + 1) * 50 >= data.total}
          variant="outline"
          color="inherit"
        >
          Next
        </Button>
      </Flex>
    </Box>
  );
}
