# Getting FAI DeskLink found (SEO, AI search and backlinks)

Honest note first: nobody can guarantee a #1 Google ranking. What moves rankings is (1) a page that answers the search better than the others, (2) trusted sites linking to it, and (3) time. The website and README already cover (1). This file is the plan for (2) and (3). Do the steps in order.

---

## Step 1. GitHub repo “About” box (2 minutes, do this first)

On https://github.com/Faidot/FAI-DeskLink click the ⚙️ next to **About** and paste:

**Description** (GitHub search and Google both read it):

```
Free, open-source software KVM: share one keyboard, mouse, microphone, speakers and camera between Mac, Windows and Linux over your local network. A Synergy / Mouse without Borders / Input Leap alternative.
```

**Website:** `https://desklink.sudofaizan.me`

**Topics** (GitHub allows 20; paste one by one):

```
kvm software-kvm keyboard-sharing mouse-sharing synergy-alternative barrier input-leap deskflow mouse-without-borders cross-platform macos windows linux audio-streaming microphone clipboard-sharing file-sharing webcam golang open-source
```

Also tick **Releases** and **Packages** off if unused, and upload `site/og-image.png` under Settings → General → **Social preview**, so links to the repo show the nice card.

## Step 2. Make a GitHub Release (big for SEO and AI)

Search engines and package managers look for Releases, not files in `dist/`. Create a tag `v2.2.0` and a Release named **FAI DeskLink 2.2.0** with the installers attached and the “New in 2.2.0” text as notes. Repeat for every version.

## Step 3. Google Search Console (10 minutes)

1. Open https://search.google.com/search-console and click **Add property**.
2. Choose **Domain** and type `sudofaizan.me` (covers the portfolio and DeskLink).
3. Google shows a **TXT record**. Add it in the Vercel account that owns `sudofaizan.me`: Vercel → Domains → sudofaizan.me → DNS Records → Add → Type `TXT`, Name `@`, Value = Google's text.
4. Back in Search Console press **Verify** (can take a few minutes).
5. Left menu → **Sitemaps** → submit `https://desklink.sudofaizan.me/sitemap.xml`.
6. **URL inspection** → paste `https://desklink.sudofaizan.me/` and `/compare` → **Request indexing**.

## Step 4. Bing Webmaster Tools (5 minutes; also feeds ChatGPT search, Copilot and DuckDuckGo)

1. Open https://www.bing.com/webmasters and sign in.
2. Choose **Import from Google Search Console** (fastest), or add the site and verify with a DNS record like above.
3. Submit the same sitemap.
4. Turn on **IndexNow** if offered: new pages get picked up within hours.

## Step 5. Listings that give real, legitimate backlinks

Do one or two a day. Use the same short description everywhere. Never buy links or use link farms: Google penalises them.

| # | Where | What to do | Notes |
|---|---|---|---|
| 1 | Your portfolio, sudofaizan.me | Add a “FAI DeskLink” project card linking to the website and repo | Easiest strong link. Tell Claude to do it when you're ready (it asks first). |
| 2 | **AlternativeTo** (alternativeto.net) | Add the app, then mark it as an alternative to Synergy, Mouse without Borders, Barrier, Input Leap, ShareMouse, AudioRelay | High-traffic for exactly our keywords. Free account. |
| 3 | **Product Hunt** | Launch on a Tuesday–Thursday, 12:01 AM Pacific. Title: “FAI DeskLink: one keyboard, mouse, mic and speakers for every computer”. Add 3–4 screenshots and a 30-second GIF. | Reply to every comment on launch day. |
| 4 | **Hacker News** “Show HN” | `Show HN: FAI DeskLink – free, open-source KVM that also shares mic, speakers and camera`. Link the GitHub repo. First comment: why you built it, how it works (Go, AES-GCM, X25519 pairing), known limits. | Post on a weekday morning US time. Be honest about limits; HN rewards that. |
| 5 | **Reddit** | r/macapps, r/opensource, r/software, r/homelab, r/sysadmin (on “Self-promotion” days / threads only). Write it as “I built…”, show a GIF, answer questions. | Read each subreddit's rules first. One post per subreddit. |
| 6 | **awesome-lists** (GitHub PRs) | Add a one-line entry to: awesome-macOS (open-source apps), awesome-mac, awesome-linux-software, awesome-selfhosted is NOT a fit (not a server), awesome-go (Applications section, needs tests + license + go report). | Each list has rules in CONTRIBUTING.md. Needs the LICENSE file. |
| 7 | **Homebrew cask** | PR to `Homebrew/homebrew-cask` with `fai-desklink.rb`. Needs a versioned download URL (GitHub Release) and, from 2026, a signed + notarized app. | Do after code signing. Huge trust signal. |
| 8 | **winget** | PR to `microsoft/winget-pkgs` with a manifest (`wingetcreate new <release-url>`). | Needs the GitHub Release URL. |
| 9 | **Flathub / AUR** | AUR: a `fai-desklink-bin` PKGBUILD (easy). Flathub: more work (sandbox permissions for input devices). | AUR first. |
| 10 | **dev.to / Hashnode / Medium** | Article: “How I built a free KVM in Go that also shares the mic and webcam”. Link the site once, the repo once. | Also cross-post to LinkedIn. |
| 11 | **SourceForge / Softpedia / MacUpdate / Uptodown** | Free listings; some mirror GitHub releases automatically. | Lower value but real links. |
| 12 | **YouTube** | 60–90 s demo: pointer crossing Mac → PC, then the mic and speaker switch. | Videos rank for “share keyboard and mouse between Mac and Windows”. |

## Step 6. AI assistants (ChatGPT, Claude, Perplexity, Gemini)

Already done in the code: `robots.txt` allows AI crawlers, `llms.txt` gives them a clean summary, every page has JSON-LD and plain HTML. What helps most from here:

1. Bing indexing (Step 4): ChatGPT search and Copilot use Bing.
2. Being mentioned on the sites AIs read a lot: GitHub, Reddit, Hacker News, AlternativeTo, Wikipedia-style lists (Step 5).
3. A GitHub Release and a few stars: AIs prefer projects that look alive.

## Step 7. Check progress (monthly)

- Search Console → **Performance**: queries, clicks, position. Expect the first movement after 2–6 weeks.
- Search the target phrases in a private window: “share keyboard and mouse between mac and windows”, “synergy alternative free”, “mouse without borders mac”, “share microphone between computers”.
- Add new comparison or guide pages for queries that show impressions but low clicks.

## Keyword list (what the pages target)

share keyboard and mouse between Mac and Windows · one keyboard and mouse for two computers · software KVM · free KVM switch software · Synergy alternative · Deskflow alternative · Mouse without Borders for Mac · Input Leap alternative · Barrier alternative · ShareMouse alternative · share microphone between computers · use Mac mic on Windows · stream PC audio to another computer · share speakers between Mac and PC · AudioRelay alternative · share webcam between computers · Universal Control for Windows · Logitech Flow alternative
