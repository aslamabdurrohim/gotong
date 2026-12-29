// Settings → Setup check: one list of what works and what doesn't (key and
// credit, agents' models, local model servers, MCP servers, Telegram bots,
// backups), each with an Open button that goes where you fix it.
// A new device runs it once by itself and says when something needs fixing.

import {t} from "./i18n.js";
import {$, go} from "./core.js";
import {esc} from "./markdown.js";
import {errText, hideBanner, showBanner} from "./notices.js";
import {openAgentEditorAt} from "./agenteditor.js";
import {openToolsAt} from "./mcp.js";
import {openSettings, showSection} from "./settings.js";

const FLAG = "gotong.setupChecked";

export function setupCheckedHere() {
    try { return localStorage.getItem(FLAG) === "1"; } catch { return true; }
}

function markChecked() {
    try { localStorage.setItem(FLAG, "1"); } catch { /* private mode: ask again next time */ }
}

// showSetupSection: an older server (no SetupCheck) hides it after the
// first Check now.
let hasCheck = true;
export function showSetupSection() {
    $("setup-section").classList.toggle("hidden", !hasCheck);
}

const DOT = {ok: "on", warning: "warn", problem: "off"};

function render(checks) {
    const list = $("setup-list");
    list.innerHTML = checks.map((c, i) =>
        `<li class="setup-${esc(c.status)}"><span class="dot ${DOT[c.status] || "idle"}" title="${esc(c.status)}"></span>` +
        `<div><b>${esc(c.title)}</b><span class="hint">${esc(c.detail || "")}</span></div>` +
        (c.where && c.status !== "ok" ? `<button type="button" class="small secondary-btn" data-i="${i}">${esc(t("activity.open"))}</button>` : "") +
        `</li>`).join("");
    for (const b of list.querySelectorAll("button[data-i]")) b.onclick = () => openWhere(checks[Number(b.dataset.i)].where);
    const bad = checks.filter((c) => c.status === "problem").length, warn = checks.filter((c) => c.status === "warning").length;
    $("setup-msg").textContent = bad + warn === 0 ? t("setup.all_ok") :
        [bad && t("setup.to_fix", {n: bad}), warn && t("setup.to_look", {n: warn})].filter(Boolean).join(", ") + ".";
}

export async function runSetupCheck() {
    const btn = $("setup-run");
    btn.disabled = true;
    $("setup-msg").textContent = t("setup.checking");
    $("setup-list").innerHTML = "";
    try {
        const checks = (await go.setupCheck()) || [];
        render(checks);
        if (!checks.some((c) => c.status === "problem")) markChecked();
        return checks;
    } catch (err) {
        if (/no method/i.test(errText(err))) {
            hasCheck = false;
            $("setup-section").classList.add("hidden");
        }
        $("setup-msg").textContent = errText(err);
        return null;
    } finally {
        btn.disabled = false;
    }
}
$("setup-run").onclick = runSetupCheck;

// openWhere goes to the place that fixes a line.
async function openWhere(where) {
    if (where.startsWith("agent:")) {
        $("settings-modal").classList.add("hidden");
        openAgentEditorAt(where.slice(6));
        return;
    }
    if (where === "mcp") {
        $("settings-modal").classList.add("hidden");
        openToolsAt(undefined);
        return;
    }
    const section = {keys: "or-section", local: "lm-section", backup: "backup-section"}[where];
    if (section) showSection(section, true);
}

// noteSetup: a new device runs the check once. If something must be
// fixed, a notice says so; tap it to see the list in Settings.
export async function noteSetup() {
    let checks;
    try { checks = (await go.setupCheck()) || []; } catch { return; /* an older server */ }
    const bad = checks.filter((c) => c.status === "problem");
    if (!bad.length) {
        markChecked();
        return;
    }
    showBanner(t(bad.length > 1 ? "setup.banner_many" : "setup.banner_one", {n: bad.length, first: bad[0].title}));
    const b = $("banner");
    b.classList.add("clickable");
    b.onclick = async () => {
        hideBanner();
        markChecked(); // seen: from now on only the health notice
        await openSettings();
        showSection("setup-section");
        render(checks);
    };
}
