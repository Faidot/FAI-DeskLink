# FAI DeskLink website

Static landing page for FAI DeskLink, deployed on Vercel (project root directory: `site`).

- `index.html` – the page (exported from Claude Design; rendered in the browser by `support.js`)
- `vendor/` – React 18.3.1, ReactDOM 18.3.1 and Babel standalone 7.29.0, served locally instead of a CDN
- `icons/` – the Lucide icons the page uses (lucide-static 0.460.0)
- Download buttons point straight at the installers in `dist/` on `main`, so a new release only needs the version text and sizes updated in `index.html`.

Preview locally: `cd site && python3 -m http.server 8080`, then open http://localhost:8080
