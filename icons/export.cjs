// Run with Node.js and sharp to regenerate the desktop and mobile icon resources.
const fs = require("node:fs");
const path = require("node:path");
const sharp = require("sharp");
const root = path.resolve(__dirname, "..");
const source = fs.readFileSync(path.join(__dirname, "LanClip.svg"));
const png = size => sharp(source).resize(size).png().toBuffer();

async function exportIcons() {
  const sizes = [16, 20, 24, 28, 32, 40, 48, 64, 96, 128, 256];
  const header = Buffer.alloc(6 + sizes.length * 16);
  header.writeUInt16LE(1, 2);
  header.writeUInt16LE(sizes.length, 4);
  const frames = [];
  let offset = header.length;
  for (const [index, size] of sizes.entries()) {
    const data = await png(size);
    const entry = 6 + index * 16;
    header[entry] = header[entry + 1] = size === 256 ? 0 : size;
    header.writeUInt16LE(1, entry + 4);
    header.writeUInt16LE(32, entry + 6);
    header.writeUInt32LE(data.length, entry + 8);
    header.writeUInt32LE(offset, entry + 12);
    frames.push(data);
    offset += data.length;
  }
  fs.writeFileSync(path.join(__dirname, "LanClip.ico"), Buffer.concat([header, ...frames]));
  fs.mkdirSync(path.join(root, "dist"), { recursive: true });
  fs.writeFileSync(path.join(root, "dist", "LanClip.png"), await png(512));
  fs.writeFileSync(path.join(root, "dist", "LanClip.svg"), source);
  // Both clients serve the same HTML. Keep the icon self-contained for offline use.
  const page = path.join(root, "web/index.html");
  const url = "data:image/svg+xml;base64," + source.toString("base64");
  const html = fs.readFileSync(page, "utf8")
    .replace(/<link rel="icon" [^>]+>/, '<link rel="icon" href="' + url + '">')
    .replace(/<svg class="mark"[\s\S]*?<\/svg>|<img class="mark"[^>]*>/,
      '<img class="mark" alt="" src="' + url + '">');
  fs.writeFileSync(page, html);
  // Mask out the lightning bolt so the system can tint the icon as one silhouette.
  const svg = source.toString("utf8");
  const back = svg.match(/<path fill="url\(#back\)" d="([^"]+)"/)[1];
  const sheet = svg.match(/<path id="sheet" d="([^"]+)"/)[1];
  const flash = svg.match(/<path id="flash" d="([^"]+)"/)[1];
  fs.writeFileSync(path.join(root, "android/src/main/res/drawable/ic_clip.xml"),
    `<vector xmlns:android="http://schemas.android.com/apk/res/android"
    android:width="24dp" android:height="24dp" android:viewportWidth="512" android:viewportHeight="512">
    <path android:fillColor="#FFFFFFFF" android:pathData="${back}"/>
    <path android:fillColor="#FFFFFFFF" android:fillType="evenOdd" android:pathData="${sheet}${flash}"/>
</vector>
`);
  // Adaptive icons have a 108dp canvas. Keep the corners inside the circular mask.
  const res = path.join(root,"android/src/main/res/drawable-nodpi");
  fs.mkdirSync(res,{recursive:true});
  const mark = await png(228);
  await sharp({create:{width:432,height:432,channels:4,background:"#00000000"}})
    .composite([{input:mark,gravity:"centre"}])
    .png().toFile(path.join(res,"lanclip_foreground.png"));
}
exportIcons().catch(err => { console.error(err); process.exitCode = 1; });
