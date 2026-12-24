// A channel's Telegram group (channel settings): link a Telegram group to
// the channel through an agent's bot. Your messages in the group come to
// the channel; the agents' replies here go to the group.

import {$, go} from "./core.js";
import {esc} from "./markdown.js";
import {errText} from "./notices.js";

let groupChannel = "", groupTimer = 0;

export async function loadGroup(c) {
    clearTimeout(groupTimer);
    groupChannel = c.kind === "channel" ? c.id : "";
    $("co-tg-msg").textContent = "";
    if (!groupChannel) {
        $("co-tg").classList.add("hidden"); // DMs already have their agent's bot chat
        return;
    }
    try {
        showGroup(await go.telegramGroup(c.id));
        $("co-tg").classList.remove("hidden");
    } catch {
        $("co-tg").classList.add("hidden"); // an older server
    }
}

function showGroup(st) {
    clearTimeout(groupTimer);
    const hint = $("co-tg-hint"), steps = $("co-tg-steps"), pick = $("co-tg-pick");
    const botName = st.botName ? `@${esc(st.botName)}` : "the bot";
    $("co-tg-unlink").classList.toggle("hidden", !st.linked);
    steps.classList.add("hidden");
    pick.classList.add("hidden");
    if (st.linked) {
        hint.innerHTML = `Linked to <b>${esc(st.title || "a group")}</b> through ${botName} (@${esc(st.bot)}'s bot). ` +
            "Your messages there come here, and the agents' replies here go there.";
        return;
    }
    if (!st.bots.length) {
        hint.textContent = "Talk to this channel's agents from a Telegram group. First give an agent a Telegram bot and link it to you (agent editor → Telegram).";
        return;
    }
    hint.textContent = "Talk to this channel's agents from a Telegram group. Pick the bot that will be in the group; it posts the replies of every agent here.";
    const sel = $("co-tg-bot");
    const keep = st.bot || sel.value;
    sel.innerHTML = st.bots.map((h) => `<option value="${esc(h)}">@${esc(h)}'s bot</option>`).join("");
    if (st.bots.includes(keep)) sel.value = keep;
    pick.classList.remove("hidden");
    $("co-tg-link").textContent = st.code ? "New code" : "Get a code";
    if (!st.code) return;
    steps.innerHTML =
        `<li>In Telegram, make a group (or open one) and add ${botName}.</li>` +
        `<li>Make ${botName} an admin of the group, so it sees every message, not only commands.</li>` +
        `<li>Send this in the group: <span class="tg-code">/link ${esc(st.code)}</span></li>`;
    steps.classList.remove("hidden");
    // Wait for the code to arrive, then show "Linked".
    const ch = groupChannel;
    groupTimer = setTimeout(async () => {
        if (groupChannel !== ch || $("channel-opts-modal").classList.contains("hidden")) return;
        try { showGroup(await go.telegramGroup(ch)); } catch { /* keep the last state */ }
    }, 3000);
}

async function groupAction(fn) {
    $("co-tg-msg").textContent = "";
    try {
        showGroup(await fn());
    } catch (err) {
        $("co-tg-msg").textContent = errText(err);
    }
}

$("co-tg-link").onclick = () => groupAction(() => go.linkTelegramGroup(groupChannel, $("co-tg-bot").value));
$("co-tg-unlink").onclick = () => groupAction(() => go.unlinkTelegramGroup(groupChannel));
