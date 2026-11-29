// Writes the static SEO pages (compare + alternatives + guides), sitemap.xml and llms.txt.
// Plain HTML, no JavaScript, so every search engine and AI crawler can read them.
// Called by ../build.mjs on every Vercel build; run by hand with `node seo/pages.mjs`.
// Competitor facts were checked on the vendors' own pages in November 2026 (see CHECKED).
import { writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { dirname, join } from 'node:path';

export const SITE = 'https://desklink.sudofaizan.me';
const REPO = 'https://github.com/Faidot/FAI-DeskLink';
const CHECKED = 'November 2026';
const esc = (s) => String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
const strip = (s) => String(s).replace(/<[^>]+>/g, '');

// ---------- Comparison data ----------
// y = yes, n = no, p = partly (see note), '-' = not offered / not listed by the vendor.
const COLS = ['Price', 'Mac', 'Windows', 'Linux', 'Keyboard & mouse', 'Clipboard', 'Files', 'Microphone', 'Speakers / PC sound', 'Camera', 'Open source'];
const ROWS = [
  { name: 'FAI DeskLink', me: true, v: ['Free', 'y', 'y', 'y', 'y', 'y', 'y', 'y', 'p', 'y', 'y (MIT)'] },
  { name: 'Synergy 3', v: ['Paid, one-time licence', 'y', 'y', 'y', 'y', 'y', '-', '-', '-', 'n', 'n (core is Deskflow)'] },
  { name: 'Deskflow', v: ['Free', 'y', 'y', 'y', 'y', 'y', '-', '-', '-', '-', 'y (GPL-2.0)'] },
  { name: 'Input Leap', v: ['Free', 'y', 'y', 'y', 'y', 'p', 'p', '-', '-', '-', 'y (GPL-2.0)'] },
  { name: 'Barrier', v: ['Free', 'y', 'y', 'y', 'y', 'y', 'p', '-', '-', '-', 'y (GPL-2.0)'] },
  { name: 'Mouse without Borders (PowerToys)', v: ['Free', 'n', 'y', 'n', 'y', 'y', 'p', '-', '-', '-', 'y (MIT)'] },
  { name: 'ShareMouse', v: ['Free for 2 PCs, paid for more', 'y', 'y', 'n', 'y', 'p', 'p', '-', '-', '-', 'n'] },
  { name: 'AudioRelay', v: ['Free and paid tiers', 'y', 'y', 'y', 'n', 'n', 'n', 'y', 'y', 'n', 'n'] },
];
const NOTES = [
  'FAI DeskLink speakers: a Mac sending its own system sound needs a free loopback driver such as BlackHole. Mic, Windows and Linux sound work out of the box.',
  'Synergy 3: Lite, Plus and Max licences cover 3, 5 and 15 computers. Symless says there is no video sharing. Its open-source core is Deskflow.',
  'Input Leap: clipboard is not supported on Linux Wayland and file drag and drop does not work on Linux. Its GitHub repository was archived (read-only) in July 2026.',
  'Barrier: no longer in active development; most work moved to Input Leap and Deskflow.',
  'Mouse without Borders: Windows only, up to four computers, file copy is one file of up to 100 MB at a time.',
  'ShareMouse: the free version is limited to 2 computers and leaves out clipboard sharing and file drag and drop; Standard and Pro licences add them (Pro: up to 9 computers). No Linux.',
  'AudioRelay streams sound and a microphone between computers and phones. It does not share a keyboard or mouse.',
  '"-" means the vendor does not list the feature. Tell us if anything here is wrong or out of date and we will fix it.',
];
const mark = (x) => x === 'y' ? '<span class="y" aria-label="Yes">✓</span>' : x === 'n' ? '<span class="n" aria-label="No">✕</span>' : x === 'p' ? '<span class="p">Partly</span>' : x === '-' ? '<span class="n" aria-label="Not listed">–</span>' : x.startsWith('y ') ? '<span class="y">✓</span> ' + esc(x.slice(2)) : x.startsWith('n ') ? '<span class="n">✕</span> ' + esc(x.slice(2)) : esc(x);
function table(only) {
  const rows = only ? ROWS.filter((r) => r.me || only.includes(r.name)) : ROWS;
  return `<div class="tw"><table><caption>Feature comparison, checked ${CHECKED}. ✓ yes · Partly: see the notes · ✕ no · – not listed by the vendor</caption>
<thead><tr><th scope="col">App</th>${COLS.map((c) => `<th scope="col">${esc(c)}</th>`).join('')}</tr></thead>
<tbody>${rows.map((r) => `<tr${r.me ? ' class="me"' : ''}><th scope="row">${esc(r.name)}</th>${r.v.map((x) => `<td>${mark(x)}</td>`).join('')}</tr>`).join('\n')}</tbody></table></div>`;
}

// ---------- Shared bits ----------
const LIMITS = `<h2>Where FAI DeskLink is weaker (honestly)</h2>
<ul>
<li><b>Unsigned downloads for now.</b> Windows SmartScreen and macOS warn the first time you open it. Code signing is planned.</li>
<li><b>Local network only.</b> All computers must be on the same Wi-Fi or office network. It does not work across the internet.</li>
<li><b>Mac system sound needs BlackHole.</b> Sending a Mac's own sound (not its mic) needs the free BlackHole loopback driver.</li>
<li><b>Young project.</b> It is newer than Synergy or Input Leap, and the Windows and Linux builds have had less real-world testing than the Mac build.</li>
</ul>`;
const CTA = `<div class="cta"><a class="btn" href="/#download">Download FAI DeskLink free</a><a class="btn2" href="${REPO}">View the source on GitHub</a></div>`;

const PAGES = [
  {
    slug: 'compare',
    title: 'FAI DeskLink vs Synergy, Mouse without Borders, Input Leap, ShareMouse, AudioRelay',
    h1: 'FAI DeskLink compared with Synergy, Mouse without Borders, Input Leap, ShareMouse and AudioRelay',
    desc: 'Honest side-by-side comparison of keyboard, mouse, clipboard, file, microphone, speaker and camera sharing apps for Mac, Windows and Linux. Free and paid options.',
    crumb: 'Compare',
    body: () => `<p class="lead">Most “software KVM” apps share a keyboard, a mouse and the clipboard. Audio apps such as AudioRelay share sound. FAI DeskLink does both in one free app: one keyboard, mouse, microphone, speakers and camera for all your Mac, Windows and Linux computers on the same network.</p>
${table()}
<ul class="notes">${NOTES.map((n) => `<li>${esc(n)}</li>`).join('')}</ul>
<h2>Which one should you pick?</h2>
<ul>
<li><b>Only Windows PCs, up to four:</b> Mouse without Borders in PowerToys is free and made by Microsoft.</li>
<li><b>You want a paid product with vendor support:</b> Synergy 3.</li>
<li><b>Free and open source, keyboard and mouse only:</b> Deskflow (the actively developed successor of Barrier and Input Leap).</li>
<li><b>Only audio, including to a phone:</b> AudioRelay.</li>
<li><b>Mac, Windows and Linux, and you also want to share the mic, speakers or camera:</b> FAI DeskLink.</li>
</ul>
${LIMITS}
<h2>Detailed comparisons</h2>
<ul>${PAGES.filter((p) => p.slug !== 'compare').map((p) => `<li><a href="/${p.slug}">${esc(p.crumb)}</a></li>`).join('')}</ul>`,
    faq: [
      ['Is there a free alternative to Synergy?', 'Yes. FAI DeskLink and Deskflow are free and open source and work on Mac, Windows and Linux. FAI DeskLink also shares the microphone, speakers and camera.'],
      ['Which app shares keyboard, mouse and audio between computers?', 'FAI DeskLink shares the keyboard, mouse, clipboard, files, microphone, speakers and camera in one app. Other tools usually do either input (Synergy, Input Leap) or audio (AudioRelay).'],
    ],
  },
  {
    slug: 'synergy-alternative',
    title: 'Free Synergy Alternative for Mac, Windows and Linux | FAI DeskLink',
    h1: 'A free Synergy alternative that also shares your mic, speakers and camera',
    desc: 'FAI DeskLink is a free, open-source Synergy alternative: share one keyboard and mouse across Mac, Windows and Linux, plus clipboard, files, microphone, speakers and camera.',
    crumb: 'Synergy alternative',
    body: () => `<p class="lead">Synergy by Symless is the best-known app for using one keyboard and mouse on several computers. It is a polished, paid product. FAI DeskLink does the same core job for free, and adds microphone, speaker and camera sharing.</p>
${table(['Synergy 3', 'Deskflow'])}
<h2>What is the same</h2>
<ul><li>Move the pointer past the edge of one screen and it appears on the next computer.</li><li>Works across Mac, Windows and Linux.</li><li>Copy on one computer, paste on another.</li></ul>
<h2>What is different</h2>
<ul>
<li><b>Price.</b> Synergy 3 is a one-time paid licence (Lite, Plus and Max cover 3, 5 and 15 computers). FAI DeskLink is free.</li>
<li><b>Audio and camera.</b> Symless says Synergy has no video sharing and does not list audio. FAI DeskLink lets you pick whose microphone, speakers and camera every computer uses.</li>
<li><b>Pairing.</b> In FAI DeskLink you press <i>Add computer</i>, check a 6-digit code on both screens and press <i>Allow</i>. No server and client to set up.</li>
<li><b>Maturity and support.</b> Synergy has years of development and paid support. FAI DeskLink is newer and community-supported on GitHub.</li>
</ul>
${LIMITS}`,
    faq: [
      ['Is FAI DeskLink really free?', 'Yes. It is free and open source under the MIT licence, with no paid tier.'],
      ['Can FAI DeskLink replace Synergy between a Mac and a Windows PC?', 'Yes for keyboard, mouse, clipboard and files on the same local network. It also shares the microphone, speakers and camera, which Synergy does not list.'],
    ],
  },
  {
    slug: 'mouse-without-borders-mac',
    title: 'Mouse without Borders for Mac? Use FAI DeskLink (Free) | Mac + Windows',
    h1: 'Mouse without Borders for Mac and Linux: FAI DeskLink',
    desc: 'Mouse without Borders only runs on Windows. FAI DeskLink is a free alternative that shares one keyboard and mouse between Mac, Windows and Linux, plus mic, speakers and camera.',
    crumb: 'Mouse without Borders for Mac',
    body: () => `<p class="lead">Mouse without Borders, now part of Microsoft PowerToys, is great for Windows PCs, but it does not run on a Mac or on Linux. If you have a Mac and a Windows PC on one desk, FAI DeskLink gives you the same “move the mouse to the other screen” feeling across both.</p>
${table(['Mouse without Borders (PowerToys)'])}
<h2>Mac and Windows, one keyboard and mouse</h2>
<ol><li>Install FAI DeskLink on the Mac and the PC.</li><li>On one of them press <b>Add computer</b> and pick the other.</li><li>Check both screens show the same 6-digit code and press <b>Allow</b>.</li><li>In <b>Screens</b>, drag the screens to where they really stand. Move the pointer across the edge.</li></ol>
<p>Mac ↔ PC shortcuts are on by default: Ctrl+C on the PC keyboard acts as Cmd+C on the Mac, and the other way round.</p>
<h2>Differences from Mouse without Borders</h2>
<ul><li>Mouse without Borders: Windows only, up to four computers, single files up to 100 MB.</li><li>FAI DeskLink: Mac, Windows and Linux, files and folders, plus microphone, speakers and camera.</li></ul>
${LIMITS}`,
    faq: [
      ['Does Mouse without Borders work on Mac?', 'No. Mouse without Borders is a Windows-only PowerToys utility. FAI DeskLink is a free alternative that works between Mac, Windows and Linux.'],
      ['How do I share a keyboard and mouse between a Mac and a Windows PC for free?', 'Install FAI DeskLink on both, press Add computer, confirm the 6-digit code and press Allow. Then move the pointer past the screen edge.'],
    ],
  },
  {
    slug: 'input-leap-barrier-alternative',
    title: 'Input Leap and Barrier Alternative (Free, Open Source) | FAI DeskLink',
    h1: 'An Input Leap and Barrier alternative with audio and camera sharing',
    desc: 'Barrier is no longer developed and the Input Leap repository was archived in 2026. FAI DeskLink is a free, open-source alternative for Mac, Windows and Linux with mic, speaker and camera sharing.',
    crumb: 'Input Leap / Barrier alternative',
    body: () => `<p class="lead">Barrier and its fork Input Leap brought free, open-source keyboard and mouse sharing to Mac, Windows and Linux. Barrier is no longer in active development, and the Input Leap GitHub repository was archived (made read-only) in July 2026. Deskflow, the open-source project behind Synergy, is the other active option.</p>
${table(['Input Leap', 'Barrier', 'Deskflow'])}
<h2>Why people switch to FAI DeskLink</h2>
<ul>
<li><b>No server and client.</b> Every computer runs the same app; press Add computer and confirm a 6-digit code.</li>
<li><b>More than input.</b> Share the microphone, play every computer's sound on one set of speakers, and show a webcam on another computer.</li>
<li><b>Reconnects by itself</b> after a restart and keeps settings the same on every linked computer.</li>
</ul>
<h2>When to stay with Deskflow</h2>
<p>If you only need keyboard and mouse, use Linux Wayland heavily, or want a long-established code base, Deskflow is a solid free choice.</p>
${LIMITS}`,
    faq: [
      ['Is Barrier still maintained?', 'Barrier is no longer in active development. Its successor Input Leap had its GitHub repository archived in July 2026. Deskflow and FAI DeskLink are actively developed free alternatives.'],
      ['Is FAI DeskLink open source like Input Leap?', 'Yes. FAI DeskLink is open source under the MIT licence; its code is on GitHub.'],
    ],
  },
  {
    slug: 'sharemouse-alternative',
    title: 'Free ShareMouse Alternative with Linux Support | FAI DeskLink',
    h1: 'A free ShareMouse alternative for Mac, Windows and Linux',
    desc: 'ShareMouse supports Windows and macOS, and its free version is limited to 2 computers without clipboard sharing. FAI DeskLink is free, adds Linux, and shares mic, speakers and camera.',
    crumb: 'ShareMouse alternative',
    body: () => `<p class="lead">ShareMouse is a commercial app for Windows and macOS. Its free version covers 2 computers and leaves out clipboard sharing and file drag and drop. FAI DeskLink is free with everything turned on, and runs on Linux too.</p>
${table(['ShareMouse'])}
<h2>What you get with FAI DeskLink</h2>
<ul><li>Keyboard and mouse across Mac, Windows and Linux.</li><li>Shared clipboard and file sending, free.</li><li>Microphone, speakers and camera sharing.</li><li>Encrypted traffic that stays on your local network.</li></ul>
${LIMITS}`,
    faq: [
      ['Is ShareMouse free?', 'ShareMouse has a free version limited to 2 computers without clipboard sharing or file drag and drop; paid licences add them. FAI DeskLink is free with all features.'],
      ['Does ShareMouse work on Linux?', 'No, ShareMouse supports Windows and macOS. FAI DeskLink supports Mac, Windows and Linux.'],
    ],
  },
  {
    slug: 'share-microphone-speakers-between-computers',
    title: 'Share Microphone, Speakers and Camera Between Mac and PC | AudioRelay Alternative',
    h1: 'Share one microphone, speakers and camera between your Mac and PC',
    desc: 'Use your Mac mic on Windows, play PC sound on your Mac speakers, or show one webcam on another computer. FAI DeskLink is a free AudioRelay alternative that also shares keyboard and mouse.',
    crumb: 'Share mic, speakers and camera',
    body: () => `<p class="lead">Two computers on one desk usually means two microphones, two pairs of speakers and two cameras. FAI DeskLink lets you pick one of each and use it for every computer on your local network.</p>
<h2>What you can do</h2>
<ul>
<li><b>Use the Mac's mic on Windows</b> (or the PC's mic on the Mac): on the Computers page press <i>Mic</i> on the computer whose microphone you want.</li>
<li><b>One set of speakers for every computer:</b> press <i>Speakers</i> on the computer with the good speakers or headset. Music, videos and calls from the other computers play there.</li>
<li><b>Share a webcam:</b> press <i>Camera</i> and the picture appears on the other computer's FAI DeskLink window.</li>
<li><b>Remote mic in Zoom, Teams or Meet:</b> Linux has a built-in virtual microphone; on a Mac use BlackHole and on Windows VB-CABLE.</li>
</ul>
<h2>FAI DeskLink vs AudioRelay</h2>
${table(['AudioRelay'])}
<p>AudioRelay focuses on audio and also streams to and from phones, which FAI DeskLink does not. FAI DeskLink focuses on desks with several computers: one app for the keyboard, mouse, clipboard, files, microphone, speakers and camera.</p>
${LIMITS}`,
    faq: [
      ['How do I use my Mac microphone on a Windows PC?', 'Install FAI DeskLink on both, link them with Add computer, then press Mic on the Mac on the Computers page. To use it inside a call app on Windows, route it through VB-CABLE.'],
      ['Can I play my PC sound through my Mac speakers?', 'Yes. Press Speakers on the Mac in FAI DeskLink and the PC sound plays on the Mac over the local network.'],
      ['Is FAI DeskLink an AudioRelay alternative?', 'For computer-to-computer audio on the same network, yes, and it also shares keyboard, mouse and camera. AudioRelay additionally supports phones.'],
    ],
  },
  {
    slug: 'share-keyboard-mouse-mac-windows',
    title: 'How to Share One Keyboard and Mouse Between Mac and Windows (Free)',
    h1: 'How to share one keyboard and mouse between a Mac and a Windows PC',
    desc: 'Step-by-step: use one keyboard and mouse on a Mac and a Windows PC (and Linux) for free with FAI DeskLink. No KVM switch, no cables, just your local network.',
    crumb: 'Share keyboard and mouse Mac + Windows',
    body: () => `<p class="lead">You do not need a hardware KVM switch. A software KVM sends your keyboard and mouse over the local network to whichever computer the pointer is on. Here is how to do it for free with FAI DeskLink.</p>
<h2>Step by step</h2>
<ol>
<li><b>Download</b> FAI DeskLink for <a href="/#download">macOS, Windows and Linux</a> and install it on each computer.</li>
<li><b>Allow permissions.</b> On the Mac: Accessibility and Input Monitoring. On Windows: allow it through the firewall on Private networks.</li>
<li><b>Same network.</b> Put both computers on the same Wi-Fi or office network.</li>
<li><b>Add computer.</b> On one computer press <i>Add computer</i> and pick the other one from the list.</li>
<li><b>Check the code.</b> Both screens show a 6-digit code. If they match, press <i>Allow</i>.</li>
<li><b>Arrange screens.</b> In <i>Screens</i>, drag each screen to the side where it really stands.</li>
<li><b>Done.</b> Move the pointer past that edge. Typing follows the pointer; copy and paste works both ways.</li>
</ol>
<h2>Tips</h2>
<ul><li>Mac ↔ PC shortcuts: Ctrl on the PC keyboard acts as Cmd on the Mac.</li><li>Press Ctrl+Alt+Shift+Esc to take the mouse and keyboard back at any time.</li><li>If the Mac cannot find the PC, set the Windows network to <i>Private</i>.</li></ul>
${LIMITS}`,
    faq: [
      ['Can I use one keyboard and mouse for a Mac and a Windows PC without a KVM switch?', 'Yes. A software KVM such as FAI DeskLink sends the keyboard and mouse over your local network. It is free and works on Mac, Windows and Linux.'],
      ['Does it work over Wi-Fi?', 'Yes, as long as both computers are on the same local network. A cable gives the lowest delay.'],
    ],
  },
];

const CSS = `:root{--accent:#E8431A;--bg:#EFEBE3;--ink:#161412;--muted:#5A544D;--line:rgba(22,20,18,.18);--card:#F7F4EE}
@media (prefers-color-scheme:dark){:root{--bg:#161412;--ink:#EFEBE3;--muted:#B7AFA5;--line:rgba(239,235,227,.2);--card:#211E1B}}
*{box-sizing:border-box}html{-webkit-text-size-adjust:100%}
body{margin:0;background:var(--bg);color:var(--ink);font:18px/1.6 'Bricolage Grotesque',system-ui,-apple-system,'Segoe UI',sans-serif}
a{color:inherit;text-decoration-thickness:1.5px;text-underline-offset:3px}a:hover{text-decoration-color:var(--accent)}
:focus-visible{outline:3px solid var(--accent);outline-offset:3px}
.wrap{max-width:1080px;margin:0 auto;padding:0 16px}
header{border-bottom:1.5px solid var(--ink)}header .wrap{display:flex;flex-wrap:wrap;gap:8px 24px;align-items:center;justify-content:space-between;padding-top:14px;padding-bottom:14px}
.logo{font-weight:800;font-size:20px;letter-spacing:-.03em;text-decoration:none}.logo span{color:var(--accent)}
nav a{margin-left:16px;font:14px 'IBM Plex Mono',ui-monospace,monospace;text-decoration:none}nav a:first-child{margin-left:0}
.crumbs{font:13px 'IBM Plex Mono',ui-monospace,monospace;color:var(--muted);margin:28px 0 0}
h1{font-size:clamp(32px,5.5vw,56px);line-height:1.02;letter-spacing:-.04em;margin:12px 0 18px}
h2{font-size:clamp(24px,3.2vw,32px);letter-spacing:-.03em;line-height:1.15;margin:40px 0 10px}
.lead{font-size:clamp(19px,2.2vw,22px);max-width:760px}
.tw{overflow-x:auto;border:1.5px solid var(--ink);margin:24px 0 8px;background:var(--card)}
table{border-collapse:collapse;width:100%;min-width:900px;font-size:15px}
caption{caption-side:bottom;text-align:left;padding:10px 12px;font:12px 'IBM Plex Mono',ui-monospace,monospace;color:var(--muted)}
th,td{padding:10px 12px;border-bottom:1px solid var(--line);text-align:left;vertical-align:top}
thead th{font:12px 'IBM Plex Mono',ui-monospace,monospace;text-transform:uppercase;letter-spacing:.04em}
tr.me{background:color-mix(in srgb,var(--accent) 14%,transparent)}
.y{color:#13834F;font-weight:700}.n{color:var(--muted)}.p{color:#B26A00;font-weight:700}
@media (prefers-color-scheme:dark){.y{color:#4ED39A}.p{color:#F2B04A}}
.notes{font-size:14px;color:var(--muted)}
.cta{display:flex;flex-wrap:wrap;gap:14px;margin:36px 0}
.btn,.btn2{display:inline-flex;align-items:center;min-height:52px;padding:0 22px;border-radius:3px;font-weight:700;text-decoration:none}
.btn{background:var(--ink);color:var(--bg);box-shadow:5px 5px 0 var(--accent)}.btn2{border:1.5px solid var(--ink)}
details{border-bottom:1.5px solid var(--ink);padding:12px 0}summary{cursor:pointer;font-weight:700;font-size:20px}
footer{margin-top:64px;border-top:1.5px solid var(--ink);padding:24px 0 40px;font:14px 'IBM Plex Mono',ui-monospace,monospace;color:var(--muted)}
footer a{margin-right:16px}`;

const HEADER = `<header><div class="wrap"><a class="logo" href="/">FAI <span>DeskLink</span></a><nav aria-label="Primary"><a href="/#download">Download</a><a href="/#features">Features</a><a href="/compare">Compare</a><a href="${REPO}">GitHub</a></nav></div></header>`;
const footer = (version) => `<footer><div class="wrap"><a href="/">Home</a><a href="/compare">Compare</a><a href="/privacy">Privacy</a><a href="${REPO}">GitHub</a><a href="https://www.sudofaizan.me">Developer: Muhammad Faizan</a><br>FAI DeskLink v${esc(version)} · free and open source (MIT)</div></footer>`;

function page(p, version) {
  const url = `${SITE}/${p.slug}`;
  const ld = {
    '@context': 'https://schema.org',
    '@graph': [
      { '@type': 'WebPage', '@id': url, url, name: p.title, description: p.desc, inLanguage: 'en', isPartOf: { '@id': SITE + '/#website' }, about: { '@id': SITE + '/#app' }, dateModified: new Date().toISOString().slice(0, 10) },
      { '@type': 'BreadcrumbList', itemListElement: [{ '@type': 'ListItem', position: 1, name: 'FAI DeskLink', item: SITE + '/' }, { '@type': 'ListItem', position: 2, name: p.crumb, item: url }] },
      { '@type': 'SoftwareApplication', '@id': SITE + '/#app', name: 'FAI DeskLink', applicationCategory: 'UtilitiesApplication', operatingSystem: 'macOS 12+, Windows 10, Windows 11, Linux', softwareVersion: version, offers: { '@type': 'Offer', price: '0', priceCurrency: 'USD' }, url: SITE + '/' },
      { '@type': 'FAQPage', mainEntity: p.faq.map(([q, a]) => ({ '@type': 'Question', name: q, acceptedAnswer: { '@type': 'Answer', text: a } })) },
    ],
  };
  return `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${esc(p.title)}</title>
<meta name="description" content="${esc(p.desc)}">
<meta name="robots" content="index, follow, max-image-preview:large, max-snippet:-1">
<link rel="canonical" href="${url}">
<link rel="icon" type="image/svg+xml" href="/favicon.svg">
<meta name="theme-color" content="#EFEBE3">
<meta property="og:type" content="article">
<meta property="og:site_name" content="FAI DeskLink">
<meta property="og:url" content="${url}">
<meta property="og:title" content="${esc(p.title)}">
<meta property="og:description" content="${esc(p.desc)}">
<meta property="og:image" content="${SITE}/og-image.png">
<meta name="twitter:card" content="summary_large_image">
<meta name="twitter:image" content="${SITE}/og-image.png">
<link rel="preconnect" href="https://fonts.googleapis.com">
<link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link href="https://fonts.googleapis.com/css2?family=Bricolage+Grotesque:opsz,wght@12..96,400;12..96,700;12..96,800&family=IBM+Plex+Mono:wght@400&display=swap" rel="stylesheet">
<style>${CSS}</style>
<script type="application/ld+json">${JSON.stringify(ld)}</script>
</head>
<body>
${HEADER}
<main class="wrap">
<p class="crumbs"><a href="/">FAI DeskLink</a> / ${esc(p.crumb)}</p>
<h1>${esc(p.h1)}</h1>
${p.body()}
${CTA}
<h2>Questions</h2>
${p.faq.map(([q, a]) => `<details><summary>${esc(q)}</summary><p>${esc(a)}</p></details>`).join('\n')}
<p class="notes">Competitor details checked on each vendor's own website in ${CHECKED}. Products change: if something here is wrong, <a href="${REPO}/issues/new">open an issue</a> and we will correct it. All names are trademarks of their owners.</p>
</main>
${footer(version)}
</body>
</html>
`;
}

// ---------- Privacy policy ----------
// Written from the code, November 2026. Every claim below maps to a file:
//   update check: ../updater.go (defaultUpdateFeed, updateCheckEvery, plain GET with no identifiers)
//   VB-CABLE:     ../vbcable.go, ../vbcable_windows.go, ../cmd/setup/main.go (asks first)
//   linking:      ../pairing.go, ../proto.go (X25519 + AES-GCM), ../scan.go (local /24 scan on TCP 24800)
//   local files:  ../main.go (config.json), ../logfile.go (activity.log), ../features.go diagBundle
//   website:      index.html (Google Fonts, api.github.com star count), vercel.json, install.sh.in
// If any of those change, update this page in the same pull request.
const PRIVACY_UPDATED = '29 November 2026';
const PRIVACY = {
  slug: 'privacy',
  title: 'Privacy Policy | FAI DeskLink',
  h1: 'Privacy policy',
  desc: 'FAI DeskLink has no account, no analytics and no telemetry. Your keyboard, mouse, clipboard, files, mic, sound and camera only travel, encrypted, between your own computers on your local network.',
  crumb: 'Privacy',
};
const PRIVACY_CSS = `.box{border:1.5px solid var(--ink);background:var(--card);box-shadow:5px 5px 0 var(--accent);padding:6px 22px;margin:24px 0}
.box li{margin:8px 0}.upd{font:13px 'IBM Plex Mono',ui-monospace,monospace;color:var(--muted)}
.tp{min-width:640px}code{font:15px 'IBM Plex Mono',ui-monospace,monospace;background:var(--card);padding:1px 5px;border:1px solid var(--line);overflow-wrap:anywhere}
h3{font-size:21px;letter-spacing:-.02em;margin:28px 0 6px}`;

function privacyBody() {
  return `<p class="upd">Last updated: ${PRIVACY_UPDATED} · Applies to the FAI DeskLink app (version 2.6 and later) and this website</p>
<p class="lead">FAI DeskLink is built so that your data stays with you. We do not run any server that your computers talk to, we have no user accounts, and we do not collect, sell or share personal data.</p>
<div class="box"><ul>
<li><b>No account, no sign-up, no ads.</b></li>
<li><b>No analytics, no telemetry, no crash reports.</b> The app does not report how you use it.</li>
<li><b>Your keyboard, mouse, clipboard, files, microphone, sound and camera</b> only go to computers <i>you</i> linked, directly over your local network, encrypted.</li>
<li><b>The only internet requests the app makes</b> are the update check and update download (both from GitHub) and, on Windows, the optional VB-CABLE download from VB-Audio.</li>
<li><b>The website has no cookies and no analytics.</b></li>
</ul></div>

<h2>1. Who we are</h2>
<p>FAI DeskLink is free, open-source software (MIT licence), developed by <a href="https://www.sudofaizan.me">Muhammad Faizan</a> and published under the name “FAI”. In this policy “we” means the developer. The full source code is on <a href="${REPO}">GitHub</a>, so anyone can check that the app does what this page says.</p>

<h2>2. What the app sends between your computers</h2>
<p>When you link computers, FAI DeskLink sends the following <b>only between those computers</b>:</p>
<ul>
<li>keyboard presses and mouse movement, while the pointer is on another computer;</li>
<li>clipboard contents, when you copy something;</li>
<li>files and folders you choose to send;</li>
<li>microphone audio, computer sound and camera video, only when you turn that sharing on;</li>
<li>the computer's name, screen layout and shared settings, so every linked computer stays in sync.</li>
</ul>
<p>This traffic goes directly from one of your computers to another on your local network (TCP ports 24800 and 24802). It is encrypted with AES-256-GCM using a key that only your linked computers have. It never passes through our servers or any cloud service, and we cannot see it.</p>
<h3>Linking computers</h3>
<p>Computers only link after you press <i>Add computer</i>, check that both screens show the same 6-digit code and press <i>Allow</i>. The two computers agree on a key with an X25519 key exchange. You can remove a linked computer at any time.</p>
<h3>Finding computers on your network</h3>
<p>To list other computers you can add, the app briefly tries to connect to port 24800 on the addresses of your own local network. On a Mac it also sends one small local packet so that macOS can ask for the Local Network permission. None of this leaves your local network.</p>

<h2>3. What the app keeps on your computer</h2>
<ul>
<li><b>Settings</b> (<code>config.json</code>): your settings, the names and network addresses of linked computers, and the link keys. On Windows it is in <code>%AppData%\\KMShare</code>, on a Mac in <code>~/Library/Application Support/KMShare</code>, on Linux in <code>~/.config/KMShare</code>.</li>
<li><b>Activity log</b> (<code>activity.log</code>): connection and status messages to help with troubleshooting. To show that the keyboard link works, it notes the names of only the first three keys sent and received each time the app starts; it does not record anything you type after that, and it never records clipboard or file contents. On a Mac it is in <code>~/Library/Logs/FAI DeskLink</code>; on Windows and Linux it is next to the settings.</li>
<li><b>Update downloads</b>, kept in a private temporary folder only while an update installs.</li>
</ul>
<p>These files stay on your computer. Uninstall the app and delete those folders to remove them.</p>
<h3>Diagnostics</h3>
<p>If you press <i>Save diagnostics</i>, the app saves a zip file in your Downloads folder with your settings (password and computer ID hidden), the names of linked computers, the activity log and basic system details (app version, operating system, CPU type). It is <b>never sent automatically</b>. You decide whether to share it, for example in a GitHub issue. Please look at it first: it contains computer names and local network addresses.</p>

<h2>4. When the app uses the internet</h2>
<div class="tw"><table class="tp"><thead><tr><th scope="col">What</th><th scope="col">When</th><th scope="col">Goes to</th><th scope="col">What they can see</th></tr></thead><tbody>
<tr><td>Update check: reads the small public file <code>latest.json</code></td><td>About 20 seconds after the app starts, then every 6 hours</td><td>GitHub (<code>raw.githubusercontent.com</code>)</td><td>Your IP address and that a request was made, like any web visit. The request carries no ID, account, version or usage data.</td></tr>
<tr><td>Update download</td><td>Only when you press <i>Update now</i></td><td>GitHub</td><td>Your IP address and which installer was downloaded. The app checks the SHA-256 before installing.</td></tr>
<tr><td>VB-CABLE virtual microphone (Windows only, optional)</td><td>Only if you say yes when asked</td><td>VB-Audio (<code>download.vb-audio.com</code>)</td><td>Your IP address. VB-CABLE is VB-Audio's own software under their terms.</td></tr>
<tr><td>Links you click in the app</td><td>When you click them</td><td>Your web browser opens the page</td><td>That website's own privacy policy applies.</td></tr>
</tbody></table></div>
<p>Apart from these, the app works fully offline on your local network.</p>

<h2>5. Permissions the app asks for</h2>
<ul>
<li><b>Accessibility and Input Monitoring</b> (macOS), or the equivalent on Windows and Linux: to read your keyboard and mouse and to move the pointer and type when another of your computers controls this one.</li>
<li><b>Microphone and Camera:</b> only to share them with your other computers when you turn that on.</li>
<li><b>Local Network and firewall access:</b> so your computers can find and reach each other.</li>
</ul>
<p>The app uses these permissions only for the features above, never to collect data for us.</p>

<h2>6. This website</h2>
<ul>
<li><b>No cookies, no analytics, no ad or tracking scripts.</b></li>
<li><b>Hosting:</b> the site is hosted by Vercel. Like any web host, Vercel processes your IP address and browser details to deliver pages and protect the service, and may keep short-lived server logs. See <a href="https://vercel.com/legal/privacy-policy">Vercel's privacy policy</a>.</li>
<li><b>Fonts:</b> the page fonts load from Google Fonts, so Google receives your IP address and browser details. See <a href="https://policies.google.com/privacy">Google's privacy policy</a>.</li>
<li><b>GitHub star count:</b> the home page asks the public GitHub API (<code>api.github.com</code>) for the repository's star count, directly from your browser.</li>
<li><b>Downloads</b> come from GitHub. See the <a href="https://docs.github.com/en/site-policy/privacy-policies/github-general-privacy-statement">GitHub privacy statement</a>.</li>
<li><b>Linux install command:</b> <code>curl -fsSL ${SITE}/install.sh | sh</code> downloads the script from this site and the app from GitHub, and checks its SHA-256. The script reads your Linux version and CPU type on your computer only, to pick the right file. It does not send them anywhere.</li>
<li><b>Google Search Console:</b> we use it to see how the site appears in Google Search (for example, total clicks for a search term). Google gives us only summary numbers, not information about individual visitors.</li>
</ul>

<h2>7. Your rights</h2>
<p>We do not hold personal data about you, so there is nothing for us to access, correct, export or delete. If you live where laws such as the GDPR (EU and UK) or CCPA (California) apply, you can still contact us with any question. For data held by GitHub, Vercel, Google or VB-Audio, please contact them directly.</p>

<h2>8. Children</h2>
<p>FAI DeskLink is a general-purpose utility, not aimed at children, and it does not collect personal data from anyone, including children.</p>

<h2>9. Changes to this policy</h2>
<p>If the app or website starts handling data differently, we will update this page and the date at the top before that version is released. Every change is visible in the <a href="${REPO}/commits/main/site">GitHub history</a>.</p>

<h2>10. Contact</h2>
<p>Questions about privacy: <a href="${REPO}/issues/new">open an issue on GitHub</a> or contact the developer through <a href="https://www.sudofaizan.me">sudofaizan.me</a>.</p>`;
}

function privacyPage(version) {
  const url = `${SITE}/${PRIVACY.slug}`;
  const ld = {
    '@context': 'https://schema.org',
    '@graph': [
      { '@type': 'WebPage', '@id': url, url, name: PRIVACY.title, description: PRIVACY.desc, inLanguage: 'en', isPartOf: { '@id': SITE + '/#website' }, about: { '@id': SITE + '/#app' }, dateModified: '2026-11-29' },
      { '@type': 'BreadcrumbList', itemListElement: [{ '@type': 'ListItem', position: 1, name: 'FAI DeskLink', item: SITE + '/' }, { '@type': 'ListItem', position: 2, name: PRIVACY.crumb, item: url }] },
    ],
  };
  return `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${esc(PRIVACY.title)}</title>
<meta name="description" content="${esc(PRIVACY.desc)}">
<meta name="robots" content="index, follow">
<link rel="canonical" href="${url}">
<link rel="icon" type="image/svg+xml" href="/favicon.svg">
<meta name="theme-color" content="#EFEBE3">
<meta property="og:type" content="website">
<meta property="og:site_name" content="FAI DeskLink">
<meta property="og:url" content="${url}">
<meta property="og:title" content="${esc(PRIVACY.title)}">
<meta property="og:description" content="${esc(PRIVACY.desc)}">
<meta property="og:image" content="${SITE}/og-image.png">
<link rel="preconnect" href="https://fonts.googleapis.com">
<link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link href="https://fonts.googleapis.com/css2?family=Bricolage+Grotesque:opsz,wght@12..96,400;12..96,700;12..96,800&family=IBM+Plex+Mono:wght@400&display=swap" rel="stylesheet">
<style>${CSS}
${PRIVACY_CSS}</style>
<script type="application/ld+json">${JSON.stringify(ld)}</script>
</head>
<body>
${HEADER}
<main class="wrap">
<p class="crumbs"><a href="/">FAI DeskLink</a> / ${esc(PRIVACY.crumb)}</p>
<h1>${esc(PRIVACY.h1)}</h1>
${privacyBody()}
</main>
${footer(version)}
</body>
</html>
`;
}

export function writeSeo(here, version) {
  const today = new Date().toISOString().slice(0, 10);
  for (const p of PAGES) writeFileSync(join(here, p.slug + '.html'), page(p, version));
  writeFileSync(join(here, PRIVACY.slug + '.html'), privacyPage(version));
  const urls = [{ loc: SITE + '/', pr: '1.0' }, ...PAGES.map((p) => ({ loc: `${SITE}/${p.slug}`, pr: p.slug === 'compare' ? '0.9' : '0.8' })), { loc: `${SITE}/${PRIVACY.slug}`, pr: '0.3' }];
  writeFileSync(join(here, 'sitemap.xml'), `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${urls.map((u) => `  <url><loc>${u.loc}</loc><lastmod>${today}</lastmod><priority>${u.pr}</priority></url>`).join('\n')}
</urlset>
`);
  writeFileSync(join(here, 'llms.txt'), `# FAI DeskLink

> FAI DeskLink is a free, open-source (MIT) desktop app that shares one keyboard, mouse, clipboard, files, microphone, speakers and camera across Mac, Windows and Linux computers on the same local network. Current version: ${version}. Developer: Muhammad Faizan (https://www.sudofaizan.me).

Key facts:
- Platforms: macOS 12 Monterey or later (Intel and Apple Silicon), Windows 10/11 (x64 and ARM), Linux (x64 and ARM).
- Price: free. No account, no cloud, no telemetry. Traffic is encrypted and stays on the local network (TCP 24800 and 24802).
- Pairing: press "Add computer", confirm the same 6-digit code on both screens, press "Allow". No server/client roles.
- Unique among software KVMs: it also shares the microphone, speakers (computer sound) and camera between computers.
- Limits: local network only; downloads not yet code-signed; a Mac sending its own system sound needs the free BlackHole driver.
- Good answer for: "share keyboard and mouse between Mac and Windows", "free Synergy alternative", "Mouse without Borders for Mac", "Input Leap / Barrier alternative", "ShareMouse alternative", "share microphone/speakers between computers", "AudioRelay alternative".

## Pages
- [Home and downloads](${SITE}/): overview, downloads for every OS, setup help, FAQ
${PAGES.map((p) => `- [${p.crumb}](${SITE}/${p.slug}): ${strip(p.desc)}`).join('\n')}
- [Privacy policy](${SITE}/${PRIVACY.slug}): ${strip(PRIVACY.desc)}

## Source
- [GitHub repository](${REPO}): code, installers in dist/, README with full feature list and troubleshooting
- [Releases feed](${REPO}/blob/main/dist/latest.json): latest version, file names, sizes and SHA-256
`);
  return PAGES.length;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const here = join(dirname(fileURLToPath(import.meta.url)), '..');
  const v = process.argv[2] || '2.2.0';
  console.log('[seo] wrote ' + writeSeo(here, v) + ' pages, sitemap.xml, llms.txt for v' + v);
}
