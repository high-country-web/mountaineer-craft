import {
  ActionRowBuilder,
  ButtonBuilder,
  ButtonStyle,
  ChannelType,
  Client,
  EmbedBuilder,
  Interaction,
  MessageFlags,
  ModalBuilder,
  OverwriteType,
  PermissionFlagsBits as P,
  TextInputBuilder,
  TextInputStyle,
  escapeMarkdown,
} from "discord.js";
import type { OverwriteResolvable } from "discord.js";
import { rolePanel } from "../data/rolePanel.js";
import Logger from "./logger.js";

const requestsRoleId = rolePanel.roles.find((role) => role.customId === "requests_role")!.roleId;

export const requestSettings = {
  channelId: "1577920794007179434",
  categoryId: "1577921080415486157",
  staffRoleId: "1475316727943270562",
};
const createId = "item_request:create";
const formId = "item_request:form";
const offerId = "item_request:offer";
const closeId = "item_request:close";
const busy = new Set<string>();
const offerCooldowns = new Map<string, number>();

export function requestTopic(ownerId: string, closed = false) {
  return `item-request:${closed ? "closed" : "open"}:${ownerId}`;
}

export function requestOwner(topic: string | null) {
  return /^item-request:(open|closed):(\d+)$/.exec(topic ?? "");
}

export function requestPermissions(
  guildId: string,
  botId: string,
  ownerId: string,
): OverwriteResolvable[] {
  const read = [P.ViewChannel, P.ReadMessageHistory];
  return [
    {
      id: guildId,
      type: OverwriteType.Role,
      allow: read,
      deny: [
        P.SendMessages,
        P.CreatePublicThreads,
        P.CreatePrivateThreads,
        P.SendMessagesInThreads,
      ],
    },
    {
      id: requestSettings.staffRoleId,
      type: OverwriteType.Role,
      allow: [...read, P.SendMessages, P.ManageMessages],
    },
    { id: ownerId, type: OverwriteType.Member, allow: [...read, P.SendMessages] },
    {
      id: botId,
      type: OverwriteType.Member,
      allow: [
        ...read,
        P.SendMessages,
        P.EmbedLinks,
        P.ManageChannels,
        P.ManageRoles,
        P.ManageMessages,
        P.PinMessages,
        P.MentionEveryone,
      ],
    },
  ];
}

function requestButtons() {
  return new ActionRowBuilder<ButtonBuilder>().addComponents(
    new ButtonBuilder().setCustomId(offerId).setLabel("I have this").setStyle(ButtonStyle.Primary),
    new ButtonBuilder()
      .setCustomId(closeId)
      .setLabel("Close & delete request")
      .setStyle(ButtonStyle.Danger),
  );
}

export async function deployRequestPanel(client: Client) {
  const channel = await client.channels.fetch(requestSettings.channelId);
  if (channel?.type !== ChannelType.GuildText) throw new Error("Invalid requests channel");
  const category = await channel.guild.channels.fetch(requestSettings.categoryId);
  if (category?.type !== ChannelType.GuildCategory) throw new Error("Invalid requests category");
  const roles = await channel.guild.roles.fetch();
  if (!roles.has(requestSettings.staffRoleId) || !roles.has(requestsRoleId)) {
    throw new Error("Missing staff or Request Alerts role");
  }
  const me = await channel.guild.members.fetchMe();
  const required = [
    P.ManageChannels,
    P.ManageRoles,
    P.ManageMessages,
    P.PinMessages,
    P.MentionEveryone,
  ];
  if (!category.permissionsFor(me).has(required)) {
    throw new Error(
      "Missing request category permissions (manage channels/roles/messages, pin messages, mention roles)",
    );
  }
  const payload = {
    embeds: [
      new EmbedBuilder()
        .setTitle("Looking for something in-game?")
        .setDescription(
          "Need dirt, string, or another item? Click **Create a request** and tell us what you need.\n\n" +
            "Your request gets its own public channel. You and staff can chat there. " +
            "Anyone with the item can click **I have this** to join the chat and arrange the trade with you. " +
            "When you're done, closing the request deletes its channel.\n\n" +
            `Want to help? Opt into <@&${requestsRoleId}> in the role signup channel to hear about new requests.`,
        )
        .setColor(0xffb81c),
    ],
    components: [
      new ActionRowBuilder<ButtonBuilder>().addComponents(
        new ButtonBuilder()
          .setCustomId(createId)
          .setLabel("Create a request")
          .setStyle(ButtonStyle.Primary),
      ),
    ],
    allowedMentions: { parse: [] as [] },
  };
  // This read-only entry channel contains the panel, so find and update it across restarts.
  const messages = await channel.messages.fetch({ limit: 100 });
  const existing = messages.find(
    (message) =>
      message.author.id === client.user?.id &&
      message.components.some(
        (row) =>
          "components" in row &&
          row.components.some(
            (component) => "customId" in component && component.customId === createId,
          ),
      ),
  );
  if (existing) await existing.edit(payload);
  else await channel.send(payload);
}

export async function handleRequestInteraction(interaction: Interaction): Promise<boolean> {
  if (!interaction.isButton() && !interaction.isModalSubmit()) return false;
  if (![createId, formId, offerId, closeId].includes(interaction.customId)) return false;
  if (!interaction.inGuild()) return true;

  let lock: string | undefined;
  let acquired = false;
  try {
    if (interaction.isButton() && interaction.customId === createId) {
      if (
        interaction.channelId !== requestSettings.channelId ||
        interaction.message.author.id !== interaction.client.user.id
      ) {
        await interaction.reply({
          content: "Use the button in the requests channel.",
          flags: MessageFlags.Ephemeral,
        });
        return true;
      }
      const modal = new ModalBuilder().setCustomId(formId).setTitle("Create an item request");
      modal.addComponents(
        new ActionRowBuilder<TextInputBuilder>().addComponents(
          new TextInputBuilder()
            .setCustomId("item")
            .setLabel("What item and how much?")
            .setPlaceholder("e.g. 4 stacks of string")
            .setStyle(TextInputStyle.Short)
            .setMaxLength(100)
            .setRequired(true),
        ),
        new ActionRowBuilder<TextInputBuilder>().addComponents(
          new TextInputBuilder()
            .setCustomId("details")
            .setLabel("Details or what you can offer")
            .setPlaceholder("e.g. Happy to pay in diamonds; online tonight.")
            .setStyle(TextInputStyle.Paragraph)
            .setMaxLength(1000)
            .setRequired(false),
        ),
      );
      await interaction.showModal(modal);
      return true;
    }

    await interaction.deferReply({ flags: MessageFlags.Ephemeral });
    const guild = interaction.guild!;
    lock =
      interaction.customId === formId
        ? `${guild.id}:${interaction.user.id}`
        : (interaction.channelId ?? interaction.id);
    if (busy.has(lock)) {
      await interaction.editReply(
        "A request action is already in progress. Please try again in a moment.",
      );
      return true;
    }
    busy.add(lock);
    acquired = true;

    if (interaction.isModalSubmit() && interaction.customId === formId) {
      if (interaction.channelId !== requestSettings.channelId) {
        await interaction.editReply("Create your request from the requests channel.");
        return true;
      }
      const item = interaction.fields.getTextInputValue("item").trim();
      const details = interaction.fields.getTextInputValue("details").trim();
      if (!item) {
        await interaction.editReply("Please enter the item you need.");
        return true;
      }
      const channels = await guild.channels.fetch();
      const existing = channels.find(
        (channel) =>
          channel?.type === ChannelType.GuildText &&
          channel.topic === requestTopic(interaction.user.id),
      );
      if (existing) {
        await interaction.editReply(
          `You already have an open request: <#${existing.id}>. Close it before creating another.`,
        );
        return true;
      }
      const channel = await guild.channels.create({
        name: `request-${
          item
            .toLowerCase()
            .replace(/[^a-z0-9]+/g, "-")
            .replace(/^-|-$/g, "")
            .slice(0, 65) || "item"
        }`,
        type: ChannelType.GuildText,
        parent: requestSettings.categoryId,
        topic: requestTopic(interaction.user.id),
        permissionOverwrites: requestPermissions(
          guild.id,
          interaction.client.user.id,
          interaction.user.id,
        ),
        reason: `Item request from ${interaction.user.id}`,
      });
      try {
        const message = await channel.send({
          embeds: [
            new EmbedBuilder()
              .setTitle("Item request")
              .setColor(0xffb81c)
              .setDescription(
                `**Requested by:** <@${interaction.user.id}>\n**Looking for:** ${escapeMarkdown(item)}\n\n${escapeMarkdown(details) || "No additional details."}\n\nIf you have the item this user is looking for, click **I have this** below to get chat access and notify the requester. The requester, staff, and members who offer the item can chat here to arrange the trade. Closing this request deletes its channel.`,
              ),
          ],
          components: [requestButtons()],
          allowedMentions: { parse: [] },
        });
        await message.pin();
      } catch (error) {
        // No user messages exist yet; remove an incomplete request so it does not block retries.
        await channel
          .delete("Incomplete request setup")
          .catch((cleanupError) => Logger.error(`Request cleanup failed: ${cleanupError}`));
        throw error;
      }
      await interaction.editReply(`Your request is ready: <#${channel.id}>.`);
      // Notify only after the pinned request and its controls are ready.
      await channel
        .send({
          content: `<@&${requestsRoleId}> New item request from <@${interaction.user.id}>.`,
          allowedMentions: { roles: [requestsRoleId], users: [] },
        })
        .catch((error) => Logger.error(`Request alert failed for ${channel.id}: ${error}`));
      return true;
    }

    if (!interaction.isButton()) return true;
    const channel = await guild.channels.fetch(interaction.channelId);
    const match = channel?.type === ChannelType.GuildText ? requestOwner(channel.topic) : null;
    if (
      !channel ||
      channel.type !== ChannelType.GuildText ||
      channel.parentId !== requestSettings.categoryId ||
      channel.id === requestSettings.channelId ||
      !match ||
      interaction.message.author.id !== interaction.client.user.id
    ) {
      await interaction.editReply("This is not an item request channel.");
      return true;
    }
    if (match[1] === "closed") {
      await interaction.editReply("This request is already closed.");
      return true;
    }
    const ownerId = match[2];
    if (interaction.customId === offerId) {
      if (interaction.user.id === ownerId) {
        await interaction.editReply(
          "This is your request. Other members can use this button to offer the item.",
        );
        return true;
      }
      const key = `${channel.id}:${interaction.user.id}`;
      const now = Date.now();
      for (const [entry, expiry] of offerCooldowns) if (expiry <= now) offerCooldowns.delete(entry);
      await channel.permissionOverwrites.edit(interaction.user.id, {
        ViewChannel: true,
        ReadMessageHistory: true,
        SendMessages: true,
      });
      if (offerCooldowns.has(key)) {
        await interaction.editReply(
          "You can chat in this channel. The requester has already been notified; please wait five minutes before notifying them again.",
        );
        return true;
      }
      await channel.send({
        content: `<@${ownerId}>, <@${interaction.user.id}> has the item you requested and can now chat here! You can arrange the trade in this channel.`,
        allowedMentions: { users: [ownerId], roles: [] },
      });
      offerCooldowns.set(key, now + 5 * 60_000);
      await interaction.editReply(
        "You can now chat in this channel to arrange the trade. The requester has been notified.",
      );
    } else if (interaction.customId === closeId) {
      const member = await guild.members.fetch(interaction.user.id);
      if (
        interaction.user.id !== ownerId &&
        !member.roles.cache.has(requestSettings.staffRoleId) &&
        !member.permissions.has(P.Administrator)
      ) {
        await interaction.editReply("Only the requester or staff can close this request.");
        return true;
      }
      await interaction.editReply("Closing this request and deleting its channel...");
      await channel.delete(`Item request closed by ${interaction.user.id}`);
      // The interaction's channel no longer exists; do not send or edit messages after deletion.
      for (const key of offerCooldowns.keys()) {
        if (key.startsWith(`${channel.id}:`)) offerCooldowns.delete(key);
      }
    }
  } catch (error) {
    Logger.error(`Item request action failed: ${error}`);
    const content =
      "Couldn't complete this request action. Please try again or ask staff to check the bot's channel permissions.";
    if (interaction.deferred || interaction.replied) await interaction.editReply(content);
    else await interaction.reply({ content, flags: MessageFlags.Ephemeral });
  } finally {
    if (lock && acquired) busy.delete(lock);
  }
  return true;
}
