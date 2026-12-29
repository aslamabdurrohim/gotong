// A channel's Telegram group (channel settings): link a Telegram group to
// the channel through an agent's bot. Your messages in the group come to
// the channel; the agents' replies here go to the group.

import {t} from "./i18n.js";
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
    const botName = st.botName ? `@${esc(st.botName)}` : esc(t("tggroup.the_bot"));
    $("co-tg-unlink").classList.toggle("hidden", !st.linked);
    steps.classList.add("hidden");
    pick.classList.add("hidden");
    if (st.linked) {
        hint.innerHTML = t("tggroup.linked", {group: `<b>${esc(st.title || t("tggroup.a_group"))}</b>`, bot: botName, owner: esc(st.bot)});
        return;
    }
    if (!st.bots.length) {
        hint.textContent = t("tggroup.no_bots");
        return;
    }
    hint.textContent = t("tggroup.pick_bot");
    const sel = $("co-tg-bot");
    const keep = st.bot || sel.value;
    sel.innerHTML = st.bots.map((h) => `<option value="${esc(h)}">${esc(t("tggroup.bot_of", {agent: h}))}</option>`).join("");
    if (st.bots.includes(keep)) sel.value = keep;
    pick.classList.remove("hidden");
    $("co-tg-link").textContent = t(st.code ? "tggroup.new_code" : "tggroup.get_code");
    if (!st.code) return;
    steps.innerHTML =
        `<li>${t("tggroup.step_add", {bot: botName})}</li>` +
        `<li>${t("tggroup.step_admin", {bot: botName})}</li>` +
        `<li>${t("tggroup.step_send", {command: `<span class="tg-code">/link ${esc(st.code)}</span>`})}</li>`;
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
