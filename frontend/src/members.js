// Agents as channel members, as people are in Slack: only members answer
// in a channel. This file has the "not in this channel" card, the Members
// part of channel settings and the members picker of a new channel.
import {t} from "./i18n.js";
import {icon} from "./icons.js";
import {$, go, state} from "./core.js";
import {errText, showBanner} from "./notices.js";
import {agentColor} from "./sidebar.js";
import {esc} from "./markdown.js";

// membersOf returns the handles of the agents in a channel, in the agents'
// order: every agent in #main, the DM's agent in a DM, else the default
// agent and the listed members.
export function membersOf(c) {
    if (!c) return [];
    if (c.kind === "dm") return [c.dmAgent];
    const listed = c.members || [];
    return state.agents.map((a) => a.handle)
        .filter((h) => c.id === "main" || h === c.defaultAgent || listed.includes(h));
}

// channelHint is the line under a channel's name: who answers, and how
// many agents are in it.
export function channelHint(c) {
    if (c.kind === "dm") return t("channel.dm_hint");
    const who = c.defaultAgent ? t("channel.default_hint", {agent: c.defaultAgent}) : t("channel.mention_hint");
    const n = membersOf(c).length;
    return `${who} · ${n === 1 ? t("members.one_agent") : t("members.n_agents", {n})}`;
}

const at = (h) => `<span class="mention c-${agentColor(h)}">@${esc(h)}</span>`;
const atList = (hs) => hs.map(at).join(", ");

// addMemberCard adds the card of Gotong's "not in this channel" notice:
// Add to channel / Don't add while open, the answer after.
export function addMemberCard(el, m) {
    const nm = m.notMember;
    if (!nm || el.querySelector(".member-card")) return;
    el.querySelector(".body")?.remove(); // the card says it all (the text is for older apps)
    const c = state.channels.find((x) => x.id === m.channelId);
    const channel = esc(c?.name || "");
    const card = document.createElement("div");
    card.className = "pause-card member-card" + (nm.answer ? " answered" : "");
    const many = nm.agents.length > 1 ? "_many" : "";
    const head = nm.by
        ? t(`members.asked_not_in${many}`, {by: at(nm.by), agents: atList(nm.agents), channel})
        : t(`members.not_in${many}`, {agents: atList(nm.agents), channel});
    let foot;
    if (nm.answer === "added") foot = `<div class="member-answer ok">${esc(t("members.added", {channel: c?.name || ""}))}</div>`;
    else if (nm.answer) foot = `<div class="member-answer">${esc(t("members.not_added"))}</div>`;
    else {
        foot = `<div class="pause-nums">${esc(t((nm.by ? "members.add_hint_handoff" : "members.add_hint") + many))}</div>
            <div class="pause-btns">
                <button type="button" class="continue small" data-add="1">${esc(t("members.add_to_channel"))}</button>
                <button type="button" class="small secondary-btn" data-add="0">${esc(t("members.dont_add"))}</button>
            </div>`;
    }
    card.innerHTML = `<div class="pause-head">${icon("agents")}<span>${head}</span></div>${foot}`;
    for (const b of card.querySelectorAll("button")) {
        b.onclick = async () => {
            card.querySelectorAll("button").forEach((x) => (x.disabled = true));
            try {
                await go.answerNotMember(m.id, b.dataset.add === "1");
            } catch (err) {
                card.querySelectorAll("button").forEach((x) => (x.disabled = false));
                showBanner(errText(err));
            }
        };
    }
    const links = el.querySelector(".thread-links");
    if (links) el.insertBefore(card, links); else el.appendChild(card);
}

// fillMembers shows the Members part of channel settings for c.
export function fillMembers(c) {
    const box = $("co-members");
    box.classList.toggle("hidden", c.kind !== "channel");
    if (c.kind !== "channel") return;
    const main = c.id === "main";
    $("co-members-hint").textContent = main ? t("members.main_hint") : t("members.hint");
    $("co-members-msg").textContent = "";
    const members = membersOf(c);
    const list = $("co-members-list");
    list.innerHTML = "";
    for (const h of members) {
        const li = document.createElement("li");
        li.className = "member-row";
        li.innerHTML = `<span class="member-name">${at(h)}</span>` +
            (h === c.defaultAgent ? `<span class="member-note">${esc(t("members.default"))}</span>` : "");
        if (!main && h !== c.defaultAgent) {
            const b = document.createElement("button");
            b.type = "button";
            b.className = "small secondary-btn";
            b.textContent = t("members.remove");
            b.setAttribute("aria-label", t("members.remove_agent", {agent: h}));
            b.onclick = () => changeMembers(c, () => go.removeChannelMember(c.id, h), b);
            li.appendChild(b);
        }
        list.appendChild(li);
    }
    const others = state.agents.map((a) => a.handle).filter((h) => !members.includes(h));
    $("co-members-add").classList.toggle("hidden", main || others.length === 0);
    $("co-members-pick").innerHTML = others.map((h) => `<option value="${esc(h)}">@${esc(h)}</option>`).join("");
}

async function changeMembers(c, act, btn) {
    btn.disabled = true;
    $("co-members-msg").textContent = "";
    try {
        await act(); // chat:channel-update fills the list again
    } catch (err) {
        btn.disabled = false;
        $("co-members-msg").textContent = errText(err);
    }
}

// wireMembers connects the Add button; current() is the open channel.
export function wireMembers(current) {
    $("co-members-addbtn").onclick = () => {
        const c = current();
        const h = $("co-members-pick").value;
        if (c && h) changeMembers(c, () => go.addChannelMember(c.id, h), $("co-members-addbtn"));
    };
}

// renderMemberPicker fills the new-channel dialog's members: one box per
// agent; the default agent is always in.
export function renderMemberPicker() {
    const box = $("new-channel-members");
    const def = $("new-channel-agent").value;
    const picked = new Set([...box.querySelectorAll("input:checked")].map((i) => i.value));
    box.innerHTML = state.agents.map((a) => {
        const h = a.handle;
        const isDef = h === def;
        return `<label class="member-check"><input type="checkbox" value="${esc(h)}"${isDef || picked.has(h) ? " checked" : ""}${isDef ? " disabled" : ""}/>` +
            `${at(h)}</label>`;
    }).join("");
}

// pickedMembers returns the agents checked in the new-channel dialog.
export const pickedMembers = () => [...$("new-channel-members").querySelectorAll("input:checked")].map((i) => i.value);
