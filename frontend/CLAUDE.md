# Frontend: copy the demo exactly

- Copy the demo's markup and Tailwind classes as they are. Don't redesign or "improve".
- Tailwind **3.4.16** and Lucide **0.460.0**, the demo's versions: newer ones change how it looks.
- Per screen: `tools/map demo <file> <block>` (from STATUS.md) → React component → wire to the real API.
- Repeated pieces (tile, badge, table, modal, toast, switch, button) go in `src/ui/` once.
- Not copied: "Demo login" boxes, "Demo data" panel, role switcher, "Simulate" buttons, sample data.
- Brand colours come from the tenant theme's CSS variables; the demo's teal is the default.
- Every screen also has loading, empty, error and no-permission states, in the demo's style.
- No demo screen for something? Build it from `src/ui/` and say so in the step report.
- Module folders: `src/modules/<module>`, lazy-loaded, inside an error boundary.

## Screen check
No browser automation. Before reporting, compare the React markup with the demo block: same classes,
icons, text, and the same behaviour for every button. Then list the demo page and React page for the
user to open side by side: 1440 and 390 px wide, light and dark.
