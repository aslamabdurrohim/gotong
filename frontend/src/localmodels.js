// Settings: local models.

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
    const tokens = (n) => n.toLocaleString("en-US");
    const model = (m) => `<code>${esc(m)}</code>` + (ctx[m] ? ` <span class="hint">(running, ${tokens(ctx[m])} tokens of context)</span>` : "");
    const small = (st.smallContext || []).map((m) =>
        `<p class="key-error lm-small">${esc(m)} runs with only ${tokens(ctx[m])} tokens of context. Agents with tools need about 16,000; ` +
        `with less, Ollama drops the start of the conversation without telling. Start Ollama with ` +
        `<code>OLLAMA_CONTEXT_LENGTH=16384</code> (or set the context length in the Ollama app's settings), then restart it.</p>`).join("");
    return !st.url ? `<span class="hint">Off.</span>`
        : st.error ? `<span class="key-error">Can't reach it: ${esc(st.error)}</span>`
        : st.models.length ? `<span>${st.models.length} model(s): ${st.models.map(model).join(" ")}</span>${small}`
        : `<span class="hint">Reached, but it has no models yet (for Ollama: <code>ollama pull qwen3:8b</code>).</span>`;
}

function localServerEl(st, first) {
    const el = document.createElement("div");
    el.className = "lm-server";
    el.innerHTML = first
        ? `<div class="lm-head"><b>Main server</b> <span class="hint">models: <code>local/…</code></span></div>`
        : `<div class="lm-head"><label>Name <input class="lm-name" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder="e.g. pc2" maxlength="24"/></label>
            <button type="button" class="icon-btn lm-remove" title="Remove this server" aria-label="Remove this server">${icon("close")}</button></div>`;
    el.insertAdjacentHTML("beforeend", `<label>Address <input class="lm-url" autocomplete="off" spellcheck="false"
        placeholder="${first ? "http://127.0.0.1:11434/v1 (empty = off)" : "http://192.168.1.20:11434/v1"}"/></label>
        <div class="lm-status wh-info"${first ? ' id="lm-status"' : ""}></div>`);
    el.querySelector(".lm-url").value = st?.url || "";
    if (!first) {
        el.querySelector(".lm-name").value = st?.name || "";
        el.querySelector(".lm-remove").onclick = () => el.remove();
    }
    el.querySelector(".lm-status").innerHTML = st ? localStatusHTML(st) : `<span class="hint">New: press Save and check.</span>`;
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
    msg.textContent = "Checking…";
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
        msg.textContent = !on.length ? "Local models are off." : down.length ? "Saved, but a server didn't answer (see above)." : "Saved.";
        if (on.length && !down.length) msg.classList.add("ok");
        forgetModels(); // the pickers list the local models next time
    } catch (err) {
        msg.textContent = errText(err);
    }
};

$("cn-test").onclick = async () => {
    const msg = $("cn-msg");
    msg.classList.remove("ok");
    msg.textContent = "Testing…";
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
    $("cn-msg").textContent = "Connecting…";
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
    if (!confirm("Disconnect from this server? You need a new pairing code to connect again.")) return;
    try {
        await local("Disconnect");
        location.reload();
    } catch (err) {
        $("cn-msg").textContent = errText(err);
    }
};
