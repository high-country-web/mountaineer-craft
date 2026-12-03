import dotenv from "dotenv";

dotenv.config();

const {
  DISCORD_TOKEN,
  DISCORD_CLIENT_ID,
  DISCORD_GUILD_ID,
  DISCORD_LOG_WEBHOOK_URL,
  PLAYER_ANALYTICS_URL,
  PLAYER_ANALYTICS_USERNAME,
  PLAYER_ANALYTICS_PASSWORD,
  GITHUB_TOKEN,
  PLAN_SERVER_ID,
} = process.env;

const required = {
  DISCORD_TOKEN,
  DISCORD_CLIENT_ID,
  DISCORD_GUILD_ID,
  DISCORD_LOG_WEBHOOK_URL,
  PLAYER_ANALYTICS_URL,
  PLAYER_ANALYTICS_USERNAME,
  PLAYER_ANALYTICS_PASSWORD,
};

function validateRequired<T extends Record<string, string | undefined>>(
  values: T,
): asserts values is T & Record<keyof T, string> {
  const missing = Object.entries(values)
    .filter(([, value]) => !value?.trim())
    .map(([name]) => name);

  if (missing.length) {
    throw new Error(`Missing required environment variables: ${missing.join(", ")}`);
  }
}

validateRequired(required);

export const config = {
  ...required,
  GITHUB_TOKEN,
  PLAN_SERVER_ID,
};
