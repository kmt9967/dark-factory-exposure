// The presentation: the film's own scenes as pages, each with one sentence. node deck.mjs
import { createRequire } from 'node:module'; import { pathToFileURL } from 'node:url'; import { readFileSync, mkdirSync } from 'node:fs';
const { chromium } = createRequire(import.meta.url)('playwright-core');
const j = (f) => JSON.parse(readFileSync(f, 'utf8')), b = await chromium.launch({ channel: 'chrome', headless: true, args: ['--allow-file-access-from-files'] });
const p = await b.newPage({ viewport: { width: 1920, height: 1080 } }); p.on('pageerror', (e) => console.log('PAGE', e.message)); mkdirSync('deck', { recursive: true });
await p.goto(pathToFileURL('film.html').href); await p.evaluate(([a, c, d]) => { window.TL = a; window.CP = c; window.DD = d; return window.init(); }, [j('timeline.json'), j('captions.json'), j('days.json')]);
await p.emulateMedia({ media: 'screen' });
const Q = (n, i) => { const c = j('timeline.json').scenes.find((s) => s.id === n).cues[i]; return (c.t0 + c.t1) / 2; };
const S = [[20, ''], [3, 'The only human input. It names paths, specifications and order. It chooses no design.'],
 [44, 'Five seats. Lead never writes product code, and Gatekeeper never takes the builders’ tests as proof.'], ['flow', ''],
 [Q('handoff', 1), 'A handoff, six minutes in: Gatekeeper disputes how Lead read one rule.'], [Q('handoff', 2), 'Lead accepts the argument, changes the plan and tells Core Builder.'],
 [Q('caught', 1), 'A bad result: Gatekeeper accepts stage 3.'], [Q('caught', 2), 'Seconds later Core Builder objects: a plan with few slots is too slow.'],
 [Q('caught', 4), 'Gatekeeper measures again, withdraws its approval and says why it missed the fault.'], [Q('caught', 5), 'The repaired version is tested for exactly that case and accepted 34 minutes later.'],
 [89, 'What it built: on day 60 of the same simulated quarter, 84 exploited holes stay open, against 394.'], [148, 'All four stages. Every official sample check passes from a fresh copy.'],
 [Q('cost', 0) + 1.5, 'The seats’ instructions, their messages and their tokens are in the repository.'], [Q('cost', 1), 'Known limits are reported, not hidden.'], [Q('cost', 2), 'Two earlier runs with the same instructions were lost and started again from nothing.'], [187, '']];
for (const [i, [t, text]] of S.entries()) {
  await p.evaluate(async ([t, text]) => {
    document.getElementById('flow')?.remove();
    if (t === 'flow') { document.querySelectorAll('.s').forEach((e) => (e.style.display = 'none')); document.body.insertAdjacentHTML('beforeend', `<div id=flow style="position:absolute;left:150px;top:80px;width:1660px;font-size:37px;line-height:1.3;font-weight:350">${[['Lead', 'Opens one specification. Agrees the interface, then hands every seat the full text and the files it owns.'], ['Builders', 'Commit small steps under their own names, in separate files. Report a full revision.'], ['Gatekeeper', 'Writes its requirement list before it sees code. Checks one named revision from a clean copy.'], ['Findings', 'Go to the owner of the file: the rule, the smallest input, expected and actual.'], ['Lead', 'Accepts and freezes the folder. Only then is the next specification opened.']].map(([n, s]) => `<div style="display:flex;gap:36px;margin-bottom:34px"><i style="flex:none;width:14px;border-radius:4px;background:${C[n] ?? (n === 'Builders' ? '#4fd06b' : '#f27c93')}"></i><p style="min-height:104px;display:flex;align-items:center"><span><b style="font-weight:600">${n}</b><br>${s}</span></p></div>`).join('')}</div>`); }
    else { await window.render(t); if (t === 44) for (let k = 0; k < 5; k++) document.getElementById('seat' + k).style.opacity = 1; }
    const c = document.getElementById('cap'); c.textContent = text; c.style.fontSize = '42px'; }, [t, text]);
  await p.pdf({ path: `deck/${String(i + 1).padStart(2, '0')}.pdf`, width: '1920px', height: '1080px', printBackground: true, pageRanges: '1' });
  await p.screenshot({ path: `deck/${String(i + 1).padStart(2, '0')}.jpg`, type: 'jpeg', quality: 80 });
}
// cover and thumbnail
for (const [w, s, o] of [[1920, 1, 'COVER_1920x1080.png'], [1280, 1, 'YOUTUBE_THUMBNAIL.png']]) {
  const q = await b.newPage({ viewport: { width: 1920, height: 1080 }, deviceScaleFactor: w / 1920 }); await q.goto(pathToFileURL('cover.html').href); await q.evaluate(() => document.fonts.ready); await q.screenshot({ path: o }); await q.close(); }
await b.close();
