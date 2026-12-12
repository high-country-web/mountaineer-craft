import assert from "node:assert/strict";
import test from "node:test";

// Import utility code without real Discord settings or live network access.
for (const key of [
  "DISCORD_TOKEN",
  "DISCORD_CLIENT_ID",
  "DISCORD_GUILD_ID",
  "DISCORD_LOG_WEBHOOK_URL",
  "PLAN_API_URL",
  "PLAN_API_USERNAME",
  "PLAN_API_PASSWORD",
])
  process.env[key] = "offline-test";
const { planInstalledVersions, checkPlugins } = await import("../src/utils/pluginUpdates.ts");
const server = "11111111-1111-4111-8111-111111111111";
const json = (value) => Response.json(value);

test("discovers one server using networkMetadata and reads the latest plugin history", async () => {
  const calls = [];
  const versions = await planInstalledVersions(async (endpoint) => {
    calls.push(endpoint);
    if (endpoint === "/v1/networkMetadata") return json({ servers: [{ serverUUID: server }] });
    assert.equal(endpoint, `/v1/pluginHistory?server=${server}`);
    return json({
      history: [
        { name: "Plan", version: "5.9.3904", modified: 200 },
        { name: "Chunky", version: "1.5.66", modified: 100 },
        { name: "Plan", version: "5.8.0", modified: 10 },
      ],
    });
  }, "");
  assert.deepEqual(calls, ["/v1/networkMetadata", `/v1/pluginHistory?server=${server}`]);
  assert.equal(versions.get("plan"), "5.9.3904");
  const results = await checkPlugins(
    {
      schemaVersion: 1,
      minecraftVersion: null,
      plugins: [
        {
          name: "Plan",
          installedVersion: null,
          source: { type: "github", repo: "plan-player-analytics/Plan" },
        },
      ],
    },
    versions,
    async () => ({ tag_name: "5.9.3904", draft: false, prerelease: false }),
  );
  assert.equal(results[0].status, "up_to_date");
});

test("an explicit Plan server bypasses discovery", async () => {
  await planInstalledVersions(async (endpoint) => {
    assert.equal(endpoint, `/v1/pluginHistory?server=${server}`);
    return json({ history: [{ name: "Plan", version: "5.9.3904" }] });
  }, ` ${server} `);
});

test("automatic selection refuses missing, ambiguous and invalid servers", async () => {
  for (const servers of [
    [],
    [{ serverUUID: server }, { serverUUID: server }],
    [{ serverUUID: "invalid" }],
  ]) {
    let calls = 0;
    await assert.rejects(
      planInstalledVersions(async () => {
        calls++;
        return json({ servers });
      }, ""),
      /PLAN_SERVER_ID/,
    );
    assert.equal(calls, 1);
  }
});

test("HTTP 400 identifies the failing Plan operation", async () => {
  for (const configured of ["", server]) {
    await assert.rejects(
      planInstalledVersions(async () => {
        throw new Error("Plan API request failed: HTTP 400");
      }, configured),
      configured
        ? /Plan plugin history failed:.*HTTP 400/
        : /Plan server discovery failed:.*HTTP 400/,
    );
  }
});
