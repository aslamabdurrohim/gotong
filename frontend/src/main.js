// main.js starts the app. Each part of the screen has its own file, and
// importing a file wires up its buttons and events.

import {fillIcons} from "./icons.js";
import {startI18n} from "./i18n.js";
import {errText, showBanner} from "./notices.js";
import {init} from "./startup.js";
import {watchHands} from "./hands.js";
import "./core.js";
import "./sidebar.js";
import "./channels.js";
import "./runs.js";
import "./messages.js";
import "./markdown.js";
import "./composer.js";
import "./agenteditor.js";
import "./team.js";
import "./appearance.js";
import "./library.js";
import "./search.js";
import "./routines.js";
import "./aboutme.js";
import "./settings.js";
import "./account.js";
import "./localmodels.js";
import "./projects.js";
import "./webapp.js";
import "./mcp.js";
import "./skills.js";
import "./catchup.js";
import "./saved.js";
import "./timers.js";

startI18n(); // first: fillIcons copies titles into aria-labels
fillIcons();
watchHands();
init().catch((err) => showBanner(errText(err)));
