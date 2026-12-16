import AdminLayout from "@/components/admin-layout";
import { StyledName, type Style } from "@/components/name-style";
import { useEffect, useState } from "react";
import { Box, Text, Button, Flex } from "@chakra-ui/react";
import Link from "next/link";
type Request = Style & {
  id: number;
  user: string;
  username: string;
  uuid: string;
  revoked: boolean;
};
export default function Styles() {
  const [rows, setRows] = useState<Request[]>([]),
    [message, setMessage] = useState("Loading…"),
    [busy, setBusy] = useState(false);
  const url = "/api/styles?admin=queue";
  useEffect(() => {
    let active = true;
    fetch(url, { cache: "no-store" })
      .then(async (r) => {
        if (!r.ok) throw Error();
        const list = await r.json();
        if (active) {
          setRows(list);
          setMessage("");
        }
      })
      .catch(() => {
        if (active) setMessage("Unable to load requests.");
      });
    return () => {
      active = false;
    };
  }, []);
  async function decide(id: number, action: string) {
    setBusy(true);
    try {
      const r = await fetch(url, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ id, action }),
      });
      if (!r.ok) throw Error();
      setRows((prev) => prev.filter((row) => row.id !== id));
      setMessage("");
    } catch {
      setMessage("Could not update. Refresh and check the account link and purchase.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <AdminLayout
      title="Custom names"
      description="Check the linked player and reject impersonation. Apply approved changes in Minecraft before confirming here."
    >
      <Text role="status">{message || (!rows.length ? "No requests waiting." : "")}</Text>
      {rows.map((row) => (
        <Box key={row.id} my={4} bg="#161616" borderRadius="lg" p={6}>
          <Link href={"/admin/users/" + row.user}>
            {row.username} · {row.user} →
          </Link>
          <Text my={2} overflowWrap="anywhere">
            Minecraft UUID · {row.uuid}
          </Text>
          <Text fontSize="xl" fontWeight="bold">
            <StyledName value={row} name="Minecraft username" />
          </Text>
          {row.revoked ? (
            <Text>Purchase reversed. Decline this request.</Text>
          ) : (
            <>
              <Text mt={3}>LuckPerms cosmetic prefix · weight 300</Text>
              <code>
                {row.tag ? "&" + row.color + "[" + row.tag + "] &" + row.color : "&" + row.color}
              </code>
              <Text>Essentials nickname · {row.nickname || "Clear custom nickname"}</Text>
              <Text color="#aaa">
                Preserve all rank and moderation nodes. Verify the result in game first.
              </Text>
            </>
          )}
          <Flex mt={4} wrap="wrap" gap={3}>
            <Button
              bg="#ffcc00"
              color="#111"
              disabled={busy || row.revoked}
              onClick={() => void decide(row.id, "applied")}
            >
              Applied in game · use 1 selection
            </Button>
            <Button disabled={busy} onClick={() => void decide(row.id, "declined")}>
              Decline · keep selection
            </Button>
          </Flex>
        </Box>
      ))}
    </AdminLayout>
  );
}
export { getAdminPageProps as getServerSideProps } from "@/lib/admin-page";
