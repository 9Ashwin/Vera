// Internal ops/debug tools (retrieval lab, diagnostic exports) are hidden from the
// regular user interface by default. Enable them locally with VITE_ENABLE_OPS_TOOLS=1
// (e.g. `VITE_ENABLE_OPS_TOOLS=1 pnpm dev`).
export const OPS_TOOLS_ENABLED = import.meta.env.VITE_ENABLE_OPS_TOOLS === '1'
