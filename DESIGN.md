# DESIGN.md — Olhy Gateway

**English** · [Português](DESIGN.pt-BR.md)

Product and built-in admin console design document. Applies to any visual change
in the console (`internal/admin/web`) and to the gateway's operating experience.

## 1. Principles

1. **Operations before aesthetics.** The console exists to answer "what is live,
   what failed and what do I change now". Nothing competes with those answers.
2. **Subtraction first.** Before adding a card, chart or animation, look for what
   to remove. A better operations screen has fewer elements.
3. **Real data or nothing.** No fictional metric, testimonial, customer logo or
   decorative chart. If there is no data, show an empty state with the possible
   action.
4. **One accent colour.** The configurable colour (`ui.accent`) marks priority,
   primary action and selection. It is not decoration.
5. **Security is visual too.** The console must not suggest something is secure
   when it is not: tokens are never echoed back, secrets appear masked,
   destructive actions require confirmation.
6. **Portuguese and English.** The console ships in Brazilian Portuguese; keep
   copy short and easy to translate.

## 2. Audience and tasks

| Audience | Main task |
|---|---|
| Platform engineering | Check traffic health, find the error and fix configuration |
| Support / on-call | Identify which route/service failed and since when |
| Product development | Confirm their route is public/private with the right plugins |

Tasks, by frequency:

1. See the overview: routes, services, healthy targets, requests, recent errors.
2. Investigate an error: status, route, service, target, request id, headers.
3. Create or edit a route, service or consumer through a guided form; validate
   before applying.
4. Understand how consumers, routes, services and targets connect.
5. Edit/apply the full configuration safely (validate before applying).
6. Adjust appearance (title, logo, colour) when the gateway serves more than one
   brand or team.
7. Rotate the admin token.

## 3. Information architecture

Collapsible sidebar, one section at a time:

1. **Overview** — health, counters and latest errors.
2. **Routes** — route, path, methods, visibility, service, effective plugins and
   row actions (edit, delete).
3. **Services** — service, upstream/URL, timeouts, retries and row actions.
4. **Upstreams** — algorithm, targets, health and ejection.
5. **Consumers** — username, custom id, registered credentials (keys and usernames
   only; secrets are write-only) and row actions.
6. **Plugins** — available and in use, by scope.
7. **Errors** — telemetry with filters.
8. **Topology** — request path graph: consumers → routes → services → upstreams →
   targets, with health state.
9. **Configuration** — full YAML, validate, apply, reload, export.
10. **Appearance** — title, logo and accent colour.

Outside navigation: login, connection/version indicator and sign-out.

## 4. Layout

- Fixed-width sidebar on desktop with an explicit expand/collapse control; the
  preference is stored locally. Collapsed mode keeps icons with native tooltips.
  On narrow screens it becomes a top bar with horizontally scrollable navigation
  (no hidden drawer).
- Content in a single column, maximum width comfortable for table reading.
- Page header: title, one line of context and at most one primary action.
- Tables follow the product pattern: discreet header, 1 px row separators,
  numbers right-aligned, pagination when needed, and a final actions column.
- Empty tables show the action that resolves them ("No routes" + "Create route").
- Forms grouped by subject, label above the field, short help only when the field
  is not obvious.
- Topology uses the available width and keeps a text list of every connection for
  screen readers and for narrow screens. Below 640 px the text list starts open
  and the canvas is an overview; the readable version is never hidden.

## 5. Tokens

Defined in `internal/admin/web/styles.css` as CSS variables. The theme is light,
neutral and low noise.

| Token | Use |
|---|---|
| `--bg` | application background |
| `--surface` / `--surface-2` | cards, tables, sidebar / inset surfaces |
| `--line` / `--line-strong` | separators / control outlines |
| `--ink` / `--ink-2` / `--ink-3` | primary / secondary / muted text |
| `--accent` | configurable brand colour; primary action, selection and focus |
| `--ok` / `--warn` / `--danger` | health state and severity |
| `--radius` / `--radius-sm` | the only two radii in the scale |
| `--shadow` | the single elevation used by cards and dialogs |

Rules:

- The accent colour comes from `ui.accent` and is applied to `--accent` via
  `document.documentElement.style.setProperty`. Never hardcode the colour in a
  component.
- `--danger` only for error/destructive; `--ok` only for healthy; `--warn` only
  for degraded or attention.
- One radius, one subtle shadow. No `border-radius: 9999px` on cards/inputs.
- Minimum AA contrast (4.5:1 for normal text).

## 6. Typography

- System font stack (`Segoe UI`, `system-ui`, `Roboto`, `Helvetica Neue`), no
  external webfont — the console must open offline and without a CDN.
- Short scale: page title, section title, body, label, caption.
- Table numbers use `font-variant-numeric: tabular-nums`.
- Technical text (YAML, headers, IDs) uses the system monospace font.

## 7. Components

- **Primary button**: `--accent` background, light text, one action per screen.
- **Secondary button**: `--border` outline, transparent background.
- **Destructive action**: `--danger` outline/colour, always with confirmation.
- **Field**: `--border` border, visible `--accent` focus ring, error below the field
  with `aria-invalid`.
- **State badge**: healthy, degraded, down, public, private. Short text, no emoji.
- **Table**: empty state with the action that resolves it (e.g. "No routes" +
  "Create route").
- **Toast**: discreet confirmation of a completed action; action errors appear in
  context, not only in a toast.
- **Dialog**: used for confirmations, token rotation and resource forms. Native
  `<dialog>` with trapped focus, ESC, an explicit close button and focus returned
  to the trigger. Never `window.alert/confirm/prompt`.
- **Form dialog**: a field list rendered from the same schema as the backend; each
  field shows its own error, the submit button disables while saving, and a
  server-side validation error stays in the dialog.
- **Topology node**: a compact pill with a label and, for targets, a health dot.
  Edges follow the request direction. Drag to rearrange, wheel or buttons to zoom,
  "Fit" to frame everything, and a text list as the accessible equivalent. On
  narrow screens the text list opens by default and the canvas keeps the overview.

## 8. Required states

Every screen that loads API data covers:

1. **Loading** — skeleton or short text; no spinner spinning forever.
2. **Empty** — explains what is missing and which action resolves it.
3. **Error** — what failed and how to retry; never swallow an error.
4. **Success** — data is visible and actions confirm with feedback.
5. **Worst-case content** — long route name, service with 12 plugins, 3-digit
   status, 32-character request id, table at 390 px wide, a dialog taller than the
   viewport, a long unbreakable URL.
6. **Busy form** — the submit button is disabled while the request is in flight and
   the dialog stays open with the error if validation fails.

## 9. Motion

Default: **do not animate**. Motion only when it has a function:

- loading feedback (discreet indicator);
- field focus transition;
- dialog open/close with short duration and `ease-out`.

Forbidden: section entrance animation, parallax, shimmer, decorative pulse,
hover on everything, `float`. Respect `prefers-reduced-motion`.

## 10. Accessibility

- Keyboard navigation across sidebar, tables, forms and dialogs.
- Visible focus on all controls.
- Label associated with the field; error announced with `role="alert"`.
- AA contrast; state never conveyed by colour alone (badges have text).
- Semantic HTML (`nav`, `main`, `table`, `th scope`), no clickable `div`.

## 11. Content

- Short page title; context in one line.
- Error: what happened, what to do, without blaming the user.
- Action: verb in the imperative ("Apply", "Rotate token").
- Secrets never appear; if they must be shown once (rotated token), warn that they
  will not be displayed again.

## 12. Forbidden patterns

- Gradient, glow, orb, glassmorphism, coloured shadow.
- Emoji as icon, illustration or structure.
- Decorative icon without meaning.
- Card inside card inside card.
- Chart without real data.
- Hardcoded colour outside the tokens.
- `window.alert/confirm/prompt`.
- Untranslated mixed-language copy in the interface.

## 13. Finish gate

Before considering the console done:

- [ ] One accent colour, coming from `ui.accent`.
- [ ] One radius from the scale; zero `9999px` on containers.
- [ ] Zero emoji, zero gradient without a brand reason.
- [ ] Every control has an action; every data point has loading/empty/error.
- [ ] Zero `window.alert/confirm/prompt`; every confirmation and form is a dialog.
- [ ] Routes, services and consumers can be created, edited and deleted from the
      console without editing YAML.
- [ ] Topology renders the live configuration and opens at 390 px.
- [ ] All secrets masked and the token never echoed.
- [ ] Full keyboard navigation and visible focus.
- [ ] Tested at 390 px, 768 px and 1280 px.
- [ ] Explicitly state what was not tested.
