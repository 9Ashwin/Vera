# `@vera/ui` Design System

A calm, monochrome, frosted-glass React 19 + Tailwind CSS v4 component library powering both Vera Operator Desk and Vera Customer Portal.

## Design Principles

1. **Zero-Chroma Calm Chrome**: Neutral surfaces (`#FFFFFF`, `#FAFAFA`, `#F4F4F5`) with hairline borders (`rgba(24, 24, 27, 0.08)`) so conversation content, order cards, and status signals stand out without visual noise.
2. **Sparsely Applied Semantic Color**: Indigo (`#4F46E5`) for primary brand accent; emerald, amber, rose, and blue reserved strictly for status dots, alerts, and approval outcomes.
3. **Frosted Floating Layers**: Popovers, dropdowns, dialogs, and the `⌘K` Command Palette share `.vera-glass-popover` / `.vera-glass-dialog` / `.vera-backdrop` tokens with unified `Escape` and outside-click dismissal.
4. **Density & Accessibility First**: Built-in `[data-density="compact"]` CSS token scaling, keyboard navigation (`↑↓`, `↵`, `Esc`), and semantic ARIA attributes (`role="dialog"`, `role="switch"`, `role="tablist"`, `role="menu"`).
5. **Language-Agnostic Primitives**: All interactive labels default to neutral English and accept props so host apps supply localized copy via `@/i18n`.

## Package Structure

```
packages/ui/
├── package.json            # Exports ".", "./tokens.css", "./components", "./hooks"
├── tsconfig.json
└── src/
    ├── index.ts            # Main barrel export
    ├── cn.ts               # cn() Tailwind class merger + formatTime()
    ├── tokens.css          # Surface, border, ink, glass, motion, and density tokens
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
