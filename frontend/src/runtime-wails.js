// Desktop runtime: the Wails bridge to Go.
export { Call, Events } from "@wailsio/runtime";
import { Browser } from "@wailsio/runtime";
// Links open in your browser.
export const openURL = (url) => Browser.OpenURL(url);
export const platform = "desktop";
export const token = null;
export const rpc = null;
export const pair = null;
