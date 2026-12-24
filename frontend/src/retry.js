// "Try again with another model" on an agent's reply: the agent answers
// once more with the model you pick; its own model stays the same.

import {$, go, state} from "./core.js";
import {errText} from "./notices.js";
import {attachModelPicker} from "./modelpicker.js";
import {loadModels} from "./agenteditor.js";

let retrying = null; // the reply being tried again

export function openRetry(m) {
    retrying = m;
    const agent = state.agents?.find((a) => a.handle === m.author);
    $("retry-what").textContent = `@${m.author} answers again` + (agent?.model ? ` (it uses ${agent.model}).` : ".");
    $("retry-model").value = "";
    $("retry-error").textContent = "";
    $("retry-go").disabled = false;
    // No focus on the model field: its list would open over the buttons.
    $("retry-modal").classList.remove("hidden");
}

const close = () => {
    retrying = null;
    $("retry-modal").classList.add("hidden");
};
$("retry-close").onclick = close;
$("retry-cancel").onclick = close;

attachModelPicker($("retry-model"), {load: loadModels});

$("retry-go").onclick = async () => {
    const model = $("retry-model").value.trim();
    if (!model) {
        $("retry-error").textContent = "Pick a model first.";
        return;
    }
    $("retry-go").disabled = true;
    try {
        await go.retry(retrying.id, model);
        close();
    } catch (err) {
        $("retry-error").textContent = errText(err);
        $("retry-go").disabled = false;
    }
};
