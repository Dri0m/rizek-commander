# Rizek styling

[`tokens.css`](tokens.css) is the source of truth for the current light appearance: named colors, font stacks, the two recurring text sizes, and shared shadows. Use its role names when discussing or changing visuals.

## Naming and use

A token describes **what a value paints**, not the value's hex spelling. For example, `--rz-file-selected-text` is marked-file text; `--rz-file-cursor-bg` is the keyboard cursor surface. They represent independent states and can appear together.

| Role                   | Token(s)                                                                | Used for                                        |
| ---------------------- | ----------------------------------------------------------------------- | ----------------------------------------------- |
| App chrome             | `--rz-surface-chrome`                                                   | Shell, toolbars, command bar, ordinary buttons  |
| Data surface           | `--rz-surface-content`                                                  | File lists, text fields, menus, window contents |
| Dialog / inset surface | `--rz-surface-dialog`, `--rz-surface-inset`                             | Window chrome and inset custom selectors        |
| General text           | `--rz-text-primary`, `--rz-text-secondary`, `--rz-text-disabled`        | Main, secondary and disabled labels             |
| Focus                  | `--rz-focus-ring`, `--rz-window-active-border`                          | Control outline and focused window frame        |
| Menu choice            | `--rz-menu-active-bg`, `--rz-text-on-accent`                            | Active custom menu option                       |
| File cursor            | `--rz-file-cursor-bg`, `--rz-file-cursor-border`                        | Focused row in the active panel                 |
| Marked file            | `--rz-file-selected-text`                                               | Red text for operation selection                |
| Hidden file            | `--rz-file-hidden-text`                                                 | Hidden entries and associated hints             |
| Main command           | `--rz-command-hover-*`, `--rz-command-active-*`                         | Hover / pressed toolbar and bottom commands     |
| Borders / bevels       | `--rz-border-control`, `--rz-border-inset`, `--rz-border-bevel-light`   | Ordinary border and inset selector edges        |
| Progress               | `--rz-progress-fill`, `--rz-border-progress`                            | Total and worker progress tracks                |
| Semantic status        | `--rz-status-error-*`, `--rz-status-warning-*`, `--rz-status-success-*` | Inline status text, panels and borders          |
| Task results           | `--rz-task-error-*`, `--rz-task-warning-*`, `--rz-task-success-*`       | Minimized operation result buttons              |
| Image canvas           | `--rz-image-*`                                                          | Dark image view, messages and focus ring        |
| Preferences            | `--rz-preferences-*`                                                    | Sidebar, selection and custom scrollbar         |

Keep roles separate when their meanings differ, even if they currently share the same value. For example, white foreground text and white data surfaces have different theme requirements. `transparent`, `currentColor`, inherited colors and native browser control painting remain valid; they are not palette entries. Native window / Dock drawing, external file icons, emoji and image pixels are outside CSS tokens.

```css
.example-status {
  color: var(--rz-status-error-text);
  background: var(--rz-status-error-bg);
}
```

Stylelint rejects hex, named colors and concrete color functions outside `tokens.css`, in both CSS files and Svelte style blocks. Add a token there for a genuinely new role. Avoid new `style="color: …"` values in markup or inline color assignment from TypeScript.

## Typography and geometry

| Token                    | Current stack or size                                           |
| ------------------------ | --------------------------------------------------------------- |
| `--rz-font-body`         | Arial, Helvetica, sans-serif                                    |
| `--rz-font-list`         | Segoe UI, bundled Selawik, Arial, Helvetica, sans-serif         |
| `--rz-font-viewer`       | Courier New, Courier, monospace                                 |
| `--rz-font-metadata`     | ui-monospace, SFMono-Regular, Menlo, Consolas, monospace        |
| `--rz-font-fingerprint`  | ui-monospace, SFMono-Regular, Menlo, monospace                  |
| `--rz-font-token`        | Consolas, monospace                                             |
| `--rz-font-symbol`       | Apple Color Emoji, Segoe UI Emoji, Noto Color Emoji, sans-serif |
| `--rz-font-size-body`    | 12px                                                            |
| `--rz-font-size-caption` | 11px                                                            |

The existing stacks remain distinct to preserve measured text layout. Other component-specific font sizes, line heights, padding, row heights, hit targets and radii remain at their owners. They are layout contracts, not free theme settings: virtual tables and viewer rows also have matching TypeScript geometry. Font or density changes require their own layout validation.

## Stylesheet ownership and cascade

[`../style.css`](../style.css) is the import entry point. Import order preserves the established cascade; in particular, command variants stay last. Shared rules keep the existing selectors and specificity. Do not reorder imports as cosmetic cleanup.

| File               | Responsibility                                                        |
| ------------------ | --------------------------------------------------------------------- |
| `tokens.css`       | Named light appearance values and shared shadows                      |
| `controls.css`     | Shared selectors, menus/options, text inputs and progress primitives  |
| `base.css`         | Bundled font faces, document, native titlebar inset, generic controls |
| `shell.css`        | Shell, toolbar and panel grid                                         |
| `windows.css`      | Floating window chrome, resize targets and attention animation        |
| `viewer.css`       | Text/hex viewer and its controls                                      |
| `dialogs.css`      | Messages, create-directory and group-selection dialogs                |
| `operations.css`   | Copy/move/delete controls, prompts, progress and column configuration |
| `lists.css`        | Audit, favorites, open-with and SFTP list/configuration windows       |
| `navigation.css`   | Taskbar, volumes, custom context menus, path bar and CSS icons        |
| `files.css`        | File headers/rows, thumbnail tiles and status bars                    |
| `multi-rename.css` | Multi-rename controls and preview                                     |
| `commands.css`     | Final command button variants and global notifications                |

Component-local Svelte styles remain local and consume the same tokens. A shared rule belongs in `controls.css` only when at least two existing controls need it; control-specific sizing and state rules stay with their owners.

## Validation

Run `npm run stylelint`, `npm run check`, `npm run lint`, `npm test`, `npm run format:check`, `npm run build` in `frontend`. Broad CSS changes also need the normal repository sandbox E2E suite (`npm run test:e2e`).
