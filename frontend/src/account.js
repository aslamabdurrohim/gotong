// Settings → Account: set up sign-in (the owner's username and password),
// change the password, turn 2FA on and off, backup codes. And the
// "Confirm it's you" box that risky calls ask for once sign-in is on.
import {t} from "./i18n.js";
import {$, go, setConfirmHook} from "./core.js";
import {errText} from "./notices.js";
import {esc} from "./markdown.js";
import {qrSVG} from "./pairqr.js";
import {copyText} from "./messages.js";

let me = null; // the last Me answer

function msg(text, ok = false) {
    $("ac-msg").textContent = text;
    $("ac-msg").classList.toggle("ok", ok);
}

// loadAccount fills the Account section. An older server has no Me: the
// section stays hidden.
export async function loadAccount() {
    msg("");
    try {
        me = await go.me();
    } catch {
        $("ac-section").classList.add("hidden");
        return;
    }
    $("ac-section").classList.remove("hidden");
    if (!me.signIn || !me.user) return showSetup();
    showAccount();
}

// field is a labelled input for the account forms.
const field = (id, label, type = "text", auto = "off", extra = "") =>
    `<label><span>${esc(label)}</span><input id="${id}" type="${type}" autocomplete="${auto}" spellcheck="false" ${extra}/></label>`;

function showSetup() {
    $("ac-body").innerHTML = `<p class="hint">${esc(t("account.off_hint"))}</p>
        <form id="ac-setup" class="ac-form">
            ${field("ac-user", t("signin.username"), "text", "username", `autocapitalize="none" placeholder="sam"`)}
            ${field("ac-pass", t("account.new_password"), "password", "new-password")}
            ${field("ac-pass2", t("account.repeat_password"), "password", "new-password")}
            <small class="hint">${esc(t("account.password_rules"))}</small>
            <div class="row"><button type="submit" class="small">${esc(t("account.set_up"))}</button></div>
        </form>`;
    $("ac-setup").onsubmit = async (e) => {
        e.preventDefault();
        if ($("ac-pass").value !== $("ac-pass2").value) return msg(t("account.passwords_differ"));
        try {
            me = await go.setupSignIn($("ac-user").value.trim(), $("ac-pass").value);
            showAccount();
            msg(t("account.set_up_done"), true);
        } catch (err) {
            msg(errText(err));
        }
    };
}

// roleName spells out each key, so the i18n check finds them all.
function roleName(role) {
    return {owner: t("account.role_owner"), admin: t("account.role_admin"), member: t("account.role_member")}[role] || role;
}

function showAccount() {
    const u = me.user;
    const twoFA = u.twoFactor
        ? `<span><span class="dot on"></span>${esc(t("account.twofa_on"))}</span>
           <span class="hint">${esc(t(u.backupCodesLeft === 1 ? "account.backup_left_one" : "account.backup_left", {n: u.backupCodesLeft || 0}))}</span>`
        : `<span><span class="dot off"></span>${esc(t("account.twofa_off"))}</span>`;
    $("ac-body").innerHTML = `<p>${t("account.signed_in_as", {name: `<b>@${esc(u.username)}</b>`})}
            <span class="ac-role">${esc(roleName(u.role))}</span></p>
        <div class="ac-row"><b>${esc(t("account.twofa"))}</b>${twoFA}</div>
        <p class="hint">${esc(t("account.twofa_hint"))}</p>
        <div class="row ac-buttons">
            <button type="button" id="ac-change" class="small secondary-btn">${esc(t("account.change_password"))}</button>
            ${u.twoFactor
                ? `<button type="button" id="ac-codes" class="small secondary-btn">${esc(t("account.new_codes"))}</button>
                   <button type="button" id="ac-2fa-off" class="small secondary-btn">${esc(t("account.twofa_turn_off"))}</button>`
                : `<button type="button" id="ac-2fa-on" class="small">${esc(t("account.twofa_turn_on"))}</button>`}
        </div>
        <div id="ac-panel" class="ac-panel hidden"></div>`;
    $("ac-change").onclick = showChangePassword;
    if (u.twoFactor) {
        $("ac-codes").onclick = async () => {
            try {
                showBackupCodes(await go.newBackupCodes());
                await refresh();
            } catch (err) {
                msg(errText(err));
            }
        };
        $("ac-2fa-off").onclick = () => {
            msg("");
            const p = panel(`<p>${esc(t("account.twofa_off_confirm"))}</p>
                <div class="row"><button type="button" class="small danger ac-off-yes">${esc(t("account.twofa_turn_off"))}</button>
                    <button type="button" class="small secondary-btn ac-off-no">${esc(t("common.cancel"))}</button></div>`);
            p.querySelector(".ac-off-no").onclick = () => p.classList.add("hidden");
            p.querySelector(".ac-off-yes").onclick = async () => {
                try {
                    await go.turnOffTwoFactor();
                    await loadAccount();
                    msg(t("account.twofa_now_off"), true);
                } catch (err) {
                    msg(errText(err));
                }
            };
        };
    } else {
        $("ac-2fa-on").onclick = showTurnOn;
    }
}

async function refresh() {
    try { me = await go.me(); } catch { /* keep the old one */ }
}

function panel(html) {
    const p = $("ac-panel");
    p.innerHTML = html;
    p.classList.remove("hidden");
    return p;
}

function showChangePassword() {
    msg("");
    panel(`<form id="ac-pw" class="ac-form">
            ${field("ac-cur", t("account.current_password"), "password", "current-password")}
            ${field("ac-new", t("account.new_password"), "password", "new-password")}
            ${field("ac-new2", t("account.repeat_password"), "password", "new-password")}
            <small class="hint">${esc(t("account.password_rules"))} ${esc(t("account.others_sign_out"))}</small>
            <div class="row"><button type="submit" class="small">${esc(t("account.save_password"))}</button></div>
        </form>`);
    $("ac-cur").focus();
    $("ac-pw").onsubmit = async (e) => {
        e.preventDefault();
        if ($("ac-new").value !== $("ac-new2").value) return msg(t("account.passwords_differ"));
        try {
            await go.changePassword($("ac-cur").value, $("ac-new").value);
            $("ac-panel").classList.add("hidden");
            msg(t("account.password_changed"), true);
        } catch (err) {
            msg(errText(err));
        }
    };
}

// showTurnOn: password → a QR code (and the secret to type) → the first
// code from the app → backup codes, shown once.
function showTurnOn() {
    msg("");
    panel(`<form id="ac-2fa-start" class="ac-form">
            <p class="hint">${esc(t("account.twofa_steps"))}</p>
            ${field("ac-2fa-pass", t("signin.password"), "password", "current-password")}
            <div class="row"><button type="submit" class="small">${esc(t("account.next"))}</button></div>
        </form>`);
    $("ac-2fa-pass").focus();
    $("ac-2fa-start").onsubmit = async (e) => {
        e.preventDefault();
        let setup;
        try {
            setup = await go.startTwoFactor($("ac-2fa-pass").value);
        } catch (err) {
            return msg(errText(err));
        }
        msg("");
        const p = panel(`<form id="ac-2fa-confirm" class="ac-form">
                <p>${esc(t("account.scan_qr"))}</p>
                <div class="ac-qr"></div>
                <p class="hint">${esc(t("account.or_type_secret"))} <code class="ac-secret">${esc(setup.secret.replace(/(.{4})/g, "$1 ").trim())}</code></p>
                ${field("ac-2fa-code", t("account.first_code"), "text", "one-time-code", `inputmode="numeric" placeholder="123456"`)}
                <div class="row"><button type="submit" class="small">${esc(t("account.check_code"))}</button></div>
            </form>`);
        p.querySelector(".ac-qr").append(qrSVG(setup.uri, t("account.qr_label")));
        $("ac-2fa-code").focus();
        $("ac-2fa-confirm").onsubmit = async (ev) => {
            ev.preventDefault();
            try {
                const codes = await go.confirmTwoFactor($("ac-2fa-code").value.trim());
                await refresh();
                showAccount();
                showBackupCodes(codes);
                msg(t("account.twofa_now_on"), true);
            } catch (err) {
                msg(errText(err));
            }
        };
    };
}

// showBackupCodes shows new backup codes once, with Copy.
function showBackupCodes(codes) {
    const p = panel(`<div class="ac-codes-box">
            <b>${esc(t("account.backup_codes"))}</b>
            <p class="hint">${esc(t("account.backup_hint"))}</p>
            <ul class="ac-codes">${codes.map((c) => `<li><code>${esc(c)}</code></li>`).join("")}</ul>
            <div class="row"><button type="button" class="small secondary-btn ac-copy">${esc(t("account.copy_codes"))}</button>
                <button type="button" class="small ac-done">${esc(t("account.saved_them"))}</button></div>
        </div>`);
    p.querySelector(".ac-copy").onclick = async (e) => {
        try {
            await copyText(codes.join("\n"));
            e.target.textContent = t("common.copied");
        } catch { /* the codes are on screen */ }
    };
    p.querySelector(".ac-done").onclick = () => showAccount();
}

// ---------- "Confirm it's you" ----------

let pending = null; // resolve of the box that is open

function closeConfirm(ok) {
    $("confirm-modal").classList.add("hidden");
    $("cf-pass").value = $("cf-code").value = "";
    const r = pending;
    pending = null;
    if (r) r(ok);
}

// askConfirm opens the box and resolves true once the server accepted the
// password (and code), false when the person cancels.
function askConfirm() {
    if (pending) return new Promise((r) => {
        const prev = pending;
        pending = (ok) => { prev(ok); r(ok); };
    });
    return new Promise((resolve) => {
        pending = resolve;
        $("cf-msg").textContent = "";
        $("confirm-modal").classList.remove("hidden");
        go.me().then((m) => {
            me = m;
            $("cf-code-row").classList.toggle("hidden", !m.user?.twoFactor);
        }).catch(() => $("cf-code-row").classList.remove("hidden"));
        $("cf-pass").focus();
    });
}

$("cf-form").onsubmit = async (e) => {
    e.preventDefault();
    $("cf-msg").textContent = "";
    try {
        await go.confirmIdentity($("cf-pass").value, $("cf-code").value.trim());
        closeConfirm(true);
    } catch (err) {
        $("cf-msg").textContent = errText(err);
        if (/code/i.test(errText(err))) $("cf-code-row").classList.remove("hidden");
    }
};
$("cf-cancel").onclick = () => closeConfirm(false);
$("cf-close").onclick = () => closeConfirm(false);
$("confirm-modal").addEventListener("keydown", (e) => { if (e.key === "Escape") closeConfirm(false); });

setConfirmHook(askConfirm);
