// Renders film.html frame by frame. node film.mjs still 5 12 ...   or   node film.mjs all
import { createRequire } from 'node:module'; import { pathToFileURL } from 'node:url'; import { readFileSync } from 'node:fs'; import { spawn } from 'node:child_process';
const { chromium } = createRequire(import.meta.url)('playwright-core');
const j = (f) => JSON.parse(readFileSync(f, 'utf8')), b = await chromium.launch({ channel: 'chrome', headless: true, args: ['--allow-file-access-from-files'] });
const p = await b.newPage({ viewport: { width: 1920, height: 1080 } }); p.on('pageerror', (e) => console.log('PAGE', e.message));
const tl = j('timeline.json'); await p.goto(pathToFileURL('film.html').href);
await p.evaluate(([a, c, d]) => { window.TL = a; window.CP = c; window.DD = d; return window.init(); }, [tl, j('captions.json'), j('days.json')]);
if (process.argv[2] === 'still') for (const t of process.argv.slice(3)) { await p.evaluate((t) => window.render(t), +t); await p.screenshot({ path: `chk/${t}.jpg`, type: 'jpeg', quality: 85 }); }
else { const n = Math.ceil(tl.total * 30), f = spawn('ffmpeg', ['-y', '-loglevel', 'error', '-f', 'image2pipe', '-c:v', 'mjpeg', '-r', '30', '-i', '-', '-vf', 'scale=out_color_matrix=bt709:out_range=tv', '-c:v', 'libx264', '-preset', 'fast', '-crf', '14', '-pix_fmt', 'yuv420p', 'picture.mp4'], { stdio: ['pipe', 'inherit', 'inherit'] });
  let key, buf, shots = 0; for (let i = 0; i < n; i++) { const k = await p.evaluate((t) => window.render(t), i / 30); if (k !== key) { buf = await p.screenshot({ type: 'jpeg', quality: 96 }); key = k; shots++; } if (!f.stdin.write(buf)) await new Promise((r) => f.stdin.once('drain', r)); if (i % 900 === 0) console.log(i, '/', n, shots); }
  f.stdin.end(); await new Promise((r) => f.on('close', r)); console.log('done', n, shots); }
await b.close();
