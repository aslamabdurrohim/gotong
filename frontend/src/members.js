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

// memberList draws a members list into box: one row per member (the
// default agent first, with no Remove), then "+ Add member", which opens the
// other agents to pick one. onAdd and onRemove do the change; the caller
// draws the list again after it.
function memberList(box, {members, def, fixedAll, onAdd, onRemove}) {
    box.innerHTML = "";
    const list = document.createElement("ul");
    list.className = "member-list";
    for (const h of members) {
        const li = document.createElement("li");
        li.className = "member-row";
        li.innerHTML = `<span class="member-name">${at(h)}</span>` +
            (h === def ? `<span class="member-note">${esc(t("members.default"))}</span>` : "");
        if (!fixedAll && h !== def) {
            const b = document.createElement("button");
            b.type = "button";
            b.className = "small secondary-btn";
            b.textContent = t("members.remove");
            b.setAttribute("aria-label", t("members.remove_agent", {agent: h}));
            b.onclick = () => onRemove(h, b);
            li.appendChild(b);
        }
        list.appendChild(li);
    }
    box.appendChild(list);
    const others = state.agents.map((a) => a.handle).filter((h) => !members.includes(h));
    if (fixedAll || !others.length) return;
    const add = document.createElement("button");
    add.type = "button";
    add.className = "small secondary-btn member-add-btn";
    add.innerHTML = `${icon("plus")}<span>${esc(t("members.add_member"))}</span>`;
    add.setAttribute("aria-expanded", "false");
    const pick = document.createElement("ul");
    pick.className = "member-pick hidden";
    pick.setAttribute("aria-label", t("members.add_agent"));
    for (const h of others) {
        const li = document.createElement("li");
        const b = document.createElement("button");
        b.type = "button";
        b.className = "member-pick-item";
        b.innerHTML = at(h);
        b.setAttribute("aria-label", t("members.add_agent_named", {agent: h}));
        b.onclick = () => onAdd(h, b);
        li.appendChild(b);
        pick.appendChild(li);
    }
    add.onclick = () => {
        const open = pick.classList.toggle("hidden") === false;
        add.setAttribute("aria-expanded", String(open));
        if (open) pick.querySelector("button")?.focus();
    };
    box.append(add, pick);
}

// fillMembers shows the Members part of channel settings for c.
export function fillMembers(c) {
    const box = $("co-members");
    box.classList.toggle("hidden", c.kind !== "channel");
    if (c.kind !== "channel") return;
    const main = c.id === "main";
    $("co-members-hint").textContent = main ? t("members.main_hint") : t("members.hint");
    $("co-members-msg").textContent = "";
    const change = async (act, btn) => {
        btn.disabled = true;
        $("co-members-msg").textContent = "";
        try {
            await act(); // chat:channel-update draws the list again
        } catch (err) {
            btn.disabled = false;
            $("co-members-msg").textContent = errText(err);
        }
    };
    memberList($("co-members-box"), {
        members: membersOf(c), def: c.defaultAgent, fixedAll: main,
        onAdd: (h, b) => change(() => go.addChannelMember(c.id, h), b),
        onRemove: (h, b) => change(() => go.removeChannelMember(c.id, h), b),
    });
}

// The new-channel dialog's members (besides the default agent).
let picked = [];

// resetMemberPicker empties the new-channel dialog's members.
export function resetMemberPicker() {
    picked = [];
    renderMemberPicker();
}

// renderMemberPicker draws the new-channel dialog's members: the default
// agent (always in) and the ones you added.
export function renderMemberPicker() {
    const def = $("new-channel-agent").value;
    const known = new Set(state.agents.map((a) => a.handle));
    picked = picked.filter((h) => h !== def && known.has(h));
    const members = state.agents.map((a) => a.handle).filter((h) => h === def || picked.includes(h));
    memberList($("new-channel-members"), {
        members, def,
        onAdd: (h) => { picked.push(h); renderMemberPicker(); $("new-channel-members").querySelector(".member-add-btn")?.focus(); },
        onRemove: (h) => { picked = picked.filter((x) => x !== h); renderMemberPicker(); },
    });
}

// pickedMembers returns the agents added in the new-channel dialog.
export const pickedMembers = () => [...picked];
