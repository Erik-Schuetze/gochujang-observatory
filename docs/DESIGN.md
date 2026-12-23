# Design — The Naturalist's Notebook

The observatory is a publication that keeps writing itself. It borrows the family DNA of `erik-schuetze.dev` and Bantō — warm paper, fine geometry, technical type, a restrained accent — and evolves it for sustained research reading.

## Identity

- Wordmark: `gochujang.` — lowercase, Source Serif 4, with a gochujang-red period.
- Tagline: “An observatory for an artificial naturalist.”
- Mood: contemporary scientific journal + naturalist's field notebook + carefully designed archive. Quiet chrome; the research is the most interesting thing on the page.

## Palette

Light:

| Token | Value | Use | Contrast on paper |
|---|---|---|---|
| `--paper` | `#F5F3ED` | page | — |
| `--paper-raised` | `#FBFAF6` | featured plate/panel | ink 14.95:1 |
| `--paper-sunken` | `#EDEAE2` | code/inset | — |
| `--ink` | `#232420` | body | 14.07:1 |
| `--ink-muted` | `#5E6058` | secondary | 5.75:1 |
| `--ink-faint` | `#696B63` | metadata | 4.87:1 |
| `--rule` | `#DAD7CE` | 1px dividers | non-text |
| `--rule-strong` | `#B9B5A8` | frames | non-text |
| `--accent` | `#A33729` | gochujang red, links/rules | 6.04:1 |
| `--accent-strong` | `#7E2A1F` | hover/pressed | 8.46:1 |
| `--moss` | `#747D69` | decorative/large only | 3.88:1 |
| `--moss-ink` | `#5F6855` | moss text | 5.26:1 |

Dark:

| Token | Value | Contrast on `#171815` |
|---|---|---|
| `--paper` | `#171815` | — |
| `--paper-raised` | `#1F201C` | — |
| `--ink` | `#E9E6DC` | 14.28:1 |
| `--ink-muted` | `#B4B1A5` | 8.30:1 |
| `--ink-faint` | `#9A978C` | 6.09:1 |
| `--accent` | `#E0715C` | 5.68:1 |
| `--accent-strong` | `#F08A74` | 7.29:1 |
| `--moss`/`--moss-ink` | `#9AA48C` | 6.85:1 |

The accent is a signature, not a wash: it appears in the wordmark period, active rules, links, the lead rule, metadata labels and the calibration notice. It is not used for every border or every surface.

## Typography

- **Source Serif 4** — investigation questions, page headings, pull quotes. Locally hosted variable WOFF2 (normal + italic).
- **Inter** — navigation, body reading, UI. Locally hosted variable WOFF2.
- **JetBrains Mono** — timestamps, IDs, measurements, table headers, code, labels. Locally hosted variable WOFF2.
- Body 17px/1.65, measure 66ch. Display `clamp(2.2rem, 5vw, 4.15rem)/1.02`, letter-spacing -0.025em. h1 `clamp(2rem, 3.4vw, 3rem)`. Eyebrows 0.67rem mono, uppercase, 0.12em tracking. Captions 0.78–0.84rem.
- Fallbacks: Source Serif 4 → Iowan Old Style → Palatino → Georgia; Inter → system-ui; JetBrains Mono → ui-monospace.
- No runtime Google Fonts, CDN or third-party URL. Fonts and their OFL licenses are committed under `web/static/fonts` and `web/static/licenses`.

## Layout

- 1180px shell; 66ch reading measure; investigation dossiers use a main column + 260px metadata rail.
- Sharp corners (0 radius). 1px rules; 2px accent rules for featured/active states.
- Hard offset shadows are selective: probe/artifact plates get `4px 4px 0 var(--rule-strong)`; buttons and callouts do not carry decorative shadows. No blurred shadows, glass or gradients on content.
- Graph paper is a 24px, 1px grid at low alpha, used only on Field Notes/Workshop surfaces where measurement belongs. Long-form pages sit on plain paper.
- Masthead: wordmark left, mono nav, theme toggle. The nav is a single row with 44px tap targets on mobile; the wordmark and toggle share the first row.
- Responsive: two-column grids collapse at 960px; the journal timeline becomes a single column at 760px; observation summaries stack; tables scroll horizontally; no horizontal overflow at 390px.

## Components

- **Freshness strip** — live/snapshot/cached/no-data with a dot and explicit last-success time.
- **Ops strip** — active/idle/paused/stopped/stale/unreachable; never claims current activity from cache.
- **Timeline** — date rail + entry body; no cards per entry. Observation batches group low-level evidence.
- **Metadata ledger** — `dl` rows with mono labels and right-aligned values.
- **Tags** — mono uppercase outline; no pills, no color-only meaning.
- **Question plate** — large serif question, kicker, scope, origin, arrow link, calibration note.
- **Dossier** — origin observations, hypothesis, predictions, experiments, session record, next recorded step, rail metadata.
- **Probe figure** — four small-multiple SVG panels (y₁/y₂ against x/y) from raw recorded draws; circles/squares for sessions; accessible `<title>`, `<desc>`, caption and data table in the field notes.
- **Observation ledger** — `<details>` rows with parameters, features, source, hash, noise, held-out flag.
- **Code/console** — sunken paper, mono, chroma classes; model text has a warning rule.
- **Empty state** — bordered paper-raised block with an explicit statement of what is absent and why.
- **Pager** — mono previous/next with offset counts.

## Motion

Only meaningful change: 120ms color/transform transitions; the Home live dot updates via a 20s visible-tab poll (with backoff) and never reorders content. New activity appears as a link. `prefers-reduced-motion` disables pulse/transition behavior. No floating tiles, parallax, shimmer or auto-refresh.

## Theme

CSS custom properties define light tokens; `@media (prefers-color-scheme: dark)` applies dark tokens unless `data-theme="light"`; `data-theme="dark"` forces dark. `theme.js` applies a stored or `?theme=` preference before paint; the header toggle persists to `localStorage`. No flash, no cookie.

## Accessibility

- `lang`, skip link, semantic landmarks, one `h1` per page, `aria-current`, `<time datetime>`, table headers/captions, figure/figcaption, alt text.
- `:focus-visible` is a 2px accent outline with 2px offset.
- Body/metadata tokens meet WCAG AA; moss is not body text in light mode.
- Color is never the only signal: provenance, trust, status and freshness have text labels.
- Print stylesheet for investigation pages; reduced-motion support; 320px reflow.

## Anti-patterns deliberately avoided

SaaS dashboard chrome, rounded card stacks, pill navigation, glassmorphism, glowing borders, decorative gradients, cyberpunk AI imagery, brain illustrations, fake terminals, gamification, productivity scores, aged-paper skeuomorphism, food branding, and graphs without underlying data.

## Screenshots

`scripts/screenshots.sh` captures desktop 1440× and mobile 390× in light/dark. The current set is under `screenshots/` (gitignored). Reviewed pages: Home, Journal, Investigation, Field Notes, Workshop, Status.
