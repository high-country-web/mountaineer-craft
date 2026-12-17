import type { Player } from "./players";

type Builder = Pick<Player, "uuid" | "name">;

export type Build = {
  id: string;
  title: string;
  description: string;
  screenshot: `/builds/${string}`;
  builders: [Builder, ...Builder[]];
};

// Use a unique URL slug for id, a screenshot in public/builds and the UUID
// from each builder's /players/<uuid> profile. Names are credited as published.
export const builds: Build[] = [];

export function buildsByPlayer(uuid: string) {
  return builds.filter((build) =>
    build.builders.some((builder) => builder.uuid.toLowerCase() === uuid.toLowerCase()),
  );
}

export function searchBuilds(query: string) {
  const term = query.trim().toLowerCase();
  return builds.filter(({ title, builders }) =>
    [title, ...builders.map(({ name }) => name)].some((value) =>
      value.toLowerCase().includes(term),
    ),
  );
}
