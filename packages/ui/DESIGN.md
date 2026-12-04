# `@vera/ui` Design System

A T3 Code-inspired open-canvas, frosted-glass React 19 + Tailwind CSS v4 design system powering both **Vera Operator Desk** and **Vera Customer Portal** with first-class **Light** and **True-Black OLED Dark** themes.

## Design Principles

1. **T3 Code Open-Canvas & Dual-Theme Precision**:
   - **Light Mode (`:root`)**: Zinc-25 open canvas (`--background: oklch(99.2% 0 0)`), crisp white cards (`#FFFFFF`), Zinc-50 sidebar (`#FAFAFA`), hairline borders (`#E4E4E7`), and Royal Indigo primary accent (`--primary: oklch(0.488 0.217 264)` / `#4355E8`).
   - **True-Black OLED Dark Mode (`html.dark`)**: True-black canvas (`--background: #000000`), elevated obsidian surfaces (`--sidebar: #0F0F10`, `--card: color-mix(in srgb, #0a0a0a 97%, #ffffff)`), subtle white hairline borders (`rgba(255, 255, 255, 0.08)`), and lifted Royal Indigo accent (`--primary: oklch(0.571 0.21 264)` / `#5B6EF5`).
2. **Sparsely Applied Semantic Color**: Royal Indigo is reserved for primary actions, active navigation focus, and links; emerald (`--success`), amber (`--warning`), and red (`--error`) are strictly scoped to status dots, SLA alerts, approval states, and destructive confirmations.
3. **Open-Canvas Prose & Compact Tool Traces**: Assistant replies flow directly on the canvas (`--chat-content-max-width: 46rem`) without heavy chat bubbles, while visitor turns use a quiet neutral surface (`--message-surface`). Live and completed tool executions render as compact `WorkLogRow` traces rather than noisy multi-box accordions.
4. **Signature Frosted Glass & Scroll Utilities**:
   - `.surface-glass`: Translucent blurred sticky topbars (`--glass-blur: 12px` light / `16px` dark, `--glass-opacity: 82%`).
   - `.composer-glass`: Floating frosted message composer with hairline rim, elevated shadow (`--shadow-composer`), and subtle top specular highlight in dark mode.
   - `.topbar-scroll-fade`: Multi-stop CSS mask smoothly feathering scrollable message feeds beneath sticky topbars without clipping the scrollbar.
   - `.live-tool-shine`: Subtle moving text shimmer (`@keyframes live-tool-shine`, disabled under `prefers-reduced-motion: reduce`) indicating active streaming or tool calls.
   - `.vera-glass-popover` / `.vera-glass-dialog` / `.vera-backdrop`: Unified frosted floating layers for popovers, dropdowns, dialogs, and the `⌘K` Command Palette with `Escape` and outside-click dismissal.
5. **Brand Identity, Density & Accessibility**:
   - Luminous Firefly-class Vera V squircle icon (`web/public/icons/vera-icon.png`) paired with clean system sans (`--vera-font-sans`) and monospace (`--vera-font-mono`) typography.
   - Built-in `[data-density="compact"]` token scaling, keyboard navigation (`↑↓`, `↵`, `Esc`), `prefers-reduced-motion` safety, and semantic ARIA attributes (`role="dialog"`, `role="switch"`, `role="tablist"`, `role="menu"`).
6. **Language-Agnostic Primitives**: All interactive labels default to neutral English and accept props so host apps supply localized copy via `@/i18n`.

## Core Semantic Tokens (`src/tokens.css`)

| Category | Key Tokens | Light Value | True-Black Dark Value |
| --- | --- | --- | --- |
| **Canvas & Chrome** | `--background`, `--card`, `--sidebar` | `oklch(99.2% 0 0)`, `#ffffff`, `#fafafa` | `#000000`, `color-mix(#0a0a0a 97%, #fff)`, `#0f0f10` |
| **Borders & Ink** | `--border`, `--foreground`, `--muted-foreground` | `#e4e4e7`, `#18181b`, `#71717a` | `rgba(255,255,255,0.08)`, `#f5f5f5`, `#a1a1aa` |
| **Brand Accent** | `--primary`, `--primary-hex`, `--ring` | `oklch(0.488 0.217 264)`, `#4355e8` | `oklch(0.571 0.21 264)`, `#5b6ef5` |
| **Conversation** | `--message-surface`, `--chat-content-max-width` | `color-mix(#e4e4e7 55%, #f4f4f5)`, `46rem` | `color-mix(#0a0a0a 92%, #fff)`, `46rem` |
| **Glass & Motion** | `--glass-blur`, `--vera-motion-fast`, `--vera-motion-ease` | `12px`, `140ms`, `cubic-bezier(0.32, 0.72, 0, 1)` | `16px`, `140ms`, `cubic-bezier(0.32, 0.72, 0, 1)` |

> Legacy `--vera-*` CSS custom properties remain mapped to the T3 Code semantic tokens inside `src/tokens.css` so shared primitives stay consistent across themes.

## Package Structure

```
packages/ui/
├── package.json            # Exports ".", "./tokens.css", "./components", "./hooks"
├── tsconfig.json
└── src/
    ├── index.ts            # Main barrel export
    ├── cn.ts               # cn() Tailwind class merger + formatTime()
    ├── tokens.css          # T3 Code Light & True-Black Dark tokens, glass & shimmer utilities, density scale
    ├── hooks/
    │   ├── useEscapeKey.ts
    │   ├── useClickOutside.ts
    │   ├── useHotkeys.ts
    │   └── useCopyToClipboard.ts
    └── components/
        ├── Accordion.tsx        # Accordion, Collapsible
        ├── Alert.tsx            # Alert, CalloutBanner
        ├── Avatar.tsx           # UserAvatar, PRESET_AVATARS
        ├── Badge.tsx            # Badge, StatusDot, Kbd
        ├── Breadcrumb.tsx       # Breadcrumb
        ├── Button.tsx           # Button, IconButton, ButtonGroup, CopyButton
        ├── Card.tsx             # Card, CardHeader, CardContent, CardFooter, ActionCard
        ├── Checkbox.tsx         # Checkbox, RadioGroup
        ├── CodePanel.tsx        # CodePanel
        ├── CommandPalette.tsx   # CommandPalette (⌘K)
        ├── ConfirmDialog.tsx    # ConfirmDialog
        ├── DataTable.tsx        # Table, TableHead, TableBody, TableRow, TableHeaderCell, TableCell
        ├── Dialog.tsx           # ModalDialog, FormDialogShell
        ├── Drawer.tsx           # Drawer, Sheet
        ├── DropdownMenu.tsx     # DropdownMenu
        ├── EmptyState.tsx       # EmptyState, PanePlaceholder
        ├── Field.tsx            # Field, Label
        ├── Input.tsx            # Input, SearchInput, Textarea, NativeSelect, TagsInput
        ├── Layout.tsx           # PageHeader, SectionBlock, SettingsGroup, SettingsRow, Separator
        ├── Pagination.tsx       # Pagination
        ├── Popover.tsx          # PopoverPanel
        ├── Progress.tsx         # Progress, Spinner, InlineLoadingRow, Skeleton
        ├── Switch.tsx           # Switch, Toggle
        ├── Tabs.tsx             # UnderlineTabs, SegmentedControl
        ├── Toast.tsx            # FloatingToast
        └── Tooltip.tsx          # Tooltip, InfoHint
```
