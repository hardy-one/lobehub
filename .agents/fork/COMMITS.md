# Fork Commit Ledger (`hardy-one/lobehub` `next`)

This ledger tracks every commit carried on `next` ahead of `upstream/canary`.

- **Key**: exact commit subject (never commit hash, which changes on every rebase).
- **Maintenance rules**: see `AGENTS.md` -> **Fork Maintenance**.
  - On rebase conflict, check the entry's **Purpose** against `upstream/canary` first; if upstream already achieves the same outcome in another shape, drop the fork commit and delete its entry here.
  - When upstream behavior shifts in an area a fork commit still overrides, update the **Upstream** bullet.
  - When adding, amending, squashing, or dropping commits on `next`, update this ledger in the same change.

---

## 4. Self-Hosting, Desktop Release Channels, Auth & Search

### 📝 docs(agents): target next as fork trunk and add fork commit ledger (#57)

- **Purpose**: Keep AI agents and maintainers aligned on `next` as this fork's trunk branch, continuous rebase discipline, and per-commit upstream/fork behavior tracking.
- **Upstream**: `AGENTS.md`, `pr`, and `cleanup-git-worktrees` skills target `canary` and have no fork maintenance section or commit ledger.
- **Fork**: Retargets `AGENTS.md`, `.agents/skills/pr/SKILL.md`, and `.agents/skills/cleanup-git-worktrees/SKILL.md` to `next`, adds the **Fork Maintenance** section in `AGENTS.md`, and creates this ledger at `.agents/fork/COMMITS.md` (header, rules, and section headings) so it exists from the first fork commit; each subsequent commit on `next` inserts its own entry block in the same commit.

---

## 1. Mobile, PWA, Theme, Editor & UI Rendering

### ✨ feat(theme): add Solarized and Catppuccin neutral presets

- **Purpose**: Reduce dark-mode glare from near-black backgrounds by adding Solarized and Catppuccin neutral palettes with distinct page, container, and elevated surface steps.
- **Upstream**: `ThemeSwatchesNeutral` exposes only `@lobehub/ui`'s five built-in neutral palettes regardless of appearance mode, and `AppTheme` passes `neutralColor` directly without mode filtering.
- **Fork**: Registers five 13-step neutral scales (`solarized`, `catppuccin-mocha`, `catppuccin-macchiato`, `catppuccin-frappe`, plus light-mode `catppuccin-latte`) via `registerLobeNeutral`, filters the swatch picker by active appearance mode, and falls back to `defaultNeutralColor` when switching to an incompatible appearance.

### ✨ feat(shell): use the dark page colour for web shells and auth fallback

- **Purpose**: Eliminate pure `#000` flashes on dark-mode first paint, auth fallback views, and browser chrome by aligning them with the `#1a1b1d` dark page surface.
- **Upstream**: `index.html`, `index.auth.html`, `index.workbench.html`, `apps/workbench/index.html`, and `AuthErrorBoundary` hardcode `#000` in dark mode; `index.html` lacks `<meta name="theme-color">` and system dark-mode CSS fallback.
- **Fork**: Adds shared surface tokens (`#f8f8f8` / `#1a1b1d`), `ThemeColorMeta`, and `themeColor` helpers; updates the four HTML shells (`index.html`, `index.auth.html`, `index.workbench.html`, `apps/workbench/index.html`) and `AuthErrorBoundary` to `#1a1b1d`, and adds `theme-color` meta tags plus an inline first-paint sync script in `index.html`.

## 2. Model Catalog, Magpie Gateway & Model Runtime

## 5. Self-Evolution, Context & Memory Performance, and Personality Analysis

## 3. Voice Dictation, QQ & Bot Gateway, Heterogeneous Agents & CLI

## 9. Global System Role

## 11. Image Search Thumbnails and Gallery Guidance

## 13. Memory Writer Orphan Topic
