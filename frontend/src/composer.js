// The message boxes (with @mention autocomplete) and files in messages.

import {locale, t} from "./i18n.js";
import {platform} from "gotong-runtime";
import {icon} from "./icons.js";
import {$, go, local, state} from "./core.js";
import {errText, showBanner} from "./notices.js";
import {botIcon} from "./sidebar.js";
import {openThread} from "./channels.js";
import {esc} from "./markdown.js";
import {b64ToBytes} from "./webapp.js";
import {enterChoice, isSendKey} from "./keys.js";
import {pickTime} from "./timepick.js";
import {setupVoice} from "./voice.js";
import {mirrorMentions} from "./mentionfield.js";
import {membersOf} from "./members.js";

// ---------- composers + @mention autocomplete ----------

const sendTo = (thread) => (text, files) => files.length
    ? go.sendFiles(state.current, thread(), text, files) : go.send(state.current, thread(), text);
// In a project channel a message starts a task: the agents answer in its
// thread, so open it.
setupComposer($("composer"), (text, files) => sendTo(() => "")(text, files).then((res) => {
    if (res?.thread) openThread(res.thread);
    return res;
}));
setupComposer($("thread-composer"), sendTo(() => state.thread));
setupVoice();

// ---------- files in messages ----------

// MAX_FILE_MB matches the server (service.MaxFileBytes).
const MAX_FILE_MB = 10;
// Image types shown as pictures; anything else is a file chip (an SVG is
// never shown as a picture).
export const IMAGE_TYPES = new Set(["image/png", "image/jpeg", "image/gif", "image/webp"]);
const fileCache = new Map(); // file id -> Promise of {name, type, data}

function getFileCached(id) {
    if (!fileCache.has(id)) {
        const p = go.getFile(id);
        p.catch(() => fileCache.delete(id)); // try again next time
        fileCache.set(id, p);
    }
    return fileCache.get(id);
}

export function sizeText(n) {
    return n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MB` : n >= 1024 ? `${Math.round(n / 1024)} KB` : `${n} bytes`;
}

function readBase64(file) {
    return new Promise((resolve, reject) => {
        const r = new FileReader();
        r.onload = () => resolve(String(r.result).replace(/^data:[^,]*,/, ""));
        r.onerror = () => reject(r.error || new Error(t("composer.cant_read_file")));
        r.readAsDataURL(file);
    });
}

// setupAttachments adds files to a composer: the paperclip, paste and drop.
// Each file is uploaded at once and shown as a chip until the message goes.
function setupAttachments(form) {
    const box = form.querySelector(".attachments");
    const picker = form.querySelector(".file-input");
    let items = []; // {key, name, size, type, preview, id, state: "uploading"|"ready"|"error", error}
    let seq = 0;
    const draw = () => {
        box.classList.toggle("hidden", items.length === 0);
        box.innerHTML = items.map((it) => `<span class="att-chip ${it.state}" data-key="${it.key}" title="${esc(it.error || it.name)}">` +
            (it.preview ? `<img src="${it.preview}" alt=""/>` : icon("file")) +
            `<span class="att-name">${esc(it.name)}</span><span class="att-size">${
                it.state === "uploading" ? t("composer.uploading") : it.state === "error" ? t("composer.cant_send") : sizeText(it.size)}</span>` +
            `<button type="button" class="att-remove" title="Remove ${esc(it.name)}" aria-label="Remove ${esc(it.name)}">${icon("close")}</button></span>`).join("");
        for (const b of box.querySelectorAll(".att-remove")) {
            b.onclick = () => {
                const key = b.closest(".att-chip").dataset.key;
                items = items.filter((it) => String(it.key) !== key);
                draw();
            };
        }
    };
    const add = async (file) => {
        const it = {key: ++seq, name: file.name || t("composer.pasted_image"), size: file.size, type: file.type, state: "uploading"};
        items.push(it);
        draw();
        try {
            if (file.size > MAX_FILE_MB << 20) throw new Error(t("composer.too_big", {mb: MAX_FILE_MB}));
            const data = await readBase64(file);
            if (IMAGE_TYPES.has(file.type)) it.preview = `data:${file.type};base64,${data}`;
            draw();
            const ref = await go.uploadFile(it.name, data);
            Object.assign(it, {id: ref.id, name: ref.name, type: ref.type, state: "ready"});
        } catch (err) {
            Object.assign(it, {state: "error", error: errText(err)});
            showBanner(`${it.name}: ${it.error}`);
        }
        draw();
    };
    const addAll = (list) => { for (const f of list) add(f); };
    form.querySelector(".attach-btn").onclick = () => picker.click();
    picker.onchange = () => { addAll([...picker.files]); picker.value = ""; };
    form.querySelector("textarea").addEventListener("paste", (e) => {
        const list = [...(e.clipboardData?.files || [])];
        if (list.length) { e.preventDefault(); addAll(list); }
    });
    form.addEventListener("dragover", (e) => {
        if ([...(e.dataTransfer?.types || [])].includes("Files")) { e.preventDefault(); form.classList.add("drop"); }
    });
    form.addEventListener("dragleave", () => form.classList.remove("drop"));
    form.addEventListener("drop", (e) => {
        form.classList.remove("drop");
        const list = [...(e.dataTransfer?.files || [])];
        if (list.length) { e.preventDefault(); addAll(list); }
    });
    return {
        uploading: () => items.some((it) => it.state === "uploading"),
        ready: () => items.filter((it) => it.state === "ready").map((it) => it.id),
        // take empties the box (the message is on its way); restore puts the
        // files back when sending failed.
        take: () => { const t = items; items = []; draw(); return t; },
        restore: (t) => { items = t.concat(items); draw(); },
    };
}

// filesHTML shows a message's files: images as pictures (loaded from the
// server), other files as chips you can tap to save.
export function filesHTML(files) {
    if (!files?.length) return "";
    return `<div class="msg-files">` + files.map((f) => IMAGE_TYPES.has(f.type)
        ? `<button type="button" class="att-img" data-file="${esc(f.id)}" title="${esc(f.name)}" aria-label="Open ${esc(f.name)}"><span class="att-loading">${esc(f.name)}</span></button>`
        : `<button type="button" class="att-file" data-file="${esc(f.id)}" title="Save ${esc(f.name)}">${icon("file")}` +
          `<span class="att-name">${esc(f.name)}</span><span class="att-size">${sizeText(f.size)}</span></button>`).join("") + `</div>`;
}

export function wireFiles(el) {
    for (const b of el.querySelectorAll(".att-img")) {
        getFileCached(b.dataset.file).then((f) => {
            if (!IMAGE_TYPES.has(f.type)) return;
            b.innerHTML = `<img src="data:${f.type};base64,${f.data}" alt="${esc(f.name)}"/>`;
        }).catch(() => { b.querySelector(".att-loading").textContent = t("composer.cant_load_image"); });
        b.onclick = () => openViewer(b.dataset.file);
    }
    for (const b of el.querySelectorAll(".att-file")) b.onclick = () => saveFile(b.dataset.file);
}

// saveDownload saves a file on this device. write(put) calls put(base64)
// for each piece. The desktop web view ignores <a download> links, so there
// Go shows the normal Save window first and writes the pieces; the web app
// collects them and uses a download link. Returns where the file went on
// desktop, "" for the web app, or null if the Save window was cancelled.
export async function saveDownload(name, write) {
    if (platform === "desktop") {
        const id = await local("SaveStart", name);
        if (!id) return null;
        try {
            await write((b64) => local("SaveWrite", id, b64));
            return await local("SaveEnd", id);
        } catch (err) {
            local("SaveCancel", id).catch(() => {});
            throw err;
        }
    }
    const parts = [];
    await write((b64) => { parts.push(b64ToBytes(b64)); });
    // Always a plain download: a file saved with its own type (text/html)
    // could open as a page inside the app on some browsers.
    const url = URL.createObjectURL(new Blob(parts, {type: "application/octet-stream"}));
    const a = Object.assign(document.createElement("a"), {href: url, download: name});
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 60000);
    return "";
}

export function textToB64(text) {
    const bytes = new TextEncoder().encode(text);
    let bin = "";
    for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
    return btoa(bin);
}

export const savedText = (path) => path ? t("composer.saved_to", {path}) : "";

export async function saveFile(id) {
    try {
        const f = await getFileCached(id);
        await saveDownload(f.name, async (put) => put(f.data));
    } catch (err) {
        showBanner(errText(err));
    }
}

export async function openViewer(id) {
    try {
        const f = await getFileCached(id);
        if (!IMAGE_TYPES.has(f.type)) return saveFile(id);
        showInViewer(f, () => saveFile(id));
    } catch (err) {
        showBanner(errText(err));
    }
}

// TEXT_PREVIEW is how much of a text file the viewer shows (characters).
const TEXT_PREVIEW = 200000;

// showInViewer shows a picture, or a text file as plain text (never as a
// web page), big over the app. save is the Download button.
export function showInViewer(f, save) {
    const img = IMAGE_TYPES.has(f.type);
    $("viewer-img").classList.toggle("hidden", !img);
    $("viewer-text").classList.toggle("hidden", img);
    if (img) {
        $("viewer-img").src = `data:${f.type};base64,${f.data}`;
        $("viewer-img").alt = f.name;
        $("viewer-text").textContent = "";
    } else {
        $("viewer-img").removeAttribute("src");
        let text = new TextDecoder().decode(b64ToBytes(f.data));
        if (text.length > TEXT_PREVIEW) {
            text = text.slice(0, TEXT_PREVIEW) + "\n\n" + t("composer.preview_cut");
        }
        $("viewer-text").textContent = text;
        $("viewer-text").scrollTop = 0;
    }
    $("viewer-name").textContent = f.name;
    $("viewer-save").onclick = save;
    $("viewer").classList.remove("hidden");
}

function closeViewer() {
    $("viewer").classList.add("hidden");
    $("viewer-img").removeAttribute("src");
    $("viewer-text").textContent = "";
}
$("viewer-close").onclick = closeViewer;
$("viewer").onclick = (e) => { if (e.target.id === "viewer") closeViewer(); };
document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && !$("viewer").classList.contains("hidden")) closeViewer();
});

function setupComposer(form, send) {
    const input = form.querySelector("textarea");
    mirrorMentions(input);
    const menu = form.querySelector(".mention-menu");
    const hideMenu = () => menu.classList.add("hidden");
    const autoGrow = () => {
        input.style.height = "auto";
        input.style.height = Math.min(input.scrollHeight, 200) + "px";
    };
    const complete = (handle) => {
        const pos = input.selectionStart;
        const before = input.value.slice(0, pos).replace(/@([a-zA-Z0-9_-]*)$/, `@${handle} `);
        input.value = before + input.value.slice(pos);
        input.selectionStart = input.selectionEnd = before.length;
        hideMenu();
        input.focus();
    };

    const files = setupAttachments(form);

    // Send later: keep the text and send it at the chosen time.
    const later = form.querySelector(".later-btn");
    later.onclick = async () => {
        const text = input.value.trim();
        if (!text) return showBanner(t("composer.later_write_first"));
        if (files.ready().length || files.uploading()) return showBanner(t("composer.later_no_files"));
        const at = await pickTime(later, t("composer.send_later"));
        if (!at) return;
        try {
            await go.sendLater(state.current, form.id === "thread-composer" ? state.thread : "", text, at.toISOString());
            input.value = "";
            autoGrow();
            showBanner(t("composer.will_send", {when: at.toLocaleString(locale(), {weekday: "short", hour: "2-digit", minute: "2-digit"})}), {info: true});
        } catch (err) {
            showBanner(errText(err));
        }
    };

    // The mode dropdown (in the place of one button, so the text box
    // keeps its width on phones): a normal message, deep research (web
    // searches, then a report with sources) or a goal (the agent works in
    // rounds until a check says it is done). The note above the text box
    // says what the mode does; the mode goes back to normal after one send.
    const modeSel = form.querySelector(".mode-select");
    const modePick = form.querySelector(".mode-pick");
    const modeIcons = [...form.querySelectorAll(".mode-icon")];
    const researchNote = form.querySelector(".research-note");
    const goalNote = form.querySelector(".goal-note");
    const placeholders = {research: t("composer.placeholder_research"), goal: t("composer.placeholder_goal")};
    const titles = {"": t("composer.message_mode_normal_deep_research"), research: t("composer.mode_research"), goal: t("composer.mode_goal")};
    // Only these modes exist; anything else (a changed page) is normal.
    const setMode = (v) => {
        const m = Object.hasOwn(titles, v) ? v : "";
        modeSel.value = m;
        form.dataset.mode = m;
        researchNote.classList.toggle("hidden", m !== "research");
        goalNote.classList.toggle("hidden", m !== "goal");
        form.classList.toggle("research-on", m === "research");
        modePick.classList.toggle("on", m !== "");
        modePick.title = titles[m];
        for (const el of modeIcons) el.classList.toggle("hidden", el.dataset.mode !== m);
        input.placeholder = placeholders[m] || t("composer.message");
    };
    modeSel.onchange = () => { setMode(modeSel.value); input.focus(); };
    form.querySelector(".research-off").onclick = () => { setMode(""); input.focus(); };
    form.querySelector(".goal-off").onclick = () => { setMode(""); input.focus(); };

    // sendMode sends a research question or a goal (no files: the agent
    // works from the text).
    const sendMode = async (text, what, call) => {
        if (files.ready().length || files.uploading()) {
            showBanner(t("composer.mode_text_only", {mode: what}));
            return;
        }
        const thread = form.id === "thread-composer" ? state.thread : "";
        input.value = "";
        autoGrow();
        hideMenu();
        try {
            const res = await call(thread);
            setMode("");
            if (!thread && res?.thread) openThread(res.thread);
        } catch (err) {
            input.value = text; // keep the text to fix and try again
            autoGrow();
            showBanner(errText(err));
        }
    };
    const research = (text) => sendMode(text, t("composer.deep_research"), (thread) => go.research(state.current, thread, text));
    const goal = (text) => {
        // The forms have novalidate: these messages show instead of the
        // browser's own bubble, which blocks Send without saying why on phones.
        const rounds = Number(form.querySelector(".goal-rounds").value);
        const budget = Number(form.querySelector(".goal-budget").value);
        if (!Number.isInteger(rounds) || rounds < 2 || rounds > 20) return showBanner(t("composer.rounds_range"));
        if (!(budget >= 0.05 && budget <= 20)) return showBanner(t("composer.budget_range"));
        return sendMode(text, t("composer.goal_mode"), (thread) => go.goal(state.current, thread, text, rounds, budget));
    };

    form.addEventListener("submit", async (e) => {
        e.preventDefault();
        const text = input.value.trim();
        if (modeSel.value) {
            if (text && state.current) await (modeSel.value === "goal" ? goal(text) : research(text));
            return;
        }
        if (files.uploading()) {
            showBanner(t("composer.wait_upload"));
            return;
        }
        const ids = files.ready();
        if (!text && !ids.length) {
            // Only blank lines (the return key on a phone adds them): nothing
            // to send, but clear them so the box shrinks back.
            if (input.value) {
                input.value = "";
                autoGrow();
            }
            return;
        }
        if (!state.current) return;
        input.value = "";
        autoGrow();
        hideMenu();
        const sent = files.take();
        try {
            await send(text, ids);
        } catch (err) {
            files.restore(sent);
            showBanner(errText(err));
        }
    });

    // The phone keyboard's Enter key says what it will do.
    input.addEventListener("focus", () => { input.enterKeyHint = enterChoice() === "send" ? "send" : "enter"; });
    input.addEventListener("keydown", (e) => {
        if (!menu.classList.contains("hidden")) {
            const items = [...menu.querySelectorAll("div")];
            let i = items.findIndex((d) => d.classList.contains("sel"));
            if (e.key === "ArrowDown" || e.key === "ArrowUp") {
                e.preventDefault();
                items[i]?.classList.remove("sel");
                i = (i + (e.key === "ArrowDown" ? 1 : items.length - 1)) % items.length;
                items[i].classList.add("sel");
                return;
            }
            if (e.key === "Enter" || e.key === "Tab") {
                const item = items[Math.max(i, 0)];
                if (item?.dataset.prompt) {
                    e.preventDefault();
                    usePrompt(item.dataset.prompt);
                    return;
                }
                if (item?.dataset.handle) {
                    e.preventDefault();
                    complete(item.dataset.handle);
                    return;
                }
                e.preventDefault(); // the "no quick prompts yet" note
                hideMenu();
                return;
            }
            if (e.key === "Escape") return hideMenu();
        }
        if (isSendKey(e)) {
            e.preventDefault();
            form.requestSubmit();
        }
    });

    // Quick prompts: "/" at the start of an empty box lists your saved prompts.
    const usePrompt = (name) => {
        const p = (state.quickPrompts || []).find((x) => x.name === name);
        hideMenu();
        if (!p) return;
        input.value = p.text;
        autoGrow();
        input.focus();
        input.selectionStart = input.selectionEnd = input.value.length;
    };
    const promptMenu = () => {
        const m = input.value.match(/^\/([a-z0-9_-]*)$/i);
        if (!m) return false;
        const all = state.quickPrompts || [];
        const matches = all.filter((p) => p.name.startsWith(m[1].toLowerCase()));
        if (!all.length) {
            menu.innerHTML = `<div class="prompt-empty">${esc(t("composer.no_prompts"))}</div>`;
        } else if (!matches.length) {
            return false;
        } else {
            menu.innerHTML = matches.map((p, i) =>
                `<div data-prompt="${esc(p.name)}" class="${i === 0 ? "sel" : ""}"><b>/${esc(p.name)}</b> ${esc(p.text.slice(0, 80))}</div>`).join("");
            menu.querySelectorAll("div[data-prompt]").forEach((d) =>
                d.addEventListener("mousedown", (ev) => { ev.preventDefault(); usePrompt(d.dataset.prompt); }));
        }
        menu.classList.remove("hidden");
        return true;
    };

    input.addEventListener("input", () => {
        autoGrow();
        if (promptMenu()) return;
        const m = input.value.slice(0, input.selectionStart).match(/(?:^|\s)@([a-zA-Z0-9_-]*)$/);
        if (!m) return hideMenu();
        // Members first; agents not in this channel come last, marked (mentioning
        // one asks you to add it).
        const ch = state.channels.find((c) => c.id === state.current);
        const members = ch?.kind === "channel" ? membersOf(ch) : state.agents.map((a) => a.handle);
        const matches = state.agents.filter((a) => a.handle.startsWith(m[1].toLowerCase()))
            .sort((a, b) => members.includes(b.handle) - members.includes(a.handle));
        if (!matches.length) return hideMenu();
        menu.innerHTML = matches.map((a, i) =>
            `<div data-handle="${esc(a.handle)}" class="${i === 0 ? "sel" : ""}">${botIcon(a.handle)}<b>@${esc(a.handle)}</b> ${esc(a.name || "")}` +
            (members.includes(a.handle) ? "" : ` <span class="not-member">${esc(t("members.not_member"))}</span>`) + `</div>`).join("");
        menu.querySelectorAll("div").forEach((d) =>
            d.addEventListener("mousedown", (ev) => { ev.preventDefault(); complete(d.dataset.handle); }));
        menu.classList.remove("hidden");
    });
}
