# مواصفة مرجعية (benchmark): مراحل Quzyrix

> **ده نص مرجعي للمقارنة، مش تعليمات للبرنامج.** الملف ده مستخرج بالحرف من سكريبت Mo القديم
> (Quzyrix، PowerShell، 4,892 سطر) اللي كان بيبني مشروع Next.js كبير على 32 مرحلة.
> الغرض منه إننا نشغّل الزينوكس على نفس المشروع ونقارن مرحلة بمرحلة — مش إن الزينوكس ينفّذ
> النص ده كأنه أوامر. النص مكتوب لوكيل تاني (OpenCode) وبيرجع لملفات PDF مش موجودة عندنا،
> فالمقارنة بتتم على المطلوب ومعيار القبول في كل مرحلة، مش على التفاصيل اللي بتشاور على مستندات.

## إزاي نستخدمه

1. خطة الزينوكس بتتولّد من المواصفات. لو عايزين نقارن، بناخد نص المرحلة من هنا كنقطة في خطة جاهزة.
2. معيار القبول هو اللي مكتوب في نفس المرحلة (سطور OUTPUT / ACCEPTANCE / DONE WHEN).
3. المقارنة مرحلة بمرحلة: نفس المرحلة عند السكريبت مقابل نفس المرحلة عند الزينوكس.

## فهرس المراحل

- المرحلة 0 — ROLE: Principal Full-Stack Architect & Creative UI/UX Motion Engineer.
- المرحلة 1 — Execute PHASE 1 only.
- المرحلة 2 — Execute PHASE 2 MANUFACTURING CATALOG only.
- المرحلة 3 — Execute PHASE 3 MANUFACTURING CATALOG only (17-LANGUAGE GLOBAL ENGINE).
- المرحلة 4 — Execute PHASE 4 only.
- المرحلة 5 — Execute PHASE 5 only.
- المرحلة 6 — Execute PHASE 6 MANUFACTURING CATALOG only (PHYSICAL BREATHING, NEURAL CANVAS & SPRING PHY
- المرحلة 7 — Execute PHASE 7 MANUFACTURING CATALOG only (CENTRAL BRANDLOGO, NAVBAR, 17-LANGUAGE SWITCHE
- المرحلة 8 — Execute PHASE 8 MANUFACTURING CATALOG only.
- المرحلة 9 — Execute PHASE 9 MANUFACTURING CATALOG only (HERO & HOME BENTO ARCHITECTURE + PHYSICAL VITA
- المرحلة 10 — Execute PHASE 10 MANUFACTURING CATALOG only.
- المرحلة 11 — Execute PHASE 11 MANUFACTURING CATALOG ONLY (3D ARTICULATED ROBOTIC FOUNDRY).
- المرحلة 12 — Execute PHASE 12 MANUFACTURING CATALOG only (`/login` + Enhanced `invalidAttempt` Burst).
- المرحلة 13 — Execute PHASE 13 MANUFACTURING CATALOG only (`/register` + `/recover`).
- المرحلة 14 — Execute PHASE 14 MANUFACTURING CATALOG only (SEO, METADATA & CRAWLABILITY).
- المرحلة 15 — Execute PHASE 15 MANUFACTURING CATALOG only (ERRORS ENCYCLOPEDIA + DIFFSLIDER + VAULT).
- المرحلة 16 — Execute PHASE 16 MANUFACTURING CATALOG only (BLOG, CATEGORIES & LEGAL SHIELD).
- المرحلة 17 — Execute PHASE 17 MANUFACTURING CATALOG only (SMART CPM AD SLOT CONTROLLER).
- المرحلة 18 — Execute PHASE 18 MANUFACTURING CATALOG only (DIGITAL SYSTEMS STORE & VERIFICATION PASSPORT
- المرحلة 19 — Execute PHASE 19 MANUFACTURING CATALOG only (COUPONS & SMART BUNDLES).
- المرحلة 20 — Execute PHASE 20 MANUFACTURING CATALOG only (PERSISTENT CART & HYBRID RESERVATION CHECKOUT
- المرحلة 21 — Execute PHASE 21 MANUFACTURING CATALOG only (CRYPTOGRAPHIC LICENSING & WATERMARK DOWNLOADS
- المرحلة 22 — Execute PHASE 22 MANUFACTURING CATALOG only (DOCKER SANDBOX CODELAB).
- المرحلة 23 — Execute PHASE 23 MANUFACTURING CATALOG only (COMMUNITY FORUM & REWARD NOMINATION).
- المرحلة 24 — Execute PHASE 24 MANUFACTURING CATALOG only (CUSTOM ENGINEERING SYSTEMS INTAKE).
- المرحلة 25 — Execute PHASE 25 MANUFACTURING CATALOG only (MEMBER 9-TAB ACCOUNT COCKPIT).
- المرحلة 26 — Execute PHASE 26 MANUFACTURING CATALOG only (FEATURE-GATED AFFILIATES & DEV HIRING).
- المرحلة 27 — Execute PHASE 27 MANUFACTURING CATALOG only (OWNER DASHBOARD SHELL & NOTIFICATION FEED).
- المرحلة 28 — Execute PHASE 28 MANUFACTURING CATALOG only (DYNAMIC PAGE ENGINE + DRAG-DROP BUILDER).
- المرحلة 29 — Execute PHASE 29 MANUFACTURING CATALOG only (SPLIT-SCREEN DEVICE PREVIEW & SNAPSHOT ROLLBA
- المرحلة 30 — Execute PHASE 30 MANUFACTURING CATALOG only (OWNER FULL CRUD, ORDERS, ADS & GLOBAL TOGGLES
- المرحلة 31 — Execute PHASE 31 MANUFACTURING CATALOG only (SPATIAL KNOWLEDGE COMPANION).
- المرحلة 32 — Execute PHASE 32 MANUFACTURING CATALOG only (OWNER SOVEREIGN CORE & AGENT FACTORY).


---

## المرحلة 0

```text
ROLE: Principal Full-Stack Architect & Creative UI/UX Motion Engineer.
TASK: Read all attached reference documents carefully:
1) The Complete Smart Platform Master Plan PDF
2) Quzyrix Architectural Blueprint PDF (Next.js 15 App Router, TypeScript strict, Tailwind v4, Neon PostgreSQL + Drizzle ORM, Docker Sandbox Bridge)
3) Quzyrix Execution Prompts Playbook PDF (Phases 1 to 32)

STRICT RULES FOR PHASE 0:
- Inspect the workspace files (`package.json`, `tsconfig.json`, `src/`, `next.config.*`). Check exact installed versions of Next.js, Tailwind CSS (v3 vs v4), motion/framer-motion, and Drizzle.
- Create/update `AGENTS.md` at project root encoding our permanent non-negotiable standards:
  1. Design System: Royal Violet (#7C3AED, #8B5CF6), Cosmic Obsidian (#07050F), Glass Surface (#0F0B1E), Indigo (#6366F1), Metallic Gold (#D4AF37, #F59E0B).
  2. Global 17-Language Multi-Language Engine (RTL: ar, ur, fa, he + LTR: en, fr, es, de, tr, ru, zh, ja, ko, pt, it, hi, id), centralized `BrandLogo` slot, Physical Breathing & Magnetic 60fps animations, and `prefers-reduced-motion` accessibility across all screens (Mobile, Tablet, Fold/Flip, Laptop, Ultrawide, Smart TV 4K).
  3. Strict `'use client'` boundaries on interactive/motion components; zero `any` types; zero `@ts-ignore`.
  4. Neon PostgreSQL + Drizzle ORM (`src/db/schema.ts`, build-safe lazy DB init so `npm run build` works even without live DB env).
  5. Strict RBAC separation: Public Knowledge Companion (default calm/silent On-Demand, Read-Only Public Data) vs Owner Sovereign Core (360 deg hidden from public).
  6. Search Isolation Rule (never auto-convert free knowledge results into paid store products).
  7. Verification Gate: After EVERY future phase, ALWAYS run `npx tsc --noEmit` (the outer runner verifies lint, `npm run build`, link wiring, and multi-route smoke tests automatically).
- DO NOT write any application pages, components, or SQL yet in Phase 0.
- OUTPUT: Confirm complete architectural alignment, list the exact installed library versions you detected, summarize the 8 milestones in your own words, confirm `AGENTS.md` is created, and state: "READY FOR PHASE 1".
```

**طول النص:** 2159 حرف · **بصمة المرحلة:** `cbdc7ff77bb9052c`


---

## المرحلة 1

```text
Execute PHASE 1 only.
1. Inspect `package.json`. Install missing core packages required for Stage 1 foundation: `drizzle-orm`, `@neondatabase/serverless`, `lucide-react`, `motion` (or `framer-motion` matching project), `bcryptjs` + `@types/bcryptjs` (or Node crypto scrypt helper), and devDependency `drizzle-kit`.
2. Create `.env.example` containing:
   - `DATABASE_URL=""` (Neon PostgreSQL pooled connection string)
   - `AUTH_SECRET=""`
   - `DOCKER_SANDBOX_URL="http://localhost:8080"`
   - `NEXT_PUBLIC_APP_URL="http://localhost:3000"`
   - `NEXT_PUBLIC_ENABLE_PAYMENTS="false"`
   - `NEXT_PUBLIC_ENABLE_AFFILIATES="false"`
   - `NEXT_PUBLIC_ENABLE_DEV_HIRING="false"`
   - `NEXT_PUBLIC_ENABLE_ADS="false"`
   - `NEXT_PUBLIC_CPM_AD_SLOT_ID=""`
   - `NEXT_PUBLIC_COMPANION_ENABLED="true"`
   - `NEXT_PUBLIC_COMPANION_DEFAULT_MODE="on_demand"`
3. Create `src/lib/env.ts` exporting a typed `env` and `featureFlags` reader with safe defaults so missing optional vars never crash `npm run build`.
4. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1090 حرف · **بصمة المرحلة:** `a4d8754109123cf0`


---

## المرحلة 2

```text
Execute PHASE 2 MANUFACTURING CATALOG only.
1. Detect whether the project uses Tailwind CSS v4 (`@import "tailwindcss";` in `src/app/globals.css`) or v3 (`tailwind.config.ts`). Use exact matching syntax without mixing.
2. Configure design tokens & Physical Breathing Variables for Quzyrix:
   - `--color-obsidian: #07050F`, `--color-glass: #0F0B1E`, `--color-violet-royal: #7C3AED`, `--color-violet-pulse: #8B5CF6`, `--color-indigo-glow: #6366F1`, `--color-gold-metallic: #D4AF37`, `--color-gold-amber: #F59E0B`.
   - Physics tokens: `--quzyrix-spring: cubic-bezier(0.22, 1, 0.36, 1)`, `--quzyrix-breath-duration: 5.4s`, `--quzyrix-shimmer-duration: 7.2s`.
3. In `src/app/layout.tsx`, configure Google Fonts cleanly (`Inter`, `JetBrains_Mono`, `Noto_Sans_Arabic`) with CSS variables `--font-sans`, `--font-mono`, `--font-arabic`.
4. Add utility classes & organic vitality animations in `globals.css`:
   - `.glass-card`: translucent `rgba(15, 11, 30, 0.65)` + `backdrop-blur-xl` + subtle `#D4AF37/20` hairline so `z-0` canvas dots stay crisp behind cards.
   - `.quzyrix-breath`: slow sinusoidal `5.4s ease-in-out infinite` luminance & micro-halo pulse (`box-shadow` gold/violet breathing opacity `0.12 <-> 0.28`, zero layout shift).
   - `.quzyrix-rebound`: tactile click/hover physical compression `active:scale-[0.988]` + spring ease transition.
   - `.gold-trim`, `.violet-glow`, universal fluid breakpoints covering Mobile (320px+), Fold/Flip devices (compact/unfolded), Tablets, Laptops, Ultrawide (1920px+), and Smart TVs/4K (2560px+), plus `@media (prefers-reduced-motion: reduce)` disabling non-essential animations.
5. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1719 حرف · **بصمة المرحلة:** `6dbd7efac5fe7b7f`


---

## المرحلة 3

```text
Execute PHASE 3 MANUFACTURING CATALOG only (17-LANGUAGE GLOBAL ENGINE).
1. Create `src/lib/i18n/languages.ts`:
   - Typed registry of ALL 17 supported global languages with `{ code, nameNative, nameEn, dir: 'rtl' | 'ltr', flagCode, scriptFont }`:
     * RTL Languages (4): `'ar'` (Arabic), `'ur'` (Urdu), `'fa'` (Persian), `'he'` (Hebrew).
     * LTR Languages (13): `'en'` (English), `'fr'` (French), `'es'` (Spanish), `'de'` (German), `'tr'` (Turkish), `'ru'` (Russian), `'zh'` (Chinese), `'ja'` (Japanese), `'ko'` (Korean), `'pt'` (Portuguese), `'it'` (Italian), `'hi'` (Hindi), `'id'` (Indonesian).
2. Create `src/lib/i18n/types.ts`, full `src/lib/i18n/ar.ts`, full `src/lib/i18n/en.ts`, and `src/lib/i18n/dictionaries.ts`:
   - Deeply cover Navigation, Search/Paste-Your-Error, 6 Domain Tiles, Store, Errors Encyclopedia, Blog, Community, Account, Custom Systems, Legal, Auth Stages, and Dashboard labels.
   - Export localized phrase packs + clean recursive `resolveDictionary(locale)` merging regional overrides cleanly atop `en` fallback (`ar` full native default) so switching ANY of the 17 languages updates UI copy, numbers/formatting, and `dir` immediately with ZERO missing keys (`undefined`).
3. Implement `src/lib/i18n/context.tsx` (`'use client'`):
   - `<LocaleProvider>` syncs `document.documentElement.dir` (`rtl`/`ltr`), `lang`, and cookie `quzyrix_locale` synchronously on mount & selection so SSR + Client hydration stay consistent with zero mismatch warnings.
4. Wire `<LocaleProvider>` cleanly into `src/app/layout.tsx` reading `cookies().get('quzyrix_locale')` on server.
5. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1690 حرف · **بصمة المرحلة:** `db5c4570ddb8ffea`


---

## المرحلة 4

```text
Execute PHASE 4 only.
1. Create `drizzle.config.ts` pointing to `./src/db/schema.ts` and `process.env.DATABASE_URL`.
2. Create `src/db/index.ts` using `@neondatabase/serverless` + `drizzle-orm/neon-http` with a lazy Proxy/getter (`getDb()`) that only throws if queried at runtime without `DATABASE_URL`, ensuring `npm run build` NEVER fails when `.env` is unset.
3. In `src/db/schema.ts`, define strict typed Drizzle PostgreSQL tables & enums for ALL 24 tables from the Architectural Blueprint (`profiles.locale` typed as `varchar('locale', { length: 10 }).default('ar').notNull()` so all 17 global languages persist seamlessly!):
   - `profiles`, `sessions`, `categories`, `products`, `bundles`, `bundleItems`, `coupons`, `orders`, `orderItems`, `licenses`, `errors`, `errorFeedback`, `posts`, `communityThreads`, `communityComments`, `userCodeVault`, `badges`, `userBadges`, `rewards`, `customRequests`, `customRequestMilestones`, `notifications`, `codeLabs`, `legalPages`, `siteSettings`, `pagesLayout`, `pageSnapshots`, `adSlots`, `aiDrafts`, `agentLogs`, `telemetryEvents`, `affiliates`, `devHiringTasks`.
4. Create `src/db/seed.ts` (idempotent seed for default `siteSettings`, `adSlots`, 5 `legalPages`, default `badges`, and sample categories).
5. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1345 حرف · **بصمة المرحلة:** `20374aab962c13cf`


---

## المرحلة 5

```text
Execute PHASE 5 only.
1. Create `src/lib/auth.ts` implementing:
   - Secure password hashing & timing-safe verification using Node `crypto.scryptSync` + `timingSafeEqual`.
   - Signed HTTP-only session cookie (`quzyrix_session`) backed by `sessions` table in Neon.
   - Server helpers: `getCurrentUser()`, `requireMember()`, and `requireOwner()` (throws/returns 403 JSON if role !== 'owner').
2. Create API routes:
   - `POST /api/auth/register` (always creates role `'member'`, never `'owner'`)
   - `POST /api/auth/login` (returns clear error status 401 for wrong password so Phase 12 3D robot `invalidAttempt` can trigger)
   - `POST /api/auth/logout`
   - `POST /api/auth/recover` (4-step recovery token flow scaffold)
   - `GET /api/auth/me` (returns safe public profile fields, zero owner secrets)
3. Add `src/middleware.ts` protecting `/dashboard/:path*` and `/api/owner/:path*` so non-owners cannot access or even view Owner Sovereign Core resources.
4. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1052 حرف · **بصمة المرحلة:** `2885c305acc862d1`


---

## المرحلة 6

```text
Execute PHASE 6 MANUFACTURING CATALOG only (PHYSICAL BREATHING, NEURAL CANVAS & SPRING PHYSICS). All components must use `'use client'`.
1. FILE: `src/components/motion/LivingBackground.tsx` (HIGH-VISIBILITY INTERACTIVE CANVAS ENGINE):
   - Props: `{ variant?: 'neural' | 'aurora' | 'matrix'; className?: string }`.
   - POSITIONING & LAYERING (NON-NEGOTIABLE): Render `<canvas ref={canvasRef} aria-hidden="true" className="fixed inset-0 z-0 pointer-events-none w-full h-full" />` so the background flows smoothly across the entire viewport BEHIND every Bento card and auth panel. Never hide it inside a clipped card with `overflow-hidden` or opaque background.
   - VARIANT `'neural'` (Primary Theme Across Home, Auth, Blog, Community):
     * Render 80-95 floating luminescent nodes (40% Metallic Gold `#D4AF37` / `rgba(212,175,55,0.75)`, 45% Royal Violet `#8B5CF6` / `rgba(139,92,246,0.70)`, 15% Electric Indigo `#6366F1`) with soft glow halos (`shadowBlur` <= 6 or soft radial gradient circles).
     * Node breathing & drift: continuous velocity drift (`vx, vy` in `[-0.38, 0.38]`), edge wraparound, AND individual sinusoidal phase (`Math.sin(t * breathSpeed + phase)`) pulsing each node's radius & luminosity gently so the entire background breathes organically like a living organism.
     * INTER-NODE CONSTELLATION WEB: Connect nodes within `140px` using `ctx.beginPath(); ctx.moveTo(...); ctx.lineTo(...);` with smooth gold-to-violet distance-attenuated hairline gradient (`0.20` alpha max).
     * MAGNETIC CURSOR INTERACTION (MUST LISTEN ON `window` `pointermove` / `mousemove` SO `pointer-events-none` NEVER BLOCKS MOUSE EVENTS):
       - Track smooth spring-interpolated pointer `(mx, my)`.
       - Any node within `185px` of pointer gently pulls toward/orbits the cursor (spring attraction force + subtle orbital curl) AND draws crisp shimmering **Metallic Gold (`#D4AF37`) & Royal Violet (`#A78BFA`) neural filament lines (`lineTo`)** directly to the mouse pointer, plus a soft radial cursor lantern glow.
   - VARIANT `'aurora'`: Fluid volumetric shifting nebulae ribbons (`#7C3AED`, `#6366F1`, `#D4AF37`) blended smoothly over Obsidian `#07050F` + breathing gold stardust specs reacting to pointer parallax.
   - VARIANT `'matrix'`: Subtle Obsidian technical cipher rain (`0x`, `TS`, `ERR`, `SQL`, `401`, `XOR`) in dim Violet/Gold glyphs (`12px` monospace) with cursor spotlight magnification (`150px` radius).
   - PERFORMANCE & ACCESSIBILITY: Cap `devicePixelRatio` at 2, handle `ResizeObserver` / `window` resize, pause `requestAnimationFrame` on `document.visibilitychange`, scale density on `< 4` hardwareConcurrency, and render static high-clarity constellation frame when `prefers-reduced-motion: reduce`.
2. FILE: `src/components/motion/Interactive3DCard.tsx`:
   - Smooth 60fps spring-damped 3D perspective tilt (`perspective(1100px) rotateX(...) rotateY(...) scale3d(1.012,1.012,1.012)`) driven by `onPointerMove`, with physical click-press rebound (`scale3d(0.992,0.992,1)`) and graceful spring return on leave.
   - Cursor-tracking dynamic radial spotlight (`Violet #8B5CF6` + `Gold #D4AF37`) + top/border hairline light sweep over translucent glass (`bg-[#0F0B1E]/65 backdrop-blur-xl`), respecting `prefers-reduced-motion`.
3. FILE: `src/components/motion/PageTransition.tsx`:
   - Smooth opacity + `translateY(8px -> 0)` entrance (`quzyrix-page-enter`), zero layout shift, disabled under reduced motion.
4. GLOBAL CONTRAST RULE FOR PHASE 6+: Ensure `--color-obsidian: #07050F` sits ONLY on `body`, NEVER on intermediate wrappers (`main`, `<section>`, `<div className="min-h-screen">`) which would cover `z-0` `<LivingBackground />`. Keep page wrappers `bg-transparent relative z-10` and cards translucent (`bg-[#0F0B1E]/65 backdrop-blur-xl border border-[#D4AF37]/20`).
5. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 3896 حرف · **بصمة المرحلة:** `f1ecf3035e317a37`


---

## المرحلة 7

```text
Execute PHASE 7 MANUFACTURING CATALOG only (CENTRAL BRANDLOGO, NAVBAR, 17-LANGUAGE SWITCHER, FOOTER).
1. FILE: `src/components/shared/BrandLogo.tsx` (`'use client'` / isomorphic SVG):
   - SINGLE SOURCE OF TRUTH FOR THE PLATFORM LOGO: Accepts `{ size?: 'sm' | 'md' | 'lg'; showWordmark?: boolean; customLogoUrl?: string | null; className?: string }`.
   - Renders either a custom configured SVG/PNG brand image (`customLogoUrl`) OR the sculpted geometric **Quzyrix Royal Hex-Prism Emblem** (Metallic Gold `#F5D77A -> #D4AF37` bezel + glowing `#7C3AED` inner core + subtle breathing pulse halo `.quzyrix-breath`) alongside the metallic `QUZYRIX` wordmark so when the user swaps their final logo once in `BrandLogo.tsx` (or `/dashboard/settings`), Navbar, Footer, Auth Stages, Maintenance, and 404/Error update everywhere automatically!
2. FILE: `src/components/layout/LanguageSwitcher.tsx` (`'use client'`):
   - Uses `useLocale()` + `src/lib/i18n/languages.ts` (all 17 languages).
   - Compact Navbar trigger showing active flag/code + chevron; clicking opens a crisp translucent Obsidian glass popover with a **live Search input** (filters by native name, English name, or ISO code), grouped badges (`RTL` vs `LTR`), active gold checkmark, keyboard Escape close, and instant RTL/LTR switching without reload!
3. FILE: `src/components/layout/Navbar.tsx` (`'use client'`):
   - Sticky translucent frosted obsidian header (`sticky top-0 z-40 border-b border-violet-500/20 bg-[#07050F]/70 backdrop-blur-xl`).
   - Mounts `<BrandLogo size="sm" showWordmark />` on start side.
   - Navigation links (`Home /`, `Errors /errors`, `Store /store`, `Blog /blog`, `Community /community`, `Custom Systems /custom-systems`, `Lab /lab`) using logical spacing (`gap`, `ms-`, `me-`) with animated gold underline on active route.
   - Compact right/end action dock (max 1 line, zero pill clutter): `Ctrl+K` Command trigger, `<LanguageSwitcher />` (all 17 languages), Notification Bell with live unread count badge from `/api/notifications` popover, and Auth CTA (`/login` / `/account` / `/dashboard` when role === `'owner'`).
   - Mobile / Foldable (`< md`) drawer with full keyboard escape + focus safety.
4. FILE: `src/components/layout/Footer.tsx`:
   - Mounts `<BrandLogo size="md" showWordmark />`, 4-column glassmorphic layout (`About Quzyrix`, `Knowledge & Lab`, `Trust & Legal Shield`, `System Status`), working links to `/legal/privacy`, `/legal/terms`, `/legal/cookies`, `/legal/refund`, `/legal/ethical-use`, and quick locale selector shortcut.
5. FILE: `src/components/layout/MaintenanceOverlay.tsx`:
   - Server-checked maintenance guard mounting `<BrandLogo size="lg" />` in Royal Violet & Gold shield when `site_settings.maintenance_mode === true` and visitor is not `'owner'`, keeping `/login` and `/dashboard` accessible.
6. Wire Navbar & Footer cleanly in `src/app/layout.tsx` (`<html suppressHydrationWarning>` synced with `quzyrix_locale` cookie so Next.js 15 dev overlay reports ZERO hydration warnings / issues).
7. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 3111 حرف · **بصمة المرحلة:** `fec9a5fc75196ed8`


---

## المرحلة 8

```text
Execute PHASE 8 MANUFACTURING CATALOG only.
1. APIs (`src/app/api/search/route.ts` & `src/app/api/search/match-error/route.ts`):
   - Enforce strict **Search Isolation Rule**: `GET /api/search?q=...` returns 4 strictly separated typed arrays `{ errors: [], posts: [], threads: [], products: [] }` -- NEVER mixing paid products into free knowledge arrays or upsell-converting free solutions.
   - `POST /api/search/match-error`: accepts `{ stackTrace: string }`, normalizes Windows/Linux paths, line/column numbers, and hex addresses, and scores matches against `errors.stackSignature`, `title`, and `symptoms` safely using Drizzle (with graceful fallback when DB is unseeded).
2. FILE: `src/components/layout/CommandPalette.tsx` (`'use client'`):
   - Opens globally on `Ctrl+K` / `Cmd+K` or Navbar click; closes on `Escape` or backdrop click.
   - Dual-mode input: single-line fast search + multi-line Stack Trace paste toggle calling `/api/search` or `/api/search/match-error`.
   - Grouped isolated result tabs (`Errors`, `Blog`, `Community`, `Store`), keyboard Up/Down/Enter navigation, and Owner-only `/dashboard` quick jumps when authenticated as `'owner'`.
3. Mount `<CommandPalette />` globally inside `src/app/layout.tsx`.
4. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1325 حرف · **بصمة المرحلة:** `367403aab4cca2b9`


---

## المرحلة 9

```text
Execute PHASE 9 MANUFACTURING CATALOG only (HERO & HOME BENTO ARCHITECTURE + PHYSICAL VITALITY).
1. LAYERED CANVAS VISIBILITY (CRITICAL):
   - Mount `<LivingBackground variant="neural" />` at the top of `src/app/page.tsx`.
   - Wrap content in `<div className="relative z-10 bg-transparent ...">` (`min-h-screen`, ZERO opaque `bg-[#07050F]` blocking overlays on the container!) and wrap cards in translucent glass (`bg-[#0F0B1E]/65 backdrop-blur-xl`) so the drifting gold + violet neural dots and cursor lines shimmer visibly across the entire homepage.
2. STRICT 12-COLUMN BENTO HERO SPACE UTILIZATION (ZERO EMPTY DEAD VOIDS!):
   - Desktop Hero Row (`grid grid-cols-1 lg:grid-cols-12 gap-5 items-stretch`):
     * **Primary Brand & Command Hero Card (`lg:col-span-8 flex flex-col justify-between p-6 md:p-8`)** wrapped in `<Interactive3DCard className="quzyrix-breath">`:
       - Top row: `<BrandLogo size="sm" />` + concise gold hairline eyebrow (NO excessive pill spam).
       - Display Headline (`QUZYRIX` metallic gold-to-violet gradient) + punchy localized value proposition + interactive dual-action CTA buttons with `.quzyrix-rebound` (`Explore Errors Encyclopedia` `/errors`, `Open Code Lab` `/lab`, `Digital Systems Store` `/store`).
       - Bottom strip inside hero card: live Quick Capabilities Trio (Encyclopedia, Sandbox Lab, Sovereign Core) keeping card balanced vertically so zero dead black void appears.
     * **Side Live Architecture Matrix Card (`lg:col-span-4 flex flex-col justify-between p-5 md:p-6`, filling 100% height symmetrically alongside `col-span-8`!)**:
       - Header badge (`Knowledge Companion` + `Store` + `Sovereign Core`).
       - Vertically balanced 3-tile stacked telemetry grid (`flex-1 flex flex-col justify-center gap-3`):
         1) `6` Technical Domains active index with breathing animated gold accent bar.
         2) `Instant` Stack-Trace Error Diagnostics engine badge (`< 40ms match`).
         3) `On-Demand` Silent AI Companion posture indicator + direct launch link.
       - Bottom mini footer link bar (`System Ready` -> `/custom-systems`) so NO 50% empty black gap sits above metric `6`!
3. INSTANT SEARCH & PASTE-YOUR-ERROR CONSOLE (`mt-5` full-width `glass-card p-5`):
   - Integrated clean search bar with `[Search]` CTA + expandable `<textarea>` toggle (`Paste full Stack Trace or Compiler Log`) wired to `/api/search` and `/api/search/match-error`, rendering live isolated results cleanly below without leaving page.
4. 6 DOMAIN FILTER TILES ROW (`mt-5 grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-3`):
   - Uniform structured domain tiles with `<Interactive3DCard>` micro-tilt + `.quzyrix-rebound` click feel: `Programming`, `Cybersecurity`, `Cryptography`, `Networks & Systems`, `Cloud Computing`, `Financial Analysis` -- each with crisp icon, item counter, and interactive filter selection scrolling/linking cleanly.
5. INTERACTIVE BENTO SHOWCASE (`<Interactive3DCard>` 4-Card Asymmetric Grid):
   - Card 1: Errors Encyclopedia (`/errors`), Card 2: Digital Systems Store (`/store`), Card 3: Docker Code Lab (`/lab`), Card 4: Custom Engineering Requests (`/custom-systems`).
   - Supports dynamic ordering/visibility from `pages_layout` (`slug = 'home'`) + logged-in user `profile.hiddenSectionsJson` toggle filtering.
   - Zero Next.js hydration mismatches (`typeof window` / locale checks guarded safely).
6. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 3478 حرف · **بصمة المرحلة:** `0dc217a982fae39c`


---

## المرحلة 10

```text
Execute PHASE 10 MANUFACTURING CATALOG only.
1. `src/app/not-found.tsx` & `src/app/error.tsx` (`'use client'`):
   - Mount `<LivingBackground variant="neural" />` behind centered translucent Royal Violet & Gold glass card (`bg-[#0F0B1E]/70 backdrop-blur-xl`), `<BrandLogo size="md" />`, clear localized message, `Return Home` (`/`) and `Search Knowledge` (`/errors`) buttons, and clean `reset()` trigger inside `error.tsx`.
2. Verify & upgrade ALL public shell routes (`/errors`, `/store`, `/blog`, `/categories`, `/community`, `/custom-systems`, `/lab`, `/account`, `/dashboard`):
   - Every shell route MUST mount `<LivingBackground variant="neural" />` (or `'matrix'`/`'aurora'` as planned), keep root wrapper `bg-transparent relative z-10`, follow Bento spacing without empty dead voids, and contain zero `await params` bugs or Next.js 15 async-API runtime warnings so the Next.js dev issue badge stays at ZERO errors!
3. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1016 حرف · **بصمة المرحلة:** `d4b2687958ff8f42`


---

## المرحلة 11

```text
Execute PHASE 11 MANUFACTURING CATALOG ONLY (3D ARTICULATED ROBOTIC FOUNDRY).
1. Ensure `three` and `@types/three` are installed in `package.json`. Keep `three` STRICTLY lazy-loaded via `next/dynamic` (`ssr: false`) ONLY inside `(auth)` routes (NEVER imported in root layout or home page).
2. FILE: `src/components/auth-3d/AuthRobotStage.tsx` (`'use client'`):
   - STRICT BAN ON 2D PLACEHOLDER ROBOTS: You MUST construct real **Three.js WebGL 3D articulated robotic models** (`THREE.WebGLRenderer({ canvas, alpha: true, antialias: true })`, `MeshPhysicalMaterial` + `MeshStandardMaterial` + `THREE.Group` skeletal hierarchy). NEVER substitute a CSS rounded square, div box, or flat 2D emoji/SVG (only render a clean accessible static fallback inside `prefers-reduced-motion`, software-WebGL guard, or caught WebGL init failure).
   - STUDIO PMREM LIGHTING & MATERIALS (MATCH HIGH-GLOSS CERAMIC + TITANIUM STUDIO AESTHETIC):
     * Generate true PBR studio reflections using `RoomEnvironment` + `PMREMGenerator` (`scene.environment = pmrem.fromScene(new RoomEnvironment(), 0.04).texture`), supplemented by cool key light, `#D4AF37` metallic gold rim light, soft `#7C3AED` violet bounce, `HemisphereLight`, and soft circular ground contact shadow disc beneath each bot (`RingGeometry` / radial gradient disc).
     * Gloss Ceramic Shell (`MeshPhysicalMaterial`: Pearl White `#F3F4F6` & Satin Obsidian `#141026` accents, `clearcoat: 1.0`, `clearcoatRoughness: 0.1`, `roughness: 0.22`).
     * Brushed Chrome / Titanium Joints (`MeshStandardMaterial`: `#94A3B8`, `metalness: 0.9`, `roughness: 0.2`).
     * Smoked Dark Visor Lens (`MeshPhysicalMaterial`: `#090714`, `clearcoat: 1.0`, `roughness: 0.06`, `metalness: 0.25`) housing glowing dual 3D Iris Rings (`TorusGeometry` + inner glowing core spheres `#38BDF8` / `#8B5CF6` / `#D4AF37` / `#F43F5E` with periodic realistic blink scaling!).
     * Chest Telemetry Reactor (vertical 4-bar LED charge strip on Sentinel, circular pulsing core ring on Aura & Vesper).
   - THREE DISTINCT 3D ROBOT ARCHETYPES WITH DIFFERENT SILHOUETTES, HEIGHTS, AND MOTION RIGS:
     * **ARCHETYPE 1: `Sentinel-X`** (Active for states `'guard' | 'passwordFocused' | 'invalidAttempt'`):
       - Proportions: Tall tactical security guardian (`scale ~1.12`), angular beveled ceramic helm with twin side chrome earpods + antenna fin, broad articulated shoulder pauldrons, sculpted torso with 4-LED charge bar, **dual-jointed upper-arm + forearm + articulated gripper hands**, and **two articulated legs with knee joints & heavy chrome-trimmed boots**.
     * **ARCHETYPE 2: `Vesper-Medic`** (Active for states `'sad' | 'hope' | 'happy' | 'welcome_back'` on recovery flow):
       - Proportions: Sleek empathetic diagnostic unit (`scale ~0.95`), smooth curved ovoid visor head with **expressive tiltable glowing LED eyebrow arcs**, slim contoured torso, lightweight articulated arms, and an **inclined rotating golden holographic halo ring** orbiting its waist/chassis (`torus` orbit).
     * **ARCHETYPE 3: `Aura-Hover`** (Active for state `'welcome'` on registration):
       - Proportions: Compact nimble friendly companion (`scale ~0.88`), oversized glossy dome head with friendly wide dark visor & bright cyan-gold dual circular glowing eyes + teal-chrome ear muffs, smooth pebble torso with circular chest LED reactor, agile articulated waving arms, and **ZERO LEGS -- tapered rounded hover-cone base with a pulsing glowing cyan/gold antigravity thruster ring floating beneath it!**
   - EXACT SMOOTH DAMPED CHOREOGRAPHY (`THREE.MathUtils.damp` + pre-allocated scratch vectors, zero per-frame allocations):
     * `'guard'`: Global `window` `pointermove` tracking smoothly damps `headGroup` (`yaw +/-0.48 rad`, `pitch +/-0.26 rad`) + subtle chest follow + sinusoidal rhythmic breathing float.
     * `'passwordFocused'`: `Sentinel-X` smoothly rotates head `-0.85 rad` away from input screen, lifts BOTH articulated upper+forearm rigs upward and inward so hands neatly **shield/cover the visor**, dims optic eyes to standby amber, and warms gold rim light for privacy confirmation.
     * `'invalidAttempt'`: Triggers recoil shake, flashes optic eyes + chest core crimson `#F43F5E`, and spawns **20-24 real 3D Floating Code/Syntax Shard Planes** (`CanvasTexture` crisply rendered badges: `'TS'`, `'SQL'`, `'JWT'`, `'401'`, `'ERR'`, `'scrypt'`, `'XOR'`, `'0xDEAD'`, `'HMAC'`) erupting radially outward in 3D space with tumble velocity, stopping and dissolving smoothly as soon as `inputPulse` increments (user begins retyping!).
     * `'sad'`: `Vesper-Medic` droops head `-0.32 rad`, arches brow down, dims ring to cool indigo blue.
     * `'hope'`: Lifts chin `+0.16 rad`, speeds up halo orbit, shifts LEDs to hopeful warm gold.
     * `'happy'`: Joyful upward thruster bounce + rotating golden sparkle orbit + wide happy crescent optics.
     * `'welcome_back'`: Confident upright salute posture + respectful head nod + bright gold-violet rim pulse.
     * `'welcome'`: `Aura-Hover` hovers continuously on smooth sine lift above glowing cyan thruster ring, tracks cursor subtly, and waves right arm warmly (`sin(t * 4.2)`).
   - STAGE CONTAINER & TELEMETRY HUD:
     * Canvas fills `w-full h-[360px] lg:h-[430px]` with `ResizeObserver` updating camera aspect & renderer size cleanly; zero `backdrop-filter` placed over the `<canvas>` itself; full WebGL geometry/material/texture/PMREM `.dispose()` on unmount.
     * Compact crisp HUD strip directly under the canvas displaying active robot archetype name (`Sentinel-X` / `Vesper-Medic` / `Aura-Hover`) and current interactive posture label in user's active locale.
3. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 5737 حرف · **بصمة المرحلة:** `4a62fd9a4c509e5e`


---

## المرحلة 12

```text
Execute PHASE 12 MANUFACTURING CATALOG only (`/login` + Enhanced `invalidAttempt` Burst).
1. Ensure `src/components/auth-3d/AuthRobotStage.tsx` passes EVERY requirement of Phase 11 (real Three.js WebGL `Sentinel-X` / `Vesper-Medic` / `Aura-Hover` meshes, `RoomEnvironment` studio lighting, global mouse tracking, `passwordFocused` two-arm eye shield turn-away, and 20+ 3D syntax-shard `invalidAttempt` burst resetting immediately when `inputPulse` increments).
2. FILE: `src/app/(auth)/login/page.tsx` (`'use client'` with `next/dynamic(() => import('@/components/auth-3d/AuthRobotStage'), { ssr: false })`):
   - BACKGROUND & LAYERING: Mount `<LivingBackground variant="neural" />` (`fixed inset-0 z-0 pointer-events-none`) behind a `relative z-10 bg-transparent` container so drifting gold+violet cursor lines visibly animate behind the glass cards!
   - BALANCED BENTO SPLIT LAYOUT (`grid grid-cols-1 lg:grid-cols-12 gap-6 items-stretch`):
     * **3D Showcase Column (`lg:col-span-7 glass-card bg-[#0F0B1E]/60 backdrop-blur-xl p-5 md:p-6 flex flex-col justify-between`)**:
       - Compact top header strip (`<BrandLogo size="sm" />` + `Quzyrix Security Stage` badge, NEVER leaving giant blank vertical space!).
       - Center: Full-height live `<AuthRobotStage state={robotState} inputPulse={inputPulse} />` (keep canvas free of overlaying blur panels).
       - Bottom: Dense 3-column Micro-Telemetry Security Grid (`Scrypt + TimingSafe`, `Encrypted HTTP-Only Session`, `Live Threat Shield`) with icons & crisp localized labels filling the card base cleanly. NEVER output raw internal cookie variable names like `quzyrix_session` in UI text!
     * **Login Form Column (`lg:col-span-5 glass-card bg-[#0F0B1E]/75 backdrop-blur-xl p-6 md:p-8 flex flex-col justify-center`)**:
       - Single crisp localized headline (using locale dictionary Sign In heading + subtle subtitle; NEVER duplicate Welcome Back headline across both card and hero).
       - Email input (`onChange` clears error & increments `inputPulse`, returning robot to `'guard'`).
       - Password input with eye show/hide toggle (`onFocus` sets robot `'passwordFocused'`, `onBlur` restores `'guard'`, `onChange` increments `inputPulse`).
       - Real `POST /api/auth/login` fetch: HTTP `401`/`400` triggers `'invalidAttempt'` 3D burst + crisp inline error alert; HTTP `200` transitions `'welcome_back'` briefly then navigates cleanly (`router.push('/account')` or `'/dashboard'`).
       - Footer links: `/recover` (`Forgot Password?`) and `/register` (`Create New Account`).
       - ZERO Next.js hydration warnings or dev issue overlay badges.
3. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 2713 حرف · **بصمة المرحلة:** `b749d6fca657e783`


---

## المرحلة 13

```text
Execute PHASE 13 MANUFACTURING CATALOG only (`/register` + `/recover`).
1. FILE: `src/app/(auth)/register/page.tsx`:
   - Dynamic import `<AuthRobotStage />` (`ssr: false`) + `<LivingBackground variant="neural" />` behind `bg-transparent relative z-10` container.
   - Balanced 12-Col Bento Split (`lg:col-span-7` left showcase stage with `<BrandLogo size="sm" />` header + `lg:col-span-5` registration form):
     * **COPY & HEADLINE HYGIENE (STRICT)**: Registration page MUST use its dedicated Join Quzyrix / Create Your Account dictionary keys (`Create Your Account`). FORBIDDEN to reuse Login `welcomeBack` copy on `/register`! FORBIDDEN to leak internal variable names like `quzyrix_session` in UI bullets!
     * Showcase stage drives `Aura-Hover` (`state="welcome"`) continuously hovering over glowing thruster ring and waving warmly; flips to `'passwordFocused'` when focusing the password field; triggers `'invalidAttempt'` on validation/API error and clears immediately on typing (`inputPulse`).
     * Bottom 3-card Member Benefits strip under the 3D canvas (`Code Vault`, `5-Step Custom Orders`, `Knowledge Companion`).
   - Form fields: Display Name, Email, Password + Strength bar + Show/Hide toggle, **Mandatory Legal Terms & Ethical Use Disclaimer checkbox** linking to `/legal/terms` and `/legal/ethical-use` (disables/blocks submit cleanly with inline validation if unchecked), submitting to `POST /api/auth/register`.
2. FILE: `src/app/(auth)/recover/page.tsx`:
   - Mount `<LivingBackground variant="neural" />` + dynamic `<AuthRobotStage />` (`ssr: false`) + `<BrandLogo size="sm" />` in balanced 12-col Bento split with zero empty voids.
   - Multi-step interactive recovery flow wired to `POST /api/auth/recover` strictly driving `Vesper-Medic` across all 4 emotional states:
     * Step 1 (Identify Account Email) -> `state="sad"`
     * Step 2 (Verification Code / Token Issued) -> `state="hope"`
     * Step 3 (Set New Secure Password, also `passwordFocused` when typing password) -> `state="happy"`
     * Step 4 (Recovery Complete & Ready to Sign In) -> `state="welcome_back"` with CTA to `/login`.
3. Verify zero runtime/hydration issues in Next.js dev overlay on `/login`, `/register`, `/recover`.
4. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 2321 حرف · **بصمة المرحلة:** `170af757a11dea2a`


---

## المرحلة 14

```text
Execute PHASE 14 MANUFACTURING CATALOG only (SEO, METADATA & CRAWLABILITY).
1. FILE: `src/lib/seo.ts`:
   - Export typed helpers `buildQuzyrixMetadata({ title, description, path, locale, type })` generating dynamic canonical URLs, `alternates.languages` (`ar`, `en`), OpenGraph (`og:title`, `og:description`, `og:type`), Twitter cards, and `robots` directives.
   - Export JSON-LD structured data builders (`buildTechArticleJsonLd`, `buildHowToJsonLd`, `buildProductJsonLd`) with strict TypeScript interfaces and clean XSS-safe serialization.
2. FILE: `src/app/sitemap.ts`:
   - Dynamically queries published `errors`, `posts`, `products`, and `pagesLayout` via `getDb()` wrapped in safe try/catch fallback so static routes (`/`, `/errors`, `/store`, `/blog`, `/community`, `/custom-systems`, `/lab`, `/legal/privacy`, `/legal/terms`) always resolve cleanly even if `DATABASE_URL` is unset at build time.
3. FILE: `src/app/robots.ts`:
   - Allows indexing of public knowledge/store routes while strictly disallowing `/dashboard`, `/dashboard/*`, `/account`, `/api/owner/*`, and `/api/account/*`.
4. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1189 حرف · **بصمة المرحلة:** `f63a2190fe6b6a0a`


---

## المرحلة 15

```text
Execute PHASE 15 MANUFACTURING CATALOG only (ERRORS ENCYCLOPEDIA + DIFFSLIDER + VAULT).
1. FILE: `src/components/shared/SmartCodeActions.tsx` (`'use client'`):
   - 4 functional toolbar actions on every code snippet (`Explain`, `Run in Lab`, `Convert Language`, `Copy` with live copied feedback): `Run in Lab` navigates cleanly to `/lab?error=<slug>` or preloads code; `Explain` opens structured inline explanation drawer; `Convert` switches display syntax tab cleanly.
2. FILE: `src/components/shared/DiffSlider.tsx` (`'use client'`):
   - Interactive draggable/pointer-tracked Before (Vulnerable / Broken) vs After (Hardened / Fixed) split comparison slider (`input[type="range"]` + pointer drag handle) with keyboard Left/Right accessibility and Royal Violet & Gold divider handle.
3. FILE: `src/components/shared/ErrorFeedbackWidget.tsx` (`'use client'`) + `src/app/api/errors/[id]/feedback/route.ts`:
   - `Did this solve your error?` interactive Yes/No vote + optional quick diagnostic note wired to `POST /api/errors/[id]/feedback` updating `helpfulCount` / feedback logs with optimistic feedback state.
4. FILE: `src/app/errors/page.tsx`:
   - Mounts `<LivingBackground variant="matrix" />` behind transparent container + translucent glass Bento filters: domain pills (all 6 domains), severity badge filter, instant keyword + Stack Trace matcher bar calling `/api/search/match-error`, responsive grid of error cards with root-cause preview & solve counter (with curated fallback seed preview if DB is empty).
5. FILE: `src/app/errors/[slug]/page.tsx`:
   - Structured diagnostic Bento detail page: Header symptom card, **Zen Reading Mode** toggle (maximizes readable column cleanly), `DiffSlider`, `SmartCodeActions`, **Smart Related Tool Link** card (explicitly labeled as related tool recommendation -- NEVER violating Search Isolation), **Save to My Code Vault** button calling `/api/account/vault` (prompting clean `/login` redirect if unauthenticated), `ErrorFeedbackWidget`, and `<script type="application/ld+json">` (`TechArticle` + `HowTo`).
6. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 2151 حرف · **بصمة المرحلة:** `d0ef2cec99554a8f`


---

## المرحلة 16

```text
Execute PHASE 16 MANUFACTURING CATALOG only (BLOG, CATEGORIES & LEGAL SHIELD).
1. FILE: `src/app/blog/page.tsx` & `src/app/blog/[slug]/page.tsx`:
   - Mount `<LivingBackground variant="neural" />`; Bilingual article index with domain/tag filter, reading-time badge, author `RoleBadge`-ready attribution, `Zen Reading Mode` toggle on article detail, clean typography (`Noto Sans Arabic` + `Inter` + monospace code blocks with copy button), and `TechArticle` JSON-LD metadata.
2. FILE: `src/app/categories/[slug]/page.tsx`:
   - Unified category explorer filtering published knowledge entries (`errors` + `posts` + `products` cleanly isolated in separate sections) by category slug with breadcrumb navigation.
3. FILE: `src/app/legal/[doc]/page.tsx`:
   - Serves `privacy`, `terms`, `cookies`, `refund`, `ethical-use` cleanly from `legal_pages` table with comprehensive default bilingual Arabic/English legal shields if DB is not yet seeded, plus print-clean / section-jump outline.
4. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1074 حرف · **بصمة المرحلة:** `6e6c8384e59869db`


---

## المرحلة 17

```text
Execute PHASE 17 MANUFACTURING CATALOG only (SMART CPM AD SLOT CONTROLLER).
1. FILE: `src/components/ads/SmartCpmAdSlot.tsx` (`'use client'` + server capability check):
   - PLACEMENT LOCK: Allowed ONLY inside `/errors/[slug]` and `/blog/[slug]` (NEVER rendered inside `/store`, `/auth`, `/account`, or `/dashboard`).
   - FREQUENCY CAP & AD-FREE PRIVILEGE: Enforce max `1` active ad slot per page render (via slot guard context/state); automatically hide external ads for authenticated Buyers (users with confirmed orders/licenses) and display a compact clean "Ad-Free Member Shield Active" badge or nothing.
   - ADBLOCK & EMPTY-SLOT FALLBACK: If `NEXT_PUBLIC_ENABLE_ADS !== 'true'`, external script fails/is blocked, or `adSlots` row is inactive, seamlessly fall back to a sleek Royal Violet & Metallic Gold internal promo banner (linking cleanly to `/custom-systems` or `/store` without broken layout height / CLS).
2. Integrate `<SmartCpmAdSlot />` cleanly into `src/app/errors/[slug]/page.tsx` and `src/app/blog/[slug]/page.tsx`.
3. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1129 حرف · **بصمة المرحلة:** `3b2f16dcca8a9a76`


---

## المرحلة 18

```text
Execute PHASE 18 MANUFACTURING CATALOG only (DIGITAL SYSTEMS STORE & VERIFICATION PASSPORT).
1. FILE: `src/components/shared/LiveVerificationPassport.tsx` (`'use client'`):
   - Cryptographic verification badge & interactive inspection card showing SHA-256 build hash, Last Automated Test Timestamp, Supported Runtime Stack badges, Security Scan Status (`0 Critical CVEs`), and Verification Certificate modal/drawer.
2. FILE: `src/app/store/page.tsx`:
   - Mount `<LivingBackground variant="aurora" />` + `<Interactive3DCard>` Single-Owner catalog (cleanly excluding any multi-vendor markup).
   - Category/Domain filter bar, OS/Stack filter (`Next.js`, `Node`, `Docker`, `Python`, `CLI`), Price tier & Bundle quick switch, each product card showing preview thumbnail/architecture diagram, verified badge, price in USD/EGP toggle, and instant View/Add-to-Cart actions (with curated default catalog items if DB is unseeded).
3. FILE: `src/app/store/[slug]/page.tsx` + `src/app/api/products/[id]/report-break/route.ts`:
   - Interactive Bento product cockpit: Video/Media Showcase player, Full Technical Changelog & Requirements tabs, `<LiveVerificationPassport />`, Add to Cart button (connected to Cart state), Save to Wishlist button, and **"Report Broken Tool / Compatibility Issue"** button + modal posting to `POST /api/products/[id]/report-break` (creating owner notification).
4. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1476 حرف · **بصمة المرحلة:** `1c3a76068d8fd4e1`


---

## المرحلة 19

```text
Execute PHASE 19 MANUFACTURING CATALOG only (COUPONS & SMART BUNDLES).
1. FILE: `src/app/api/coupons/validate/route.ts`:
   - Strict server-side validator accepting `{ code, subtotal, productIds }`: verifies `isActive`, `expiresAt > now`, `usedCount < maxUses`, minimum order threshold, and `boundUserId` (if coupon is user-bound, verifies matching authenticated `session.userId`), returning exact discount breakdown or localized failure reason.
2. Upgrade `src/app/store/page.tsx`:
   - Dedicated **Smart Bundles Bento Section** displaying curated multi-product bundles from `bundles` + `bundleItems`, clearly computing Individual Total vs Bundle Price + Exact Savings Percentage (`Save 35%`), expandable included-tools list, and 1-click "Add Bundle to Cart".
3. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 854 حرف · **بصمة المرحلة:** `fb7606fdb014e60b`


---

## المرحلة 20

```text
Execute PHASE 20 MANUFACTURING CATALOG only (PERSISTENT CART & HYBRID RESERVATION CHECKOUT).
1. FILE: `src/lib/cart-context.tsx` (`'use client'`):
   - Persistent Cart provider (`localStorage` synced safely inside `useEffect` -- zero hydration mismatch!) supporting single products + bundles, quantity adjustments, coupon preview state, and slide-over Cart Drawer triggerable from Navbar & Store.
2. FILE: `src/app/store/checkout/page.tsx` + `src/app/api/checkout/route.ts`:
   - Checkout Bento layout: Order summary card with live coupon code input calling `/api/coupons/validate`, itemized discount total, and mode indicator.
   - Server `POST /api/checkout` NEVER trusts client prices: recomputes every product/bundle price & coupon discount fresh from DB (or curated price catalog), generates unique reservation ticket `QZX-2026-XXXX` when `enable_payments === false` (returning step-by-step confirmation ticket receipt UI), or invokes typed `PaymentGatewayAdapter` abstraction when `enable_payments === true`, creating `orders` + `orderItems` + owner notification.
3. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1163 حرف · **بصمة المرحلة:** `c75dd24e5bf1cdb3`


---

## المرحلة 21

```text
Execute PHASE 21 MANUFACTURING CATALOG only (CRYPTOGRAPHIC LICENSING & WATERMARK DOWNLOADS).
1. FILE: `src/lib/licensing.ts`:
   - `generateLicenseKey(orderId, productId, userId)`: produces signed verifiable key (`QZX-LIC-XXXX-XXXX-HMAC`).
   - `injectCodeWatermark(sourceBundle, { userId, orderId, licenseKey, buyerEmail })`: embeds subtle structural cryptographic provenance comment header & deterministic metadata fingerprint into downloadable deliverables cleanly.
2. APIs:
   - `src/app/api/owner/orders/[id]/confirm/route.ts` (`POST`, strictly `requireOwner()`): atomically marks manual ticket order `paid`, generates license keys per `orderItem`, notifies buyer via `notifications`, and increments coupon usage cleanly.
   - `src/app/api/licenses/[id]/download/route.ts` (`GET`, strictly `requireMember()`): verifies license ownership & `status === 'active'`, runs `injectCodeWatermark`, logs download telemetry, and streams deliverable package cleanly.
3. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1054 حرف · **بصمة المرحلة:** `112b102782658dce`


---

## المرحلة 22

```text
Execute PHASE 22 MANUFACTURING CATALOG only (DOCKER SANDBOX CODELAB).
1. FILE: `src/lib/sandbox-client.ts` & `src/app/api/sandbox/run/route.ts`:
   - Strictly uses HTTP `fetch` with `AbortSignal.timeout(5000)` to `DOCKER_SANDBOX_URL` (NEVER `child_process`, NEVER arbitrary `eval` on Next.js server!).
   - Enforces payload size cap (`<= 32KB`), language allowlist (`typescript`, `javascript`, `python`, `sql`, `bash`), and per-IP/user sliding rate limit, returning structured `{ status, stdout, stderr, executionMs, sandboxMode: 'live' | 'offline_notice' }` cleanly when external sandbox container is offline.
2. FILE: `src/components/shared/CodeLabEmbed.tsx` (`'use client'`) & `src/app/lab/page.tsx`:
   - Dual-pane Cyber Lab IDE: Left pane monospace code editor with line numbers + language selector + Sample Presets (`TS Async Fix`, `SQL Safe Query`, `Crypto HMAC`); Right pane live stdout/stderr console + execution timer badge + Reset/Copy actions.
   - `/lab` mounts `<LivingBackground variant="matrix" />` and reads `?error=<slug>` or `?product=<slug>` query params to prefill relevant diagnostic/starter code automatically!
3. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1227 حرف · **بصمة المرحلة:** `ee8666fe622f8afd`


---

## المرحلة 23

```text
Execute PHASE 23 MANUFACTURING CATALOG only (COMMUNITY FORUM & REWARD NOMINATION).
1. FILE: `src/components/shared/RoleBadge.tsx`:
   - Displays AT MOST ONE crisp primary badge next to author names (`Founder`, `Verified Engineer`, `Top Contributor`, `Member`) styled with Royal Violet / Metallic Gold micro-border so threads never suffer badge spam.
2. FILE: `src/app/community/page.tsx` & `src/app/community/[id]/page.tsx`:
   - Index with `<LivingBackground variant="neural" />`, thread category filter, search, and "Start Technical Thread" modal/drawer with syntax-highlighted code snippet attachment box + API persistence (`POST /api/community/threads`).
   - Thread detail with nested comments/replies (`POST /api/community/threads/[id]/comments`), solution acceptance marker, and **"Nominate Helpful Solution for Reward"** button wired to `POST /api/community/threads/[id]/nominate-reward` queuing owner approval.
3. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1013 حرف · **بصمة المرحلة:** `f1b731d912c71ea2`


---

## المرحلة 24

```text
Execute PHASE 24 MANUFACTURING CATALOG only (CUSTOM ENGINEERING SYSTEMS INTAKE).
1. FILE: `src/app/custom-systems/page.tsx`:
   - Interactive System Architect configurator Bento page with `<LivingBackground variant="neural" />`:
   - Domain Category Cards (selectable visually with `<Interactive3DCard>`): `Websites & SaaS`, `Desktop & Mobile Apps`, `ERP & Accounting Systems`, `OS / CLI & Automation`, `Custom Security Tools`.
   - Structured specification intake form: Project Title, Target Platform, Budget Tier selector, Timeline urgency, Detailed Technical Brief, and Reference Stack tags.
   - Live 5-Milestone Roadmap Preview updating dynamically as user configures the system, plus clear ticket submission confirmation state linking to `/account`.
2. FILE: `src/app/api/custom-requests/route.ts`:
   - Validates input cleanly (`requireMember()` or scoped intake), saves `customRequests` row + **5 initial rows in `customRequestMilestones`** (`1. Architecture & Spec`, `2. Core Prototype`, `3. Security & DB Integration`, `4. QA & Stress Verification`, `5. Sovereign Delivery`), creates Owner Notification, and generates an `ai_drafts` technical scope draft for Owner review.
3. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1276 حرف · **بصمة المرحلة:** `9cb3445010aeaf6c`


---

## المرحلة 25

```text
Execute PHASE 25 MANUFACTURING CATALOG only (MEMBER 9-TAB ACCOUNT COCKPIT).
1. FILE: `src/app/account/page.tsx` (strictly protected by `requireMember()` / clean redirect to `/login` when unauthenticated) + `src/app/api/account/*` routes strictly scoped to `eq(..., session.userId)`:
   - Bilingual Unified Member Dashboard with responsive tabbed sidebar + `<LivingBackground variant="neural" />` and ALL 9 functional workspaces cleanly implemented (NO placeholders!):
     1) **Profile & Identity**: edit display name, bio, preferred locale, companion mode defaults.
     2) **Personal Section Toggles**: toggle home sections visibility saved to `profile.hiddenSectionsJson`.
     3) **My Code Vault (`user_code_vault`)**: search, tag, copy, open in `/lab`, or delete saved error fixes & snippets.
     4) **Custom Orders & 5-Step Milestone Tracker**: live visual 5-step progress stepper showing milestone status, deliverables, and quote approval.
     5) **Orders & Payment Status**: full history linked to store purchases.
     6) **Manual Tickets (`QZX-2026-XXXX`)**: status tracker + payment instructions drawer.
     7) **Active Licenses & Downloads**: copy license keys + trigger watermarked download `/api/licenses/[id]/download`.
     8) **Favorites & Wishlist**: quick jump/remove across saved articles, errors, and products.
     9) **Rewards, Personal Coupons & Earned Badges**: copy bound coupon codes (`boundUserId`) and inspect earned achievement badges.
2. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1562 حرف · **بصمة المرحلة:** `a76456ce1511d2cf`


---

## المرحلة 26

```text
Execute PHASE 26 MANUFACTURING CATALOG only (FEATURE-GATED AFFILIATES & DEV HIRING).
1. Build complete backend APIs + UI routes for `src/app/affiliates/page.tsx`, `src/app/api/affiliates/route.ts`, `src/app/hiring/page.tsx`, and `src/app/api/hiring/route.ts`:
   - `/affiliates`: Referral program stats, commission tier table, unique referral code generator & payout status (all scoped strictly to authenticated member).
   - `/hiring`: Verified developer task board displaying open engineering bounties (`devHiringTasks`), skill filter tags, bounty amount, and structured task application form.
2. STRICT FEATURE-FLAG GATE (OFF BY DEFAULT):
   - Both routes, API endpoints (returning clean `404` / feature-disabled JSON), and Navbar links MUST read BOTH `featureFlags` (`NEXT_PUBLIC_ENABLE_AFFILIATES`, `NEXT_PUBLIC_ENABLE_DEV_HIRING`) AND `site_settings` (`enable_affiliates`, `enable_dev_hiring`), staying completely hidden/locked (`false`) until the Owner explicitly enables them!
3. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1078 حرف · **بصمة المرحلة:** `bcff381f5f535f50`


---

## المرحلة 27

```text
Execute PHASE 27 MANUFACTURING CATALOG only (OWNER DASHBOARD SHELL & NOTIFICATION FEED).
1. FILE: `src/app/dashboard/layout.tsx` & `src/app/dashboard/page.tsx`:
   - Enforce `requireOwner()` at server layout boundary (unauthenticated/non-owner visitors cleanly redirected or `404/403` -- NEVER exposing Owner layout structure to guests!).
   - Responsive Obsidian+Gold Executive Sidebar linking cleanly to Overview (`/dashboard`), Page Builder (`/dashboard/pages`), Store & Orders (`/dashboard/store`), Knowledge & Moderation (`/dashboard/content`), Custom Systems & Rewards (`/dashboard/operations`), Platform Settings & Ads (`/dashboard/settings`), and Sovereign Core (`/dashboard/sovereign`).
   - Top Executive KPI Bento Grid (Orders Revenue/Tickets, Pending Reviews, Broken-Tool Alerts, Active Licenses, AI Draft Queue).
   - **Live Owner Notification Feed**: Actionable real-time stream surfacing (a) pending manual reservation tickets (`QZX-*`), (b) new custom engineering requests, (c) product `report-break` compatibility alerts, and (d) pending `ai_drafts` awaiting human approval, with 1-click jump links.
2. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1210 حرف · **بصمة المرحلة:** `0486182409d647ae`


---

## المرحلة 28

```text
Execute PHASE 28 MANUFACTURING CATALOG only (DYNAMIC PAGE ENGINE + DRAG-DROP BUILDER).
1. FILE: `src/app/p/[slug]/page.tsx`:
   - Server-renders published block schemas from `pages_layout.publishedSchemaJson` cleanly across 4 layout engines: `Grid`, `List`, `Carousel`, and `Bento Grid`, mounting `<LivingBackground />` and `<Interactive3DCard>` cleanly.
2. FILE: `src/components/dashboard/PageBuilderConsole.tsx` (`'use client'`) + `src/app/dashboard/pages/page.tsx` + `src/app/api/owner/pages/*`:
   - Strictly `requireOwner()`. Visual section tree editor with Drag & Drop (plus accessible Up/Down keyboard reorder buttons), Add/Edit/Duplicate/Hide block controls (Hero, Bento KPIs, Error Feed, Store Showcase, Custom Banner), layout mode selector (`Grid` | `List` | `Carousel` | `Bento Grid`), saving non-destructively into `pages_layout.draftSchemaJson`.
3. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 952 حرف · **بصمة المرحلة:** `26e1104b7c7e367f`


---

## المرحلة 29

```text
Execute PHASE 29 MANUFACTURING CATALOG only (SPLIT-SCREEN DEVICE PREVIEW & SNAPSHOT ROLLBACK).
1. FILE: `src/components/dashboard/SplitScreenPreview.tsx` (`'use client'`) + `POST /api/owner/pages/[id]/publish` + `POST /api/owner/pages/[id]/rollback`:
   - Side-by-side live Draft Editor + interactive Preview Frame inside Page Builder (`/dashboard/pages`).
   - One-click responsive viewport frame presets matching AGENTS.md: `Fold Cover (280px)`, `Mobile (390px)`, `Tablet (768px)`, `Desktop (1440px)`, and `Ultrawide / 4K (1920px+)` with zoom-to-fit scaling.
   - **"Approve & Publish"** button (`POST /api/owner/pages/[id]/publish`) atomically snapshots current `publishedSchemaJson` into `page_snapshots` before promoting `draftSchemaJson` live.
   - **Version Snapshot History & 1-Click Rollback** drawer (`POST /api/owner/pages/[id]/rollback`) restoring any prior snapshot cleanly without data loss.
2. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 999 حرف · **بصمة المرحلة:** `225fd3d660b20188`


---

## المرحلة 30

```text
Execute PHASE 30 MANUFACTURING CATALOG only (OWNER FULL CRUD, ORDERS, ADS & GLOBAL TOGGLES).
1. Build dedicated Owner sub-views under `src/app/dashboard/*` & `/api/owner/*` (ALL strictly `requireOwner()`!):
   - `/dashboard/store`: Full Products & Bundles CRUD, version/hash updates on `LiveVerificationPassport`, Coupon generator (bound-user, max-uses, expiry).
   - `/dashboard/orders`: Manual Ticket confirmation table calling `/api/owner/orders/[id]/confirm`, License revocation/audit, Broken-tool alerts triage.
   - `/dashboard/content`: Errors, Blog Posts & Community Threads moderation + Approval queue.
   - `/dashboard/operations`: Custom Requests pricing quotes + updating 5-Milestone progress statuses + Approving nominated Community Rewards (generating personal reward coupon).
   - `/dashboard/settings`: **Smart CPM Ad Slot Controller** (`ad_slots` slot ID, placement toggles, frequency cap) + **Global Platform Feature Toggles** persisting immediately to `site_settings`: `maintenance_mode`, `enable_payments`, `enable_affiliates`, `enable_dev_hiring`, `companion_enabled`, `companion_default_mode`.
2. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1209 حرف · **بصمة المرحلة:** `583f2cf85024ccdb`


---

## المرحلة 31

```text
Execute PHASE 31 MANUFACTURING CATALOG only (SPATIAL KNOWLEDGE COMPANION).
1. FILE: `src/components/companion/PublicKnowledgeCompanion.tsx` (`'use client'`):
   - Renders a compact, sleek 3D spatial micro-drone orb (CSS 3D layered metallic gold/violet ring + glossy optic core SVG/Canvas micro-glow -- strictly calm & non-intrusive) anchored unobtrusively at bottom-end corner.
   - **STRICT ON-DEMAND DEFAULT**: Starts **calm & silent** (`on_demand`) unless user toggles `auto_scan` mode ON; zero unsolicited popup speeches or nagging sound/toast interruptions!
   - Drawer panel on click: Instant Search & Error Explainers, mode switch (`on_demand` vs `auto_scan`), and Registered Member customization controls (Companion Accent Theme / Dock Corner / Quiet Mode) persisted to `profile.companionPrefsJson` via `/api/account/preferences`.
2. FILE: `src/app/api/companion/ask/route.ts` (`POST`):
   - Strictly **Read-Only Public Data** scope (`errors`, `posts`, `public categories`): NEVER reads `users/profiles` PII, `orders`, `ai_drafts`, `agent_logs`, or `telemetry_events`. Answers user diagnostic questions cleanly with cited Quzyrix internal links respecting Search Isolation.
3. Mount `<PublicKnowledgeCompanion />` in public layout (hidden automatically on `/dashboard/*` and when `site_settings.companion_enabled === false`).
4. Run `npx tsc --noEmit` only if needed (outer runner executes lint, build, and smoke test).
```

**طول النص:** 1427 حرف · **بصمة المرحلة:** `7123c5107b92a7bd`


---

## المرحلة 32

```text
Execute PHASE 32 MANUFACTURING CATALOG only (OWNER SOVEREIGN CORE & AGENT FACTORY).
1. FILE: `src/lib/sovereign/agent-orchestrator.ts`:
   - Strictly server-side Owner workflow coordinator managing `ai_drafts` & `agent_logs`: generating candidate Error Encyclopedia entries, Blog outlines, or Custom Request technical scopes into `ai_drafts` (`status = 'pending_approval'`), NEVER auto-publishing directly without Owner Quality Gate approval!
2. FILE: `src/app/dashboard/sovereign/page.tsx` & `src/components/dashboard/OwnerSovereignConsole.tsx`:
   - Strictly protected by `requireOwner()` at BOTH page/layout and `/api/owner/sovereign/*` API boundaries -- completely invisible (`404`/hidden) to guests & regular members!
   - **360-Degree Live Telemetry Cockpit**: Conversion health, Search hit/miss gaps (unmatched Stack Traces requesting new Error articles), Latency & Sandbox utilization cards.
   - **Agent Factory Pipeline Monitor**: Live table/timeline of `agent_logs` runs with trigger button ("Generate Draft From Top Unmatched Stack Trace").
   - **Zero-Error Quality Gates Approval Queue (`ai_drafts`)**: Side-by-side draft reviewer letting Owner Edit, Run Schema/Quality Validation Check, **Approve & Publish** (moving draft into live `errors` / `posts` table), or Reject cleanly.
3. Run `npx tsc --noEmit` only if needed (outer runner executes lint, `npm run build`, and full final 6-layer verification).
```

**طول النص:** 1418 حرف · **بصمة المرحلة:** `b041c77e6cdc03ef`
