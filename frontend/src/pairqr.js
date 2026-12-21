// QR codes for pairing links, drawn by the app itself (the server never
// makes one). A phone's camera reads the link and opens it; the person still
// taps Connect there.
//
// Dark squares on a white card with a quiet border of 4 squares: cameras
// need that contrast and border, also in dark mode.

import qrcode from "qrcode-generator";

const QUIET = 4; // squares of white border, as the QR standard asks

// qrSVG returns an SVG drawing of text as a QR code. "M" error correction
// still reads well when the screen has a glare.
export function qrSVG(text, label) {
    const qr = qrcode(0, "M");
    qr.addData(text, "Byte");
    qr.make();
    const n = qr.getModuleCount();
    const size = n + QUIET * 2;
    let d = "";
    for (let r = 0; r < n; r++) {
        for (let c = 0; c < n; c++) {
            if (qr.isDark(r, c)) d += `M${c + QUIET} ${r + QUIET}h1v1h-1z`;
        }
    }
    const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", `0 0 ${size} ${size}`);
    svg.setAttribute("shape-rendering", "crispEdges");
    svg.setAttribute("role", "img");
    svg.setAttribute("aria-label", label);
    svg.classList.add("qr");
    const bg = document.createElementNS(svg.namespaceURI, "rect");
    bg.setAttribute("width", size);
    bg.setAttribute("height", size);
    bg.setAttribute("fill", "#fff");
    const path = document.createElementNS(svg.namespaceURI, "path");
    path.setAttribute("d", d);
    path.setAttribute("fill", "#000");
    svg.append(bg, path);
    return svg;
}
