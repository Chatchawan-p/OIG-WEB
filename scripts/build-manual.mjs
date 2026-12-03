// Builds manual/index.html (served at /manual) and manual/OIG-user-manual.pdf
// from docs/user-manual.md.
//
//   npm install --no-save marked@12
//   node scripts/build-manual.mjs
//
// The PDF step needs Google Chrome (set CHROME=/path/to/chrome if it is not at the macOS default).
import { execFileSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { Marked } from 'marked';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const source = readFileSync(resolve(root, 'docs/user-manual.md'), 'utf8');
const outDir = resolve(root, 'manual');
mkdirSync(outDir, { recursive: true });

// Stable ids so the table of contents links work (GitHub-style slugs keep Thai letters and their vowel/tone marks).
const slug = text => text.toLowerCase().replace(/<[^>]+>/g, '').replace(/[^\p{L}\p{M}\p{N}\s-]/gu, '').trim().replace(/\s+/g, '-');
const marked = new Marked({
    gfm: true,
    renderer: {
        heading(text, level) { return `<h${level} id="${slug(text)}">${text}</h${level}>\n`; }
    }
});

const body = marked.parse(source);
const html = `<!doctype html>
<html lang="th">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>คู่มือการใช้งานระบบ OIG</title>
<link rel="icon" href="data:,">
<link rel="preconnect" href="https://fonts.googleapis.com">
<link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link href="https://fonts.googleapis.com/css2?family=Prompt:wght@300;400;500;600;700&display=swap" rel="stylesheet">
<style>
  :root { --navy: #0B1E36; --navy2: #173154; --gold: #D4AF37; --ink: #1e293b; --muted: #64748b; --line: #e2e8f0; }
  * { box-sizing: border-box; }
  html { scroll-behavior: smooth; }
  @media (hover: hover) and (pointer: fine) { html { overscroll-behavior-y: none; } }
  body { margin: 0; font-family: 'Prompt', 'Noto Sans Thai', 'Thonburi', sans-serif; color: var(--ink); background: #f8fafc; line-height: 1.75; font-size: 16px; }
  .topbar { background: var(--navy); color: #fff; border-bottom: 3px solid var(--gold); position: sticky; top: 0; z-index: 10; }
  .topbar-inner { max-width: 920px; margin: 0 auto; padding: 14px 20px; display: flex; gap: 12px; align-items: center; justify-content: space-between; flex-wrap: wrap; }
  .topbar b { display: block; font-size: 1.05rem; }
  .topbar small { color: var(--gold); letter-spacing: .06em; text-transform: uppercase; font-size: .7rem; }
  .actions a { display: inline-block; margin-left: 8px; padding: 7px 14px; border-radius: 10px; font-size: .85rem; font-weight: 600; text-decoration: none; color: var(--gold); border: 1px solid rgba(212,175,55,.5); }
  .actions a:hover { background: rgba(255,255,255,.08); }
  main { max-width: 920px; margin: 24px auto 64px; padding: 8px 32px 32px; background: #fff; border: 1px solid var(--line); border-radius: 16px; box-shadow: 0 1px 3px rgba(15,23,42,.06); }
  h2, h3 { scroll-margin-top: 96px; }
  a { overflow-wrap: anywhere; }
  h1 { color: var(--navy); font-size: 2rem; line-height: 1.3; margin: 24px 0 8px; padding-bottom: 12px; border-bottom: 3px solid var(--gold); }
  h2 { color: var(--navy); font-size: 1.45rem; margin: 40px 0 12px; padding: 8px 14px; background: #f1f5f9; border-left: 5px solid var(--gold); border-radius: 0 10px 10px 0; break-after: avoid; }
  h3 { color: var(--navy2); font-size: 1.15rem; margin: 28px 0 8px; break-after: avoid; }
  p { margin: 10px 0; }
  a { color: #1d4ed8; }
  hr { border: 0; border-top: 1px solid var(--line); margin: 28px 0; }
  blockquote { margin: 16px 0; padding: 10px 16px; background: #fffbeb; border-left: 4px solid var(--gold); border-radius: 0 10px 10px 0; color: #78350f; }
  blockquote p { margin: 4px 0; }
  code { font-family: ui-monospace, Menlo, Consolas, monospace; font-size: .88em; background: #f1f5f9; padding: 1px 6px; border-radius: 6px; color: #0f172a; }
  table { width: 100%; border-collapse: collapse; margin: 14px 0; font-size: .92rem; break-inside: avoid; }
  th { background: var(--navy); color: #fff; text-align: left; font-weight: 600; }
  th, td { padding: 9px 12px; border: 1px solid var(--line); vertical-align: top; }
  tr:nth-child(even) td { background: #f8fafc; }
  ul, ol { padding-left: 1.5rem; }
  li { margin: 4px 0; }
  .toc-note { color: var(--muted); font-size: .85rem; }
  footer { text-align: center; color: var(--muted); font-size: .8rem; padding-bottom: 32px; }
  @media (max-width: 640px) { main { margin: 0; border-radius: 0; padding: 4px 16px 24px; border-left: 0; border-right: 0; } table { display: block; overflow-x: auto; } h1 { font-size: 1.6rem; } }
  @media print {
    body { background: #fff; font-size: 11.5pt; }
    .topbar, footer { display: none; }
    main { margin: 0; padding: 0; border: 0; box-shadow: none; max-width: none; border-radius: 0; }
    h2 { break-before: auto; }
    a { color: inherit; text-decoration: none; }
    table { break-inside: auto; }
    thead { display: table-header-group; }
    tr, blockquote { break-inside: avoid; }
    p:has(+ table), p:has(+ ul), p:has(+ ol) { break-after: avoid; }
    @page { size: A4; margin: 16mm 14mm; }
    th { -webkit-print-color-adjust: exact; print-color-adjust: exact; }
    h2, blockquote, tr:nth-child(even) td, code { -webkit-print-color-adjust: exact; print-color-adjust: exact; }
  }
</style>
</head>
<body>
<header class="topbar"><div class="topbar-inner">
  <div><b>สำนักงานจเรตำรวจประชารักษ์ซิตี้</b><small>Office of Inspector General · User manual</small></div>
  <div class="actions"><a href="/manual/OIG-user-manual.pdf" download>ดาวน์โหลด PDF</a><a href="/">กลับสู่ระบบ</a></div>
</div></header>
<main>
${body}
</main>
<footer>คู่มือการใช้งานระบบ OIG</footer>
</body>
</html>
`;
writeFileSync(resolve(outDir, 'index.html'), html);

// PDF: render the same page with Chrome's print engine.
const chrome = process.env.CHROME || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';
const pdf = resolve(outDir, 'OIG-user-manual.pdf');
const profile = mkdtempSync(resolve(tmpdir(), 'oig-manual-'));
try {
execFileSync(chrome, [
    `--user-data-dir=${profile}`, '--headless=new', '--disable-gpu', '--no-pdf-header-footer',
    '--virtual-time-budget=15000', `--print-to-pdf=${pdf}`, `file://${resolve(outDir, 'index.html')}`
], { stdio: 'inherit' });
} finally {
    rmSync(profile, { recursive: true, force: true });
}
console.log('wrote', outDir);
