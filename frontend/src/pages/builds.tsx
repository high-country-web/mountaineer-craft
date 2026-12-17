import { useState } from "react";
import Image from "next/image";
import NextLink from "next/link";
import { Box, Button, Flex, Grid, Heading, Input, Link, Text } from "@chakra-ui/react";
import { LuBlocks, LuArrowUpRight } from "react-icons/lu";
import { PlayersLayout } from "@/components/players";
import { builds, searchBuilds } from "@/lib/builds";

export default function BuildsPage() {
  const [query, setQuery] = useState("");
  const results = searchBuilds(query);
  return (
    <PlayersLayout
      title="Build catalogue"
      description="Explore Mountaineer Craft builds and meet the players who built them."
    >
      <Text color="#ffcc00" fontSize="12px" fontWeight="700" letterSpacing="2px" mb={3}>
        MOUNTAINEER CRAFT
      </Text>
      <Heading
        as="h1"
        fontFamily="Georgia, serif"
        fontWeight="400"
        fontSize={{ base: "38px", md: "52px" }}
        mb={6}
      >
        Build catalogue
      </Heading>
      {builds.length === 0 ? (
        <Flex
          direction="column"
          align="center"
          textAlign="center"
          gap={4}
          py={14}
          px={6}
          bg="#151515"
          border="1px solid #ffffff16"
          rounded="xl"
        >
          <LuBlocks size={40} color="#ffcc00" aria-hidden />
          <Heading as="h2">Share the first build</Heading>
          <Text color="#bbbbbb" maxW="460px" lineHeight="1.7">
            Post a screenshot in Discord with the build’s name, a short description and the
            Minecraft names of everyone who helped.
          </Text>
          <Button asChild bg="#ffcc00" color="#090909">
            <a href="https://links.mountaineercraft.net/discord">
              Open Discord <LuArrowUpRight />
            </a>
          </Button>
        </Flex>
      ) : (
        <>
          <Flex align="center" gap={4} mb={6} wrap="wrap">
            <Input
              type="search"
              aria-label="Search by build or builder"
              placeholder="Search by build or builder"
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              maxW="400px"
              bg="#151515"
              borderColor="#ffffff30"
              size="lg"
            />
            <Text role="status" color="#bbbbbb">
              {results.length} {results.length === 1 ? "build" : "builds"}
            </Text>
          </Flex>
          {!results.length && (
            <Button variant="outline" color="#ffcc00" onClick={() => setQuery("")}>
              Clear search
            </Button>
          )}
          <Grid
            templateColumns={{
              base: "1fr",
              md: "repeat(2,minmax(0,1fr))",
              lg: "repeat(3,minmax(0,1fr))",
            }}
            gap={6}
          >
            {results.map(({ id, title, description, screenshot, builders }) => (
              <Box
                as="article"
                id={id}
                key={id}
                bg="#151515"
                border="1px solid #ffffff16"
                rounded="xl"
                overflow="hidden"
                css={{ "&:target": { borderColor: "#ffcc00" } }}
              >
                <Box asChild display="block" position="relative" aspectRatio={16 / 9}>
                  <a href={screenshot}>
                    <Image
                      src={screenshot}
                      alt={`View full screenshot of ${title}`}
                      fill
                      unoptimized
                      style={{ objectFit: "cover" }}
                    />
                  </a>
                </Box>
                <Box p={5} overflowWrap="anywhere">
                  <Heading as="h2" mb={2}>
                    {title}
                  </Heading>
                  <Flex gap={2} wrap="wrap" fontSize="14px">
                    Built by
                    {builders.map(({ uuid, name }) => (
                      <Link asChild key={uuid} color="#ffcc00">
                        <NextLink href={`/players/${uuid}`} prefetch={false}>
                          {name}
                        </NextLink>
                      </Link>
                    ))}
                  </Flex>
                  <Text mt={4} color="#bbbbbb" lineHeight="1.7">
                    {description}
                  </Text>
                </Box>
              </Box>
            ))}
          </Grid>
        </>
      )}
    </PlayersLayout>
  );
}
