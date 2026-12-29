// Spoken replies: Settings → Spoken replies (model, voice, Telegram), and
// the Listen button on agents' replies (the server reads the reply aloud
// with the chosen speech model; the audio plays here).

import {t} from "./i18n.js";
import {$, go, state} from "./core.js";
import {esc} from "./markdown.js";
import {errText, showBanner} from "./notices.js";
import {icon} from "./icons.js";
import {b64ToBytes} from "./webapp.js";

let models = [];
let player = null, playing = ""; // one reply plays at a time

export async function loadSpeechSettings() {
    const sec = $("speech-section");
    $("speech-msg").textContent = "";
    let s;
    try {
        s = await go.speech();
    } catch {
        sec.classList.add("hidden"); // an older server
        return;
    }
    state.speechOn = !!s.model;
    sec.classList.remove("hidden");
    $("speech-ready").classList.toggle("hidden", s.ready);
    $("speech-telegram").checked = s.telegram;
    const sel = $("speech-model");
    sel.innerHTML = `<option value="">${esc(t("routine.off_cap"))}</option>` + (s.model ? `<option value="${esc(s.model)}">${esc(s.model)}</option>` : "");
    sel.value = s.model;
    fillVoices(s.voice);
    try {
        models = (await go.speechModels()) || [];
        if (s.model && !models.some((m) => m.id === s.model)) models.unshift({id: s.model, name: s.model, voices: []});
        sel.innerHTML = `<option value="">${esc(t("routine.off_cap"))}</option>` +
            models.map((m) => `<option value="${esc(m.id)}">${esc(m.name)} (${esc(m.id)})</option>`).join("");
        sel.value = s.model;
        fillVoices(s.voice);
    } catch {
        // Keep the current model; the list needs the internet.
    }
}

function fillVoices(current) {
    const m = models.find((x) => x.id === $("speech-model").value);
    const voices = [...(m?.voices || [])];
    if (current && !voices.includes(current)) voices.unshift(current);
    $("speech-voice").innerHTML = `<option value="">${esc(t("speech.model_default"))}</option>` +
        voices.map((v) => `<option value="${esc(v)}">${esc(v)}</option>`).join("");
    $("speech-voice").value = current || "";
}
$("speech-model").onchange = () => fillVoices("");

$("speech-save").onclick = async () => {
    const msg = $("speech-msg");
    msg.classList.remove("ok");
    try {
        const s = await go.setSpeech($("speech-model").value, $("speech-voice").value, $("speech-telegram").checked);
        state.speechOn = !!s.model;
        $("speech-telegram").checked = s.telegram;
        msg.textContent = t(s.model ? "speech.saved_on" : "speech.saved_off");
        msg.classList.add("ok");
    } catch (err) {
        msg.textContent = errText(err);
    }
};

// listen plays an agent's reply (or stops it when it is playing).
let playURL = ""; // the audio being played (revoked when the next starts)

export async function listen(m, btn) {
    if (player && playing === m.id) {
        player.pause();
        player = null;
        playing = "";
        btn.classList.remove("playing");
        return;
    }
    player?.pause();
    for (const b of document.querySelectorAll(".msg [data-act='listen'].playing")) b.classList.remove("playing");
    btn.classList.add("busy");
    btn.disabled = true;
    try {
        const r = await go.speakMessage(m.id);
        // A blob: address (the page's CSP allows media from blob:, not data:).
        if (playURL) URL.revokeObjectURL(playURL);
        playURL = URL.createObjectURL(new Blob([b64ToBytes(r.audio)], {type: `audio/${r.format === "mp3" ? "mpeg" : r.format}`}));
        player = new Audio(playURL);
        playing = m.id;
        btn.classList.add("playing");
        player.onended = () => {
            btn.classList.remove("playing");
            if (playing === m.id) playing = "";
        };
        await player.play();
    } catch (err) {
        btn.classList.remove("playing");
        showBanner(t("speech.failed", {error: errText(err)}));
    } finally {
        btn.classList.remove("busy");
        btn.disabled = false;
    }
}

// noteSpeech learns at start whether spoken replies are on, and adds the
// Listen button to replies already on screen.
export async function noteSpeech() {
    try {
        state.speechOn = !!(await go.speech()).model;
    } catch {
        state.speechOn = false; // an older server
    }
    if (!state.speechOn) return;
    for (const el of document.querySelectorAll(".msg.agent[data-id]")) {
        const actions = el.querySelector(".msg-actions");
        if (!actions || actions.querySelector('[data-act="listen"]')) continue;
        actions.insertAdjacentHTML("afterbegin", `<button type="button" class="icon-btn" data-act="listen" title="Listen" aria-label="Listen">${icon("speaker")}</button>`);
        const b = actions.querySelector('[data-act="listen"]');
        b.onclick = () => listen({id: el.dataset.id}, b);
    }
}
