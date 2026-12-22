// The notice above the messages (errors, updates, problems the server found).

import {icon} from "./icons.js";
import {$, go, on, state} from "./core.js";
import {openChannel} from "./channels.js";

// showBanner shows a notice above the messages. It has a close button and
// goes away when you open another channel. info: a plain notice (not an
// error), which also hides by itself after a few seconds.
let bannerTimer = null;
export function showBanner(text, {info = false} = {}) {
    const b = $("banner");
    clearTimeout(bannerTimer);
    b.innerHTML = `<span class="banner-text"></span>` +
        `<button type="button" class="icon-btn banner-close" title="Close" aria-label="Close">${icon("close")}</button>`;
    b.querySelector(".banner-text").textContent = text;
    b.querySelector(".banner-close").onclick = (e) => {
        e.stopPropagation();
        updateWaiting = false; // closing the update notice means "not now"
        healthWaiting = null;
        hideBanner();
    };
    b.onclick = null;
    b.classList.remove("hidden", "clickable");
    b.classList.toggle("info", info);
    if (info) bannerTimer = setTimeout(hideBanner, 6000);
}

// The server has a newer web app (it was updated while this page was open).
// The notice stays until the page reloads: hiding other notices (after a
// reconnect or when the app is ready) brings it back.
let updateWaiting = false;
function showUpdate() {
    showBanner("Gotong was updated. Tap here to reload.");
    const b = $("banner");
    b.classList.add("clickable");
    b.onclick = () => location.reload();
}
on("app:update", () => {
    updateWaiting = true;
    showUpdate();
});

// The server is stopping (a restart or an update): it waits for the agent
// replies in progress, but starts no new ones.
on("server:stopping", (ev) => {
    const n = ev.data?.working || 0;
    showBanner(n
        ? `The server is restarting. It waits for ${n === 1 ? "the agent reply" : `${n} agent replies`} in progress first; new messages get no reply until it is back.`
        : "The server is restarting. New messages get no reply until it is back.", {info: !n});
});

export function hideBanner() {
    clearTimeout(bannerTimer);
    if (updateWaiting) return showUpdate();
    if (healthWaiting) return showHealth();
    $("banner").classList.add("hidden");
}

export function errText(err) {
    return String(err?.message || err);
}

// noteHealth shows a notice when the server finds a problem in itself
// (a broken settings file, an MCP server that didn't start): tap it to
// ask the agent that can diagnose.
// Like the update notice, it stays (other notices and reconnects bring it
// back) until you tap it or close it.
let healthWaiting = null;
export async function noteHealth() {
    let problems = [];
    try { problems = (await go.health()) || []; } catch { return; /* an older server */ }
    if (!problems.length) return;
    healthWaiting = problems;
    showHealth();
}

function showHealth() {
    const problems = healthWaiting;
    const first = problems[0];
    const more = problems.length > 1 ? ` (and ${problems.length - 1} more)` : "";
    showBanner(`Something is wrong: ${first.title}${more}. Tap to diagnose.`);
    const b = $("banner");
    b.classList.add("clickable");
    b.onclick = () => {
        healthWaiting = null;
        hideBanner();
        askDiagnose("Gotong found a problem:\n" + problems.map((p) => `${p.title}: ${p.detail}`).join("\n") +
            "\nFind the cause and tell me how to fix it.");
    };
}

// askDiagnose opens the DM of an agent that can diagnose (normally
// @assistant), with text ready to send. avoid: the agent that failed,
// if another one can do it.
export async function askDiagnose(text, avoid = "") {
    const can = state.agents.filter((x) => x.canBuildAgents);
    const doctor = can.find((x) => x.handle !== avoid) || can[0];
    if (!doctor) {
        showBanner("No agent can diagnose yet. Turn on \u201cCan build agents\u201d for one (for example @assistant).");
        return;
    }
    await openChannel(`dm-${doctor.handle}`);
    const input = $("composer").querySelector("textarea");
    input.value = text;
    input.dispatchEvent(new Event("input"));
    input.focus();
}

// Once per app start: say so when a newer release is out.
export async function noteUpdate() {
    try {
        const v = await go.updateInfo();
        if (v.newer) showBanner(`Gotong ${v.latest} is out. Settings → Version says how to update.`, {info: true});
    } catch { /* an older server: nothing to say */ }
}
