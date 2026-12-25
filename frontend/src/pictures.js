// Settings → Pictures: the image model agents make pictures with.

import {$, go} from "./core.js";
import {errText} from "./notices.js";

const esc = (s) => String(s).replace(/[&<>"']/g, (c) => ({"&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;"}[c]));

export async function loadPictureSettings() {
    const sec = $("picture-section");
    $("picture-msg").textContent = "";
    let p;
    try {
        p = await go.pictures();
    } catch {
        sec.classList.add("hidden"); // an older server
        return;
    }
    sec.classList.remove("hidden");
    $("picture-ready").classList.toggle("hidden", p.ready);
    const sel = $("picture-model");
    const off = `<option value="">Off (agents can't make pictures)</option>`;
    const current = p.model ? `<option value="${esc(p.model)}">${esc(p.model)}</option>` : "";
    sel.innerHTML = off + current;
    sel.value = p.model || "";
    try {
        const list = (await go.pictureModels()) || [];
        if (p.model && !list.some((m) => m.id === p.model)) list.unshift({id: p.model, name: p.model});
        sel.innerHTML = off + list.map((m) => `<option value="${esc(m.id)}">${esc(m.name)} (${esc(m.id)})</option>`).join("");
        sel.value = p.model || "";
    } catch {
        // Keep just the current model; the list needs the internet.
    }
}

$("picture-save").onclick = async () => {
    const msg = $("picture-msg");
    msg.classList.remove("ok");
    try {
        const p = await go.setPictures($("picture-model").value);
        msg.textContent = p.model ? "Saved. Agents can make pictures now." : "Saved. Pictures are off.";
        msg.classList.add("ok");
    } catch (err) {
        msg.textContent = errText(err);
    }
};
