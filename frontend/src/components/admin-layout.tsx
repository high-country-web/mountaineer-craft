import type { ReactNode } from "react";
import Head from "next/head";
import Link from "next/link";
import { useRouter } from "next/router";
import { Box, Flex, Heading, Text } from "@chakra-ui/react";
import { useSession } from "@/components/auth-provider";

export const adminLinks = [
  { href: "/admin", label: "Overview", description: "Current server health and resource usage." },
  {
    href: "/admin/styles",
    label: "Custom names",
    description: "Review nickname, tag and color requests.",
  },
  {
    href: "/admin/users",
    label: "Users",
    description: "Browse website users and view their account details.",
  },
  {
    href: "/admin/world-downloads",
    label: "World downloads",
    description: "Create a fresh download and follow backup progress.",
  },
  {
    href: "/admin/storage",
    label: "Storage",
    description: "Measure files and review the storage breakdown.",
  },
];

export default function AdminLayout({
  title,
  description,
  children,
}: {
  title: string;
  description?: string;
  children: ReactNode;
}) {
  const { user } = useSession();
  const { pathname } = useRouter();
  return (
    <Box
      as="main"
      minH="75vh"
      bg="#090909"
      color="#f5f5f5"
      fontFamily="Arial, Helvetica, sans-serif"
      px={{ base: 5, md: 10 }}
      py={{ base: 8, md: 14 }}
    >
      <Head>
        <title>{title} — Admin — Mountaineer Craft</title>
        <meta name="robots" content="noindex, nofollow" />
      </Head>
      <Box maxW="1100px" mx="auto">
        <Text color="#ffcc00" fontSize="14px" fontWeight="700" letterSpacing="2px" mb={3}>
          SERVER ADMIN
        </Text>
        <Heading as="h1" fontSize={{ base: "32px", md: "44px" }} fontWeight="500" mb={3}>
          {title}
        </Heading>
        {description && (
          <Text color="#bbbbbb" lineHeight="1.8" mb={5}>
            {description}
          </Text>
        )}
        <Flex as="nav" aria-label="Admin pages" wrap="wrap" gap={2} mb={8}>
          {adminLinks.map(({ href, label }) => {
            const active = href === "/admin" ? pathname === href : pathname.startsWith(href);
            return (
              <Link
                key={href}
                href={href}
                aria-current={active ? "page" : undefined}
                style={{
                  padding: "10px 16px",
                  borderRadius: 6,
                  border: "1px solid #ffffff30",
                  background: active ? "#ffcc00" : "#141414",
                  color: active ? "#111111" : "#f5f5f5",
                  fontWeight: 600,
                }}
              >
                {label}
              </Link>
            );
          })}
        </Flex>
        {user?.is_admin ? children : <Text>Checking admin access…</Text>}
      </Box>
    </Box>
  );
}
