import { isPlayer, isPlayerSlug, type Player } from "./players";

export type MinecraftAccountData =
  | { status: "linked"; uuid: string; player: Player | null }
  | { status: "not_linked" | "not_configured" | "unavailable" };

export function isMinecraftAccount(value: unknown): value is MinecraftAccountData {
  if (!value || typeof value !== "object") return false;
  const data = value as Record<string, unknown>;
  if (["not_linked", "not_configured", "unavailable"].includes(data.status as string)) return true;
  return (
    data.status === "linked" &&
    typeof data.uuid === "string" &&
    isPlayerSlug(data.uuid) &&
    (data.player === null ||
      (isPlayer(data.player) && data.player.uuid.toLowerCase() === data.uuid.toLowerCase()))
  );
}
