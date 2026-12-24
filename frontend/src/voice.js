// Voice notes: the mic button next to Send records you; the server turns
// the recording into text (Settings → Voice notes), and the text goes into
// the message box, so you can fix a word before you send it.
//
// The browser asks for the microphone the first time. It works only on a
// secure page (https, or the server's own address on this computer).

import {$, go} from "./core.js";
import {errText, showBanner} from "./notices.js";
import {icon} from "./icons.js";

// MAX_SECONDS keeps a recording well under the server's size limits.
export const MAX_SECONDS = 5 * 60;

// The audio types browsers record, best first, and the format name the
// server's speech-to-text wants for each.
const TYPES = [["audio/webm", "webm"], ["audio/mp4", "m4a"], ["audio/ogg", "ogg"], ["audio/aac", "aac"]];

export const canRecord = () => !!(window.isSecureContext && navigator.mediaDevices?.getUserMedia && window.MediaRecorder);

export function formatFor(mimeType) {
    const t = String(mimeType || "").split(";")[0].trim().toLowerCase();
    return (TYPES.find(([m]) => m === t) || [null, ""])[1];
}

function pickType() {
    for (const [m] of TYPES) {
        if (MediaRecorder.isTypeSupported?.(m)) return m;
    }
    return ""; // the browser's own choice
}

let active = null; // the recording now: {form, recorder, stream, chunks, timer, started}

const clock = (s) => `${Math.floor(s / 60)}:${String(Math.floor(s % 60)).padStart(2, "0")}`;

function setState(btn, mode, seconds = 0) {
    const form = btn.closest("form");
    form.classList.toggle("recording", mode === "recording");
    btn.classList.toggle("busy", mode === "working");
    btn.disabled = mode === "working";
    // While recording, only the clock changes: the button keeps its parts.
    const time = btn.querySelector(".rec-time");
    if (mode === "recording" && time) {
        time.textContent = clock(seconds);
        return;
    }
    btn.innerHTML = icon(mode === "recording" ? "stop" : "mic") +
        (mode === "recording" ? `<span class="rec-time">${clock(seconds)}</span>` : "");
    const label = mode === "recording" ? "Stop and turn into text" : mode === "working" ? "Turning your voice into text…" : "Record a voice note";
    btn.title = label;
    btn.setAttribute("aria-label", label);
}

async function start(btn) {
    const form = btn.closest("form");
    let stream;
    try {
        stream = await navigator.mediaDevices.getUserMedia({audio: true});
    } catch (err) {
        showBanner(err?.name === "NotAllowedError"
            ? "Gotong may not use the microphone. Allow it in your browser's or phone's settings, then try again."
            : "Can't start the microphone: " + errText(err));
        return;
    }
    const type = pickType();
    const recorder = new MediaRecorder(stream, type ? {mimeType: type} : undefined);
    const rec = {form, recorder, stream, chunks: [], started: Date.now(), btn};
    recorder.ondataavailable = (e) => { if (e.data?.size) rec.chunks.push(e.data); };
    recorder.onstop = () => finish(rec);
    recorder.start();
    active = rec;
    setState(btn, "recording");
    rec.timer = setInterval(() => {
        const s = (Date.now() - rec.started) / 1000;
        setState(btn, "recording", s);
        if (s >= MAX_SECONDS) stop();
    }, 500);
}

function stop() {
    if (!active) return;
    clearInterval(active.timer);
    if (active.recorder.state !== "inactive") active.recorder.stop();
}

async function finish(rec) {
    active = null;
    rec.stream.getTracks().forEach((t) => t.stop());
    const blob = new Blob(rec.chunks, {type: rec.recorder.mimeType || rec.chunks[0]?.type || ""});
    const format = formatFor(blob.type);
    if (!blob.size) {
        setState(rec.btn, "idle");
        return showBanner("Nothing was recorded. Try again.");
    }
    if (!format) {
        setState(rec.btn, "idle");
        return showBanner(`This browser records ${blob.type || "an unknown audio type"}, which Gotong can't turn into text.`);
    }
    setState(rec.btn, "working");
    try {
        const tr = await go.transcribe(await toBase64(blob), format);
        insertText(rec.form.querySelector("textarea"), tr.text);
    } catch (err) {
        showBanner("Voice note: " + errText(err));
    } finally {
        setState(rec.btn, "idle");
    }
}

// insertText puts the words where the cursor is (or at the end), with a
// space between them and what is already there.
export function insertText(input, text) {
    const at = input === document.activeElement ? input.selectionStart : input.value.length;
    const before = input.value.slice(0, at), after = input.value.slice(at);
    const pad = before && !/\s$/.test(before) ? " " : "";
    input.value = before + pad + text + (after && !/^\s/.test(after) ? " " : "") + after;
    const end = (before + pad + text).length;
    input.focus();
    input.selectionStart = input.selectionEnd = end;
    input.dispatchEvent(new Event("input", {bubbles: true})); // grow the box
}

function toBase64(blob) {
    return new Promise((resolve, reject) => {
        const r = new FileReader();
        r.onload = () => resolve(String(r.result).split(",")[1] || "");
        r.onerror = () => reject(r.error);
        r.readAsDataURL(blob);
    });
}

// setupVoice shows the mic buttons where recording works.
export function setupVoice() {
    for (const btn of document.querySelectorAll(".composer .mic-btn")) {
        btn.classList.toggle("hidden", !canRecord());
        setState(btn, "idle");
        btn.onclick = () => {
            if (active && active.btn === btn) return stop();
            if (active) return showBanner("Another voice note is recording. Stop it first.");
            start(btn);
        };
    }
}

// ---------- Settings → Voice notes ----------

export async function loadVoiceSettings() {
    const sec = $("voice-section");
    $("voice-msg").textContent = "";
    let v;
    try {
        v = await go.voice();
    } catch {
        sec.classList.add("hidden"); // an older server
        return;
    }
    sec.classList.remove("hidden");
    $("voice-language").value = v.language || "";
    $("voice-ready").classList.toggle("hidden", v.ready);
    const sel = $("voice-model");
    sel.innerHTML = `<option value="${v.model}">${v.model}</option>`;
    sel.value = v.model;
    try {
        const list = (await go.voiceModels()) || [];
        const esc = (s) => String(s).replace(/[&<>"']/g, (c) => ({"&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;"}[c]));
        if (!list.some((m) => m.id === v.model)) list.unshift({id: v.model, name: v.model});
        sel.innerHTML = list.map((m) => `<option value="${esc(m.id)}">${esc(m.name)} (${esc(m.id)})</option>`).join("");
        sel.value = v.model;
    } catch {
        // Keep just the current model; the list needs the internet.
    }
}

$("voice-save").onclick = async () => {
    const msg = $("voice-msg");
    msg.classList.remove("ok");
    try {
        await go.setVoice($("voice-model").value, $("voice-language").value);
        msg.textContent = "Saved.";
        msg.classList.add("ok");
    } catch (err) {
        msg.textContent = errText(err);
    }
};
