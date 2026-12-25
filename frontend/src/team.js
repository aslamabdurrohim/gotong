// Export and import agents (a team file).

import {$, go} from "./core.js";
import {errText, showBanner} from "./notices.js";
import {esc} from "./markdown.js";
import {saveDownload, textToB64} from "./composer.js";
import {MaxLinkLength, isTeamLink, readTeamLink, takeTeamLink, teamLink} from "./teamlink.js";

// The window serves the team file (export: copy or download; import: open
// or paste, Check shows what will happen, Import applies it).
$("agents-export").onclick = async () => {
    openJSON("Export team", "", false);
    await refreshTeamExport();
};
$("agents-import").onclick = () => {
    openJSON("Import team: open a team file, paste it or a team link, or pick a ready-made team", "", true);
    loadTemplates();
};

// openTeamLinkFromAddress: the app was opened with a team link (#team=…):
// show Import team with it, checked. Nothing is imported until Import.
export async function openTeamLinkFromAddress() {
    const link = takeTeamLink();
    if (!link) return;
    openJSON("Import team from a link", "", true);
    loadTemplates();
    try {
        $("json-text").value = await readTeamLink(link);
        $("team-check").click();
    } catch (err) {
        $("json-msg").textContent = errText(err);
    }
}
window.addEventListener("hashchange", () => {
    if (/^#team=/.test(location.hash)) openTeamLinkFromAddress();
});

// Ready-made teams ship with the server; picking one fills the box and
// checks it, like opening a team file. An older server has none.
let teamTemplates = [];
async function loadTemplates() {
    const sel = $("team-template");
    try {
        teamTemplates = (await go.teamTemplates()) || [];
    } catch {
        teamTemplates = [];
    }
    // The title line can't be picked: on an iPhone it shows as a choice otherwise.
    sel.innerHTML = `<option value="" disabled>Ready-made team…</option>` +
        teamTemplates.map((t) => `<option value="${esc(t.id)}" title="${esc(t.description)}">${esc(t.name)}</option>`).join("");
    sel.value = "";
    sel.classList.toggle("hidden", !teamTemplates.length);
    $("team-template-about").classList.add("hidden");
}
// The description shows under the list (a tooltip never shows on a phone).
$("team-template").onchange = () => {
    const t = teamTemplates.find((x) => x.id === $("team-template").value);
    $("team-template-about").textContent = t ? t.description : "";
    $("team-template-about").classList.toggle("hidden", !t);
    if (!t) return;
    $("json-text").value = t.file;
    $("team-check").click();
};
$("json-close").onclick = () => $("json-modal").classList.add("hidden");

function openJSON(title, text, importing) {
    $("json-title").textContent = title;
    $("json-text").value = text;
    $("json-msg").textContent = "";
    $("json-msg").classList.remove("ok");
    $("team-preview").classList.add("hidden");
    $("team-row").classList.remove("hidden");
    $("team-name").parentElement.classList.toggle("hidden", importing);
    $("team-file").classList.toggle("hidden", !importing);
    $("team-template").classList.add("hidden"); // loadTemplates shows it when importing
    $("team-template-about").classList.add("hidden");
    $("team-check").classList.toggle("hidden", !importing);
    $("json-apply").classList.toggle("hidden", !importing);
    $("json-apply").disabled = true; // Check first
    $("json-copy").classList.toggle("hidden", importing);
    $("team-download").classList.toggle("hidden", importing);
    $("team-link").classList.toggle("hidden", importing);
    $("json-modal").classList.remove("hidden");
    if (importing) $("json-text").focus();
}

async function refreshTeamExport() {
    try {
        $("json-text").value = await go.exportTeam($("team-name").value.trim() || "My team");
    } catch (err) {
        $("json-msg").textContent = errText(err);
    }
}
$("team-name").onchange = refreshTeamExport;

$("team-download").onclick = async () => {
    const name = ($("team-name").value.trim() || "my-team").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");
    try {
        await saveDownload(`team-${name || "export"}.json`, async (put) => put(textToB64($("json-text").value)));
    } catch (err) {
        showBanner(errText(err));
    }
};

$("team-file").onclick = () => $("team-file-input").click();
$("team-file-input").onchange = async () => {
    const file = $("team-file-input").files[0];
    $("team-file-input").value = "";
    if (!file) return;
    $("json-text").value = await file.text();
    $("team-check").click();
};
$("json-text").oninput = () => {
    $("json-apply").disabled = true; // changed: Check again
    $("team-preview").classList.add("hidden");
};

function showTeamReport(r) {
    const verb = {add: "Add", update: "Update", skip: "Skip"};
    const box = $("team-preview");
    box.innerHTML = `<b>${esc(r.name || "Team")}</b>: ${r.applied ? "imported" : "this will happen when you import"}` +
        `<ul>${(r.items || []).map((it) => `<li class="ti-${esc(it.action)}"><span>${esc(verb[it.action] || it.action)} ${esc(it.kind)} <b>${esc(it.name)}</b></span>` +
            (it.note ? `<small>${esc(it.note)}</small>` : "") + "</li>").join("")}</ul>`;
    box.classList.remove("hidden");
}

$("team-check").onclick = async () => {
    $("json-msg").classList.remove("ok");
    try {
        if (isTeamLink($("json-text").value)) {
            // A pasted link: show the team file it holds.
            $("json-text").value = await readTeamLink($("json-text").value);
        }
        const r = await go.importTeam($("json-text").value, false);
        showTeamReport(r);
        const n = (r.items || []).filter((it) => it.action !== "skip").length;
        $("json-msg").textContent = n ? "Check the list, then Import." : "Nothing to import.";
        $("json-apply").disabled = n === 0;
    } catch (err) {
        $("team-preview").classList.add("hidden");
        $("json-msg").textContent = errText(err);
        $("json-apply").disabled = true;
    }
};

$("json-copy").onclick = async () => {
    $("json-text").select();
    try {
        await navigator.clipboard.writeText($("json-text").value);
        $("json-msg").textContent = "Copied.";
    } catch {
        $("json-msg").textContent = "Selected: press ⌘C to copy.";
    }
};

$("team-link").onclick = async () => {
    const msg = $("json-msg");
    msg.classList.remove("ok");
    try {
        const link = await teamLink($("json-text").value);
        if (link.length > MaxLinkLength) {
            msg.textContent = `This team is too big for a link (${Math.round(link.length / 1000)} KB). Send the file instead (Download).`;
            return;
        }
        try {
            await navigator.clipboard.writeText(link);
            msg.textContent = "Link copied. Whoever opens it in their Gotong, or pastes it into Import team, sees the team before importing. " +
                "It holds what the file holds: no chats, notes or keys.";
            msg.classList.add("ok");
        } catch {
            $("json-text").value = link;
            $("json-text").select();
            msg.textContent = "The link is in the box: copy it (⌘C).";
        }
    } catch (err) {
        msg.textContent = errText(err);
    }
};

$("json-apply").onclick = async () => {
    try {
        showTeamReport(await go.importTeam($("json-text").value, true));
        $("json-msg").textContent = "Imported. Imported scheduled tasks are paused.";
        $("json-msg").classList.add("ok");
        $("json-apply").disabled = true;
    } catch (err) {
        $("json-msg").textContent = errText(err);
    }
};
