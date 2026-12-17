import { Box, Flex, Grid, Link, Text } from "@chakra-ui/react";
import { LuArrowUpRight, LuExternalLink, LuPickaxe } from "react-icons/lu";
import NextLink from "next/link";

const groups = [
  {
    title: "Explore",
    links: [
      { label: "Getting started", href: "/wiki/getting-started" },
      { label: "Server wiki", href: "/wiki" },
      { label: "Build catalogue", href: "/builds" },
      { label: "Live world map", href: "https://links.mountaineercraft.net/map" },
    ],
  },
  {
    title: "Community",
    links: [
      { label: "Join our Discord", href: "https://links.mountaineercraft.net/discord" },
      { label: "Frequently asked questions", href: "/faq" },
      { label: "Support & world downloads", href: "/support" },
    ],
  },
];

export default function Footer() {
  return (
    <Box
      as="footer"
      bg="#0c0c0c"
      color="#a5a5a5"
      fontFamily="Arial, Helvetica, sans-serif"
      borderTop="1px solid #ffffff14"
      css={{ "& a:focus-visible": { outline: "2px solid #ffcc00", outlineOffset: "5px" } }}
    >
      <Box maxW="1280px" mx="auto" px={{ base: "20px", md: "28px", lg: "48px" }}>
        <Grid
          templateColumns={{ base: "1fr", md: "1.1fr 1fr" }}
          gap={{ base: "36px", md: "64px" }}
          py={{ base: "36px", md: "48px" }}
        >
          <Box>
            <Link asChild color="#f5f5f5" textDecoration="none" _hover={{ color: "#ffcc00" }}>
              <NextLink href="/" aria-label="Mountaineer Craft home">
                <Flex align="center" gap="12px">
                  <Flex
                    align="center"
                    justify="center"
                    boxSize="40px"
                    border="1px solid #ffcc0038"
                    borderRadius="10px"
                    bg="#ffcc0009"
                    color="#ffcc00"
                    flexShrink={0}
                  >
                    <LuPickaxe size={21} aria-hidden="true" />
                  </Flex>
                  <Text fontSize="18px" fontWeight="700" letterSpacing="-.4px">
                    Mountaineer Craft
                  </Text>
                </Flex>
              </NextLink>
            </Link>
            <Text
              mt="20px"
              color="#deded9"
              fontFamily="Georgia, 'Times New Roman', serif"
              fontSize={{ base: "23px", md: "26px" }}
              lineHeight="1.45"
              letterSpacing="-.4px"
            >
              A place to build.
              <br />A place to belong.
            </Text>
            <Link
              asChild
              mt="16px"
              color="#ffcc00"
              fontSize="13px"
              gap="6px"
              _hover={{ textDecoration: "underline", textUnderlineOffset: "4px" }}
            >
              <NextLink href="/wiki/guides/connect-to-server">
                Java & Bedrock welcome <LuArrowUpRight aria-hidden="true" />
              </NextLink>
            </Link>
          </Box>
          <Grid
            as="nav"
            aria-label="Footer navigation"
            templateColumns="repeat(2, minmax(0, 1fr))"
            gap={{ base: "20px", md: "32px" }}
            pt={{ base: 0, md: "6px" }}
          >
            {groups.map((group) => (
              <Box key={group.title}>
                <Text
                  color="#e8e8e8"
                  fontSize="11px"
                  fontWeight="700"
                  letterSpacing="1.6px"
                  textTransform="uppercase"
                  mb="16px"
                >
                  {group.title}
                </Text>
                <Flex direction="column" align="flex-start" gap="12px">
                  {group.links.map(({ label, href }) => (
                    <Link
                      key={href}
                      asChild
                      color="#a5a5a5"
                      fontSize="13px"
                      lineHeight="1.6"
                      _hover={{ color: "#ffcc00", textDecoration: "none" }}
                    >
                      <NextLink href={href}>{label}</NextLink>
                    </Link>
                  ))}
                </Flex>
              </Box>
            ))}
          </Grid>
        </Grid>
        <Flex
          borderTop="1px solid #ffffff12"
          py="20px"
          direction={{ base: "column", md: "row" }}
          justify="space-between"
          gap="10px"
          fontSize="11px"
          lineHeight="1.7"
          color="#858585"
        >
          <Text>Not affiliated with Mojang or Microsoft.</Text>
          <Text>
            Provided by{" "}
            <Link
              href="https://highcountryweb.dev/"
              target="_blank"
              rel="noopener noreferrer"
              color="#c4c4c4"
              fontWeight="600"
              gap="5px"
              _hover={{ color: "#ffcc00" }}
              aria-label="High Country Web (opens in a new tab)"
            >
              High Country Web <LuExternalLink size={12} aria-hidden="true" />
            </Link>
          </Text>
        </Flex>
      </Box>
    </Box>
  );
}
