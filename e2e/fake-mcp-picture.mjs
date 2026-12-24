// A tiny MCP server (stdio) for the UI tests: one tool, "snap", that
// returns a picture, like a browser screenshot. Usage: node fake-mcp-picture.mjs
import readline from "node:readline";
import zlib from "node:zlib";

// A 96×64 PNG with a blue-green gradient.
function png() {
  const w = 96, h = 64;
  const rows = [];
  for (let y = 0; y < h; y++) {
    const row = Buffer.alloc(1 + w * 3);
    for (let x = 0; x < w; x++) row.set([40 + x * 2, 90 + y * 2, 200], 1 + x * 3);
    rows.push(row);
  }
  const crcTable = Array.from({ length: 256 }, (_, n) => {
    let c = n;
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    return c >>> 0;
  });
  const crc = (buf) => {
    let c = 0xffffffff;
    for (const b of buf) c = crcTable[(c ^ b) & 0xff] ^ (c >>> 8);
    return (c ^ 0xffffffff) >>> 0;
  };
  const chunk = (type, data) => {
    const len = Buffer.alloc(4); len.writeUInt32BE(data.length);
    const td = Buffer.concat([Buffer.from(type), data]);
    const c = Buffer.alloc(4); c.writeUInt32BE(crc(td));
    return Buffer.concat([len, td, c]);
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(w, 0); ihdr.writeUInt32BE(h, 4); ihdr.set([8, 2, 0, 0, 0], 8);
  return Buffer.concat([Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", ihdr), chunk("IDAT", zlib.deflateSync(Buffer.concat(rows))), chunk("IEND", Buffer.alloc(0))]);
}

const out = (msg) => process.stdout.write(JSON.stringify({ jsonrpc: "2.0", ...msg }) + "\n");
readline.createInterface({ input: process.stdin }).on("line", (line) => {
  let m;
  try { m = JSON.parse(line); } catch { return; }
  if (m.id === undefined) return; // notifications
  switch (m.method) {
    case "initialize":
      return out({ id: m.id, result: { protocolVersion: m.params?.protocolVersion || "2025-06-18",
        capabilities: { tools: {} }, serverInfo: { name: "fake-picture", version: "1.0.0" } } });
    case "tools/list":
      return out({ id: m.id, result: { tools: [{ name: "snap", description: "Takes a picture.",
        inputSchema: { type: "object", properties: {} } }] } });
    case "tools/call":
      return out({ id: m.id, result: { content: [
        { type: "text", text: "Took a picture." },
        { type: "image", mimeType: "image/png", data: png().toString("base64") }] } });
    default:
      return out({ id: m.id, error: { code: -32601, message: "no such method" } });
  }
});
