# FAI DeskLink website

Static landing page for FAI DeskLink, deployed on Vercel (project `fai-desklink`, Root Directory `site`).
Every push to `main` redeploys production. Every other branch or PR gets a preview URL.

## Updates itself on every app release
On each Vercel build, `build.mjs` writes `release.js` (version and installer names and sizes):
1. from `dist/latest.json`, which `build.sh` writes with every app build, or
2. if that file is missing, from `appVersion` in `features.go` and the file sizes in `dist/`.

The download buttons point at `https://github.com/Faidot/FAI-DeskLink/raw/main/dist/<file>`.
So committing a new build to `main` updates the version, the sizes and the links with no edit here.
The committed `release.js` is only the fallback for local preview.

## Files
- `index.html`: the page (Claude Design export, rendered in the browser by `support.js`)
- `vendor/`: React 18.3.1, ReactDOM 18.3.1, Babel standalone 7.29.0, served locally instead of unpkg (same files, so the SRI hashes match)
- `icons/`: the Lucide icons used (lucide-static 0.460.0)
- `vercel.json`: build command, security headers, caching

Preview locally: `cd site && node build.mjs && python3 -m http.server 8080`, then open http://localhost:8080
