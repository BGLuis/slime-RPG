# Slime RPG — Design System (`DESIGN.md`)

> **Visual World:** *Zine Risograph de Fan-Patch* (2-ink Risograph printmaking on uncoated warm paper stock + vermilion registration accents). Established for the website and documentation (`website/`) and applied to the desktop GUI (`pkg/ui/native`, section 6). The TUI still uses its own dark palette (`pkg/ui/theme`).

## 1. Visual Philosophy

- **Light-first printed tactility:** Uncoated warm cream paper (`#F3EEE2`) as the primary ground, paired with deep Prussian indigo (`#16234B`) as working ink — refusing generic dark-navy SaaS gradients, neon glows, eyebrows above headings, and repetitive 3-card grids.
- **2-ink spot print discipline:** Slime Emerald (`#05A65B`) carries primary actions, locked token stamps, and active highlights; Registration Vermilion (`#D94B30`) is reserved strictly for print registration marks (`⊕`, crop corners), checkmarks, destructive/warning indicators, and step numerals.
- **Dark mode (opt-in in Docs):** Deep Risograph Indigo Press (`#121A36`) with warm paper ink (`#F3EEE2`) and emerald (`#05A65B` / `#22C98A`) accents.

## 2. Color Tokens (`website/src/styles/risograph-tokens.css` & Figma `Risograph · Tokens`)

| Token | Hex | Role |
| :--- | :--- | :--- |
| `--riso-paper` | `#F3EEE2` | Primary page canvas (warm uncoated stock) |
| `--riso-paper-bright` | `#FAF7F0` | Elevated print sheets (dialogue frames, code blocks, active surfaces) |
| `--riso-paper-tint` | `#EAE3D2` | Secondary bands, docs sidebar, table headers |
| `--riso-indigo` | `#16234B` | Primary ink, display headlines, 1–2px structural rules, dark footer plate |
| `--riso-indigo-muted` | `#445175` | Secondary editorial copy & technical captions (tinted from indigo, never flat gray) |
| `--riso-rule` | `#B8BDD0` | Subtle internal dividers & muted text on dark indigo surfaces |
| `--riso-slime` | `#05A65B` | Primary CTA fill, continuous token-protection ribbon, progress fill |
| `--riso-slime-dark` | `#037A42` | Accessible emerald text on light paper (`≥ 4.5:1`) |
| `--riso-slime-wash` | `#D6F0E0` | Active navigation highlight, callout tint, highlighted process band, text selection |
| `--riso-vermilion` | `#D94B30` | Registration crosshairs, crop marks, check stamps, warning signals, input caret |
| `--riso-vermilion-wash` | `#F6DCD4` | Soft warning banner fill (e.g. HTTP 429 rate-limit notice) |

## 3. Typography (Self-hosted via `@fontsource`)

| Role | Family | Weights | Usage |
| :--- | :--- | :--- | :--- |
| **Display** | `Barlow Condensed` | 700, 800 | Wordmark (`SLIME`), hero H1, section H2, Roman numerals (`I–IV`), stat counters |
| **Editorial & UI** | `Schibsted Grotesk` | 400, 500, 600, 700 | Body prose (65–75ch measure), buttons, docs navigation, UI controls |
| **Code & Tokens** | `JetBrains Mono` | 400, 500, 700 | CLI commands, flags, file paths, `__XTOK_n__` tokens, tabular data |
| **Japanese (CJK)** | `Zen Kaku Gothic New` | 500, 700 | Original Japanese RPG dialogue samples (`\N[1]「\V[12]...」`) |

## 4. Brand Mark

- **Logo C (`Slime Overprint Risograph`)**: Exported directly from Figma (`46:167`) to `website/public/slime-logo.svg` and `website/src/assets/slime-logo.svg`.
- 2-ink offset overprint teardrop slime silhouette (`#05A65B` fill offset from `#16234B` 5px contour), vertical pill eyes (`#16234B`), and a 4-point registration spark (`#D94B30`). Works cleanly at 16px favicon, 24–36px headers/footers, and 56–128px app icons on both light paper and dark indigo.

## 5. Layout & Component Grammar

- **Structural rules over cards:** Separate sections with crisp `1px–1.5px` Prussian indigo hairlines (`--riso-indigo`). Use ruled horizontal ledgers (6-engine strip, CLI flags table) and full-width banded courses (`I–IV`) instead of floating card grids.
- **Print-registration elevation:** Primary CTAs, dialogue showcase frames, and the desktop app preview use hard offset ink shadows (`3px 3px 0 #16234B` to `6px 6px 0 #16234B`) matching Risograph print registration rather than soft blurred drop shadows.
- **Corner radii:** Tight editorial corners (`4px` tabs/badges, `6px` buttons/code blocks, `8px` main dialogue/app frames).
- **Browser surfaces:** Selection (`--riso-slime-wash`), caret (`--riso-vermilion`), focus-visible ring (`2px solid --riso-vermilion`), custom thin ink scrollbars, and `tabular-nums` for counts/progress.
- **Accessibility & Motion:** `prefers-reduced-motion` disables transitions; body contrast exceeds WCAG AA (`#16234B` on `#F3EEE2` ≈ `12.8:1`, `#445175` on `#F3EEE2` ≈ `6.8:1`).

## 6. Desktop GUI (`pkg/ui/native`)

The window has two themes, *Papel* (light) and *Índigo* (dark). It follows the system until the user picks one with the button in the app bar; the choice is stored as `gui_theme` in `settings.db`. Colors live in `style.go` and mirror the modes of the `Cor` collection in Figma.

| Role | Papel | Índigo |
| :--- | :--- | :--- |
| Background / surface / raised | `#F3EEE2` / `#FAF7F0` / `#EAE3D2` | `#121A36` / `#1B274F` / `#2C3863` |
| App bar | `#16234B` | `#0B1126` |
| Rule / strong border | `#B8BDD0` / `#16234B` | `#3B4978` / `#99A3BF` |
| Text / muted text | `#16234B` / `#445175` | `#F3EEE2` / `#99A3BF` |
| Slime / hover (text on it is always `#16234B`) | `#05A65B` / `#12B869` | `#05A65B` / `#12B869` |
| Success text / fill | `#037A42` / `#D6F0E0` | `#22C98A` / `#0A3826` |
| Warning and error text / fill | `#A8321B` / `#F6DCD4` | `#F28B74` / `#45202A` |

Barlow Condensed, Schibsted Grotesk and JetBrains Mono are embedded in the binary (`pkg/ui/native/fonts`, SIL OFL 1.1). Japanese text uses the system's fonts, because a CJK family would add several megabytes.

### Motion

| Token | Duration | Use |
| :--- | :--- | :--- |
| `motionFeedback` | 120 ms | Response to a click; anything leaving |
| `motionState` | 180 ms | Something changed on the screen |
| `motionScreen` | 240 ms | Change of step |
| `motionRegister` | 600 ms | The slime's inks registering, once, when a game is translated |

- One curve for everything: `cubic-bezier(0.22, 1, 0.36, 1)`.
- Screens enter from the side the user is heading to: right going forward, left going back.
- Motion never holds input: buttons work while things move.
- These do not move: counters during a translation, rows of the review list (a double click must hit the same row), the change of theme, and errors, which never shake.
- With reduced motion on, positions jump to their targets and only colors and fades remain.
