// Settings: local models.

import {locale, t} from "./i18n.js";
import {icon} from "./icons.js";
import {$, go, local} from "./core.js";
import {errText} from "./notices.js";
import {esc} from "./markdown.js";
import {forgetModels} from "./agenteditor.js";

// isLocalID: local/model on the main local server, local@name/model on another.
export const isLocalID = (id) => /^local(\/|@[^/]+\/)./.test(String(id || ""));

// One block per server: the main one (local/…) first, then named ones
// (local@name/…), each with its address and what it offers.
function localStatusHTML(st) {
    const ctx = st.contexts || {};
    const tokens = (n) => n.toLocaleString(locale() || "en-US");
    const model = (m) => `<code>${esc(m)}</code>` + (ctx[m] ? ` <span class="hint">${esc(t("lm.running", {n: tokens(ctx[m])}))}</span>` : "");
    const small = (st.smallContext || []).map((m) =>
        `<p class="key-error lm-small">${t("lm.small_context", {model: esc(m), n: tokens(ctx[m]), need: tokens(16000), setting: "<code>OLLAMA_CONTEXT_LENGTH=16384</code>"})}</p>`).join("");
    return !st.url ? `<span class="hint">${esc(t("lm.off"))}</span>`
        : st.error ? `<span class="key-error">${esc(t("lm.cant_reach", {error: st.error}))}</span>`
        : st.models.length ? `<span>${esc(t("lm.models", {n: st.models.length}))} ${st.models.map(model).join(" ")}</span>${small}`
        : `<span class="hint">${t("lm.no_models", {command: "<code>ollama pull qwen3:8b</code>"})}</span>`;
}

function localServerEl(st, first) {
    const el = document.createElement("div");
    el.className = "lm-server";
    el.innerHTML = first
        ? `<div class="lm-head"><b>${esc(t("lm.main_server"))}</b> <span class="hint">${t("lm.models_prefix", {prefix: "<code>local/…</code>"})}</span></div>`
        : `<div class="lm-head"><label>${esc(t("common.name"))} <input class="lm-name" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder="${esc(t("lm.name_example", {example: "pc2"}))}" maxlength="24"/></label>
            <button type="button" class="icon-btn lm-remove" title="${esc(t("lm.remove_server"))}" aria-label="${esc(t("lm.remove_server"))}">${icon("close")}</button></div>`;
    el.insertAdjacentHTML("beforeend", `<label>${esc(t("lm.address"))} <input class="lm-url" autocomplete="off" spellcheck="false"
        placeholder="${first ? esc(t("lm.address_empty_off", {url: "http://127.0.0.1:11434/v1"})) : "http://192.168.1.20:11434/v1"}"/></label>
        <div class="lm-status wh-info"${first ? ' id="lm-status"' : ""}></div>`);
    el.querySelector(".lm-url").value = st?.url || "";
    if (!first) {
        el.querySelector(".lm-name").value = st?.name || "";
        el.querySelector(".lm-remove").onclick = () => el.remove();
    }
    el.querySelector(".lm-status").innerHTML = st ? localStatusHTML(st) : `<span class="hint">${esc(t("lm.new_save"))}</span>`;
    return el;
}

function showLocalModels(l) {
    // An older server sends only the first server's fields.
    const servers = l.servers?.length ? l.servers : [l];
    const box = $("lm-servers");
    box.innerHTML = "";
    servers.forEach((st, i) => box.appendChild(localServerEl(st, i === 0)));
}

export async function loadLocalModels() {
    $("lm-msg").textContent = "";
    try {
        showLocalModels(await go.localModels());
    } catch (err) {
        $("lm-msg").textContent = errText(err);
    }
}

$("lm-add").onclick = () => {
    const box = $("lm-servers");
    if (!box.children.length) box.appendChild(localServerEl(null, true));
    const el = localServerEl(null, false);
    box.appendChild(el);
    el.querySelector(".lm-name").focus();
};

$("lm-save").onclick = async () => {
    const msg = $("lm-msg");
    msg.classList.remove("ok");
    msg.textContent = t("conn.checking");
    const servers = [...$("lm-servers").querySelectorAll(".lm-server")].map((el) => ({
        name: el.querySelector(".lm-name")?.value.trim().toLowerCase() || "",
        url: el.querySelector(".lm-url").value.trim(),
    })).filter((s, i) => i === 0 || s.name || s.url);
    try {
        // An older server has only one address.
        const l = servers.length > 1 || go.hasLocalServers !== false
            ? await go.setLocalServers(servers).catch((err) => {
                if (servers.length > 1 || !/unknown method|not found/i.test(errText(err))) throw err;
                go.hasLocalServers = false;
                return go.setLocalModels(servers[0]?.url || "");
            })
            : await go.setLocalModels(servers[0]?.url || "");
        showLocalModels(l);
        const list = l.servers?.length ? l.servers : [l];
        const on = list.filter((s) => s.url);
        const down = on.filter((s) => s.error);
        msg.textContent = t(!on.length ? "lm.all_off" : down.length ? "lm.saved_down" : "common.saved");
        if (on.length && !down.length) msg.classList.add("ok");
        forgetModels(); // the pickers list the local models next time
    } catch (err) {
        msg.textContent = errText(err);
    }
};

$("cn-test").onclick = async () => {
    const msg = $("cn-msg");
    msg.classList.remove("ok");
    msg.textContent = t("server.testing");
    const code = $("cn-token").value.trim();
    try {
        // A pairing code works once, so Test only checks a device token (or the saved one).
        msg.textContent = await go.testConnection($("cn-url").value, code.startsWith("gts_") ? code : "");
        msg.classList.add("ok");
    } catch (err) {
        msg.textContent = errText(err);
    }
};

$("cn-save").onclick = async () => {
    $("cn-msg").textContent = t("server.connecting");
    const code = $("cn-token").value.trim();
    try {
        if (code) await local("Pair", $("cn-url").value, code);
        else await go.setConnection($("cn-url").value, "");
        location.reload();
    } catch (err) {
        $("cn-msg").textContent = errText(err);
    }
};

$("cn-forget").onclick = async () => {
    if (!confirm(t("server.confirm_disconnect"))) return;
    try {
        await local("Disconnect");
        location.reload();
    } catch (err) {
        $("cn-msg").textContent = errText(err);
    }
};
