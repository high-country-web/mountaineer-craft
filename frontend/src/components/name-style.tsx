import { useState, useEffect } from "react";
import { Box, Button, Flex, Heading, Input, Text } from "@chakra-ui/react";
import Link from "next/link";

export type Style = { tag: string; nickname: string; color: string; tag_color: string };
type Account = {
  enabled: boolean;
  remaining: number;
  current: Style | null;
  latest: (Style & { status: string }) | null;
  purchases: {
    legacy: boolean;
    remaining: number;
    date: string;
    cents: number;
    revoked: boolean;
  }[];
  donations: { date?: number; cents: number; monthly: boolean; reversed: boolean }[];
};
const shades = [
  "000000",
  "0000aa",
  "00aa00",
  "00aaaa",
  "aa0000",
  "aa00aa",
  "ffaa00",
  "aaaaaa",
  "555555",
  "5555ff",
  "55ff55",
  "55ffff",
  "ff5555",
  "ff55ff",
  "ffff55",
  "ffffff",
];
const names = [
  "Black",
  "Dark blue",
  "Dark green",
  "Dark aqua",
  "Dark red",
  "Purple",
  "Gold",
  "Gray",
  "Dark gray",
  "Blue",
  "Green",
  "Aqua",
  "Red",
  "Pink",
  "Yellow",
  "White",
];
const hex = (code: string) => "#" + shades[parseInt(code, 16)];
export function StyledName({ value, name }: { value?: Style | null; name: string }) {
  if (!value) return <>{name}</>;
  return (
    <span style={{ textShadow: "0 0 2px #888" }}>
      {value.tag && <span style={{ color: hex(value.tag_color) }}>[{value.tag}] </span>}
      <span style={{ color: hex(value.color) }}>{value.nickname || name}</span>
    </span>
  );
}
const messages: Record<string, string> = {
  link_required: "Link Minecraft first, then try again.",
  invalid_style: "Use letters, numbers or underscores only. Staff and rank names are reserved.",
  unchanged: "Choose a different design first.",
  pending: "A request is already waiting for review.",
  no_selections: "You have no selections left.",
  already_imported: "A past purchase is already recorded.",
};
function Palette({ selected, choose }: { selected: string; choose: (c: string) => void }) {
  return (
    <Flex gap={2} wrap="wrap" my={3}>
      {shades.map((shade, i) => {
        const code = i.toString(16);
        return (
          <button
            key={shade}
            type="button"
            title={names[i]}
            aria-label={names[i]}
            aria-pressed={selected === code}
            onClick={() => choose(code)}
            style={{
              width: 30,
              height: 30,
              background: "#" + shade,
              border: "1px solid #888",
              borderRadius: 7,
              outline: selected === code ? "2px solid #ffcc00" : "none",
              outlineOffset: 2,
              cursor: "pointer",
            }}
          />
        );
      })}
    </Flex>
  );
}
const blank = { tag: "", nickname: "", color: "f", tag_color: "f" };
export function NameStyle({
  name,
  admin,
  onCurrent,
}: {
  name: string;
  admin?: string;
  onCurrent?: (value: Style | null) => void;
}) {
  const [data, setData] = useState<Account | null>(null),
    [draft, setDraft] = useState<Style>(blank),
    [left, setLeft] = useState("3"),
    [message, setMessage] = useState(""),
    [busy, setBusy] = useState(false),
    [refresh, setRefresh] = useState(0);
  const url = "/api/styles" + (admin ? "?admin=" + admin : "");
  useEffect(() => {
    let active = true;
    fetch(url, { cache: "no-store" })
      .then(async (r) => {
        if (!r.ok) throw Error();
        const a: Account = await r.json();
        if (active) {
          setData(a);
          onCurrent?.(a.current);
          setDraft(a.current || blank);
        }
      })
      .catch(() => {
        if (active) setMessage("Account history is unavailable.");
      });
    return () => {
      active = false;
    };
  }, [url, refresh, onCurrent]);
  async function submit() {
    setBusy(true);
    setMessage("");
    try {
      const r = await fetch(url, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          ...draft,
          tag_color: admin ? draft.tag_color : draft.color,
          action: admin ? "legacy" : "request",
          remaining: admin ? Number(left) : undefined,
        }),
      });
      const result = await r.json();
      if (!r.ok) {
        setMessage(messages[result.error] || "Could not save. Refresh and try again.");
        return;
      }
      setMessage(admin ? "Past purchase recorded." : "Sent to staff for review.");
      setRefresh((v) => v + 1);
    } catch {
      setMessage("Refresh to check whether your request was saved.");
    } finally {
      setBusy(false);
    }
  }
  const legacy = data?.purchases.some((p) => p.legacy);
  const pending = data?.latest?.status === "pending";
  return (
    <Box id="name-style" bg="#151515" border="1px solid #ffffff20" rounded="xl" p={6} my={5}>
      <Heading>{admin ? "Past custom name purchase" : "Custom name"}</Heading>
      <Text role="status" color="#ffcc00" my={2}>
        {message}
      </Text>
      {data && (
        <>
          <Text mb={3}>
            {data.remaining} selections left {admin && legacy ? " · Past purchase recorded" : ""}
          </Text>
          {pending && data.latest && (
            <Text mb={3}>
              Pending review · <StyledName value={data.latest} name={name} />
            </Text>
          )}
          {data.latest?.status === "declined" && (
            <Text>Staff declined your request. No selection was spent.</Text>
          )}
          {!pending && (!admin || !legacy) && (
            <>
              <Box
                bg="#080808"
                p={5}
                rounded="lg"
                fontFamily="monospace"
                fontWeight="bold"
                fontSize="20px"
                overflowWrap="anywhere"
              >
                <StyledName
                  value={admin ? draft : { ...draft, tag_color: draft.color }}
                  name={name}
                />
              </Box>
              <Text color="#bbb" my={3}>
                Leave the tag blank for no tag, or the nickname blank to use your usual name. Up to
                16 letters, digits or underscores each.
              </Text>
              <Flex gap={4} wrap="wrap">
                <label>
                  Tag
                  <Input
                    maxLength={16}
                    value={draft.tag}
                    placeholder="Legit"
                    onChange={(e) => setDraft({ ...draft, tag: e.target.value })}
                  />
                </label>
                <label>
                  Nickname
                  <Input
                    maxLength={16}
                    value={draft.nickname}
                    placeholder={name}
                    onChange={(e) => setDraft({ ...draft, nickname: e.target.value })}
                  />
                </label>
              </Flex>
              <Text mt={4}>
                {admin ? "Name" : "Tag and name"} color · {names[parseInt(draft.color, 16)]}
              </Text>
              <Palette
                selected={draft.color}
                choose={(color) => setDraft({ ...draft, color, tag_color: color })}
              />
              {admin && (
                <>
                  <Text>Original tag color</Text>
                  <Palette
                    selected={draft.tag_color}
                    choose={(tag_color) => setDraft({ ...draft, tag_color })}
                  />
                  <label>
                    Selections remaining{" "}
                    <select
                      style={{ background: "#222", padding: 8 }}
                      value={left}
                      onChange={(e) => setLeft(e.target.value)}
                    >
                      {[0, 1, 2, 3].map((n) => (
                        <option key={n}>{n}</option>
                      ))}
                    </select>
                  </label>
                  <Text my={3}>
                    Record an existing purchase once. This publishes the current design on the
                    profile without changing Minecraft.
                  </Text>
                </>
              )}
              {admin || data.remaining > 0 ? (
                <>
                  <Button
                    mt={2}
                    disabled={busy}
                    bg="#ffcc00"
                    color="#111"
                    onClick={() => void submit()}
                  >
                    {admin ? "Record past purchase" : "Submit for review"}
                  </Button>
                  {!admin && (
                    <Text mt={3}>
                      One approved design uses one selection. Staff apply it in Minecraft and on
                      your profile.
                    </Text>
                  )}
                </>
              ) : data.enabled ? (
                <Link href="/support#custom-name" style={{ color: "#ffcc00" }}>
                  Get 3 selections from $1.50 →
                </Link>
              ) : (
                <Text>New name purchases are currently closed.</Text>
              )}
            </>
          )}
          {data.purchases.length > 0 && (
            <Heading mt={6} size="md">
              Name purchases
            </Heading>
          )}
          {data.purchases.map((p, i) => (
            <Text mt={2} key={i}>
              {p.legacy ? "Past purchase recorded" : "$" + (p.cents / 100).toFixed(2)} ·{" "}
              {new Date(p.date).toLocaleDateString()} ·{" "}
              {p.revoked ? "Reversed" : p.remaining + " left"}
            </Text>
          ))}
          {!admin && (
            <Box mt={6} pt={5} borderTop="1px solid #ffffff20">
              <Heading size="lg">Donation history</Heading>
              {!data.donations.length && (
                <Text color="#bbb" mt={2}>
                  No donations recorded yet.
                </Text>
              )}
              {data.donations.map((d, i) => (
                <Flex justify="space-between" key={i} py={3} borderBottom="1px solid #ffffff15">
                  <Text>
                    {d.date ? new Date(d.date * 1000).toLocaleDateString() : "Earlier donation"} ·{" "}
                    {d.monthly ? "Monthly" : "One time"} {d.reversed ? "· Reversed" : ""}
                  </Text>
                  <Text>${(d.cents / 100).toFixed(2)}</Text>
                </Flex>
              ))}
              <Text fontSize="sm" color="#aaa" mt={3}>
                Recorded payments only. Earlier renewals may be missing. Check Stripe for invoices
                and adjustments.
              </Text>
            </Box>
          )}
        </>
      )}
    </Box>
  );
}
