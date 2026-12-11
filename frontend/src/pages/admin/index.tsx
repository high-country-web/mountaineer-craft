import Link from "next/link";
import { Box, Grid, Heading, Text } from "@chakra-ui/react";
import AdminLayout, { adminLinks } from "@/components/admin-layout";
import AdminServerSnapshot from "@/components/admin-server-snapshot";

export default function AdminPage() {
  return (
    <AdminLayout
      title="Server dashboard"
      description="Check the server at a glance, then open a section to manage it."
    >
      <AdminServerSnapshot />
      <Heading as="h2" fontSize="24px" mt={9} mb={4}>
        Manage the server
      </Heading>
      <Grid templateColumns={{ base: "1fr", md: "repeat(3, minmax(0, 1fr))" }} gap={4}>
        {adminLinks
          .filter((link) => link.href !== "/admin")
          .map(({ href, label, description }) => (
            <Link key={href} href={href} style={{ display: "block", height: "100%" }}>
              <Box
                h="full"
                p={6}
                bg="#141414"
                border="1px solid #ffffff20"
                borderRadius="10px"
                _hover={{ borderColor: "#ffcc00" }}
              >
                <Heading as="h3" color="#ffcc00" fontSize="20px" mb={3}>
                  {label} →
                </Heading>
                <Text color="#bbbbbb" lineHeight="1.8">
                  {description}
                </Text>
              </Box>
            </Link>
          ))}
      </Grid>
    </AdminLayout>
  );
}

export { getAdminPageProps as getServerSideProps } from "@/lib/admin-page";
