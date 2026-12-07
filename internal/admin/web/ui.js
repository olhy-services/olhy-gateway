/* Dialog, confirmation and form primitives for the admin console.
 * Everything here builds DOM nodes instead of HTML strings so values are never
 * interpreted as markup. No window.alert/confirm/prompt is used anywhere. */

const FOCUSABLE =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

export function escapeHtml(value) {
  return String(value ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

let dialogSeq = 0;

/**
 * Opens a modal dialog and returns handles for its slots.
 * The caller owns the body/footer content.
 */
export function openDialog(options) {
  const { title, description = "", size = "md", closeOnBackdrop = false, onClose } = options || {};
  const id = `dialog-${++dialogSeq}`;
  const dialog = document.createElement("dialog");
  dialog.className = `modal modal-${size}`;
  dialog.setAttribute("aria-labelledby", `${id}-title`);
  if (description) dialog.setAttribute("aria-describedby", `${id}-desc`);
  dialog.innerHTML = `
    <div class="modal-card">
      <header class="modal-head">
        <div class="modal-heading">
          <h2 id="${id}-title">${escapeHtml(title)}</h2>
          ${description ? `<p class="modal-desc" id="${id}-desc">${escapeHtml(description)}</p>` : ""}
        </div>
        <button class="icon-btn" type="button" data-modal-close aria-label="Fechar">
          <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg>
        </button>
      </header>
      <div class="modal-body"></div>
      <footer class="modal-foot"></footer>
    </div>`;

  const body = dialog.querySelector(".modal-body");
  const footer = dialog.querySelector(".modal-foot");
  let closed = false;

  const close = (value) => {
    if (closed) return;
    closed = true;
    if (dialog.open) dialog.close(value);
    dialog.remove();
    if (typeof onClose === "function") onClose(value);
  };

  dialog.querySelector("[data-modal-close]").addEventListener("click", () => close());
  dialog.addEventListener("cancel", (event) => {
    event.preventDefault();
    close();
  });
  if (closeOnBackdrop) {
    dialog.addEventListener("click", (event) => {
      if (event.target === dialog) close();
    });
  }
  dialog.addEventListener("keydown", (event) => {
    if (event.key !== "Tab") return;
    const items = Array.from(dialog.querySelectorAll(FOCUSABLE)).filter((el) => el.offsetParent !== null);
    if (!items.length) return;
    const first = items[0];
    const last = items[items.length - 1];
    if (event.shiftKey && document.activeElement === first) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && document.activeElement === last) {
      event.preventDefault();
      first.focus();
    }
  });

  document.body.append(dialog);
  dialog.showModal();

  return { dialog, body, footer, close };
}

export function makeButton(label, className, onClick) {
  const button = document.createElement("button");
  button.type = "button";
  button.className = className;
  button.textContent = label;
  if (onClick) button.addEventListener("click", onClick);
  return button;
}

/** Destructive (or not) confirmation rendered in the console's own dialog. */
export function confirmDialog(options) {
  const {
    title,
    message,
    confirmLabel = "Confirmar",
    cancelLabel = "Cancelar",
    danger = false,
  } = options;

  return new Promise((resolve) => {
    let settled = false;
    const settle = (value) => {
      if (settled) return;
      settled = true;
      resolve(value);
    };
    const ref = openDialog({ title, size: "sm", onClose: () => settle(false) });
    const text = document.createElement("p");
    text.className = "modal-message";
    text.textContent = message;
    ref.body.append(text);

    const cancel = makeButton(cancelLabel, "btn", () => {
      settle(false);
      ref.close();
    });
    const confirm = makeButton(confirmLabel, danger ? "btn btn-danger" : "btn btn-primary", () => {
      settle(true);
      ref.close();
    });
    ref.footer.append(cancel, confirm);
    cancel.focus();
  });
}

/** Simple informational dialog with one closing action. */
export function infoDialog(options) {
  const { title, message, actionLabel = "Fechar" } = options;
  const ref = openDialog({ title, size: "sm" });
  const text = document.createElement("p");
  text.className = "modal-message";
  text.textContent = message;
  ref.body.append(text);
  const action = makeButton(actionLabel, "btn btn-primary", () => ref.close());
  ref.footer.append(action);
  action.focus();
  return ref;
}

function fieldId(name) {
  return `field-${name.replace(/[^a-zA-Z0-9_-]/g, "-")}`;
}

function buildField(field, values) {
  const wrap = document.createElement("div");
  wrap.className = `field-block${field.width === "half" ? " half" : " full"}`;
  const id = fieldId(field.name);
  const errorId = `${id}-error`;
  const helpId = `${id}-help`;

  if (field.type === "checkbox") {
    const label = document.createElement("label");
    label.className = "check";
    label.htmlFor = id;
    const input = document.createElement("input");
    input.type = "checkbox";
    input.id = id;
    input.checked = Boolean(field.value);
    input.dataset.field = field.name;
    input.dataset.type = "checkbox";
    input.setAttribute("aria-describedby", field.help ? `${errorId} ${helpId}` : errorId);
    label.append(input, document.createTextNode(field.label));
    wrap.append(label);
    if (field.help) wrap.append(helpText(field.help, helpId));
    wrap.append(errorText(errorId));
    return wrap;
  }

  if (field.type === "checks") {
    const group = document.createElement("fieldset");
    group.className = "field-group";
    const legend = document.createElement("legend");
    legend.textContent = field.label;
    group.append(legend);
    const row = document.createElement("div");
    row.className = "check-row";
    for (const option of field.options || []) {
      const label = document.createElement("label");
      label.className = "check";
      const input = document.createElement("input");
      input.type = "checkbox";
      input.value = option.value;
      input.checked = (field.value || []).includes(option.value);
      input.dataset.field = field.name;
      input.dataset.type = "checks";
      input.dataset.value = option.value;
      label.append(input, document.createTextNode(option.label));
      row.append(label);
    }
    group.append(row);
    if (field.help) group.append(helpText(field.help, helpId));
    group.append(errorText(errorId));
    wrap.append(group);
    return wrap;
  }

  const label = document.createElement("label");
  label.className = "field-label";
  label.htmlFor = id;
  label.textContent = field.label;
  if (field.required) {
    const mark = document.createElement("span");
    mark.className = "field-required";
    mark.textContent = "obrigatório";
    label.append(mark);
  }
  wrap.append(label);

  let input;
  if (field.type === "select") {
    input = document.createElement("select");
    for (const option of field.options || []) {
      const node = document.createElement("option");
      node.value = option.value;
      node.textContent = option.label;
      input.append(node);
    }
    input.value = field.value ?? "";
  } else if (field.type === "textarea") {
    input = document.createElement("textarea");
    input.rows = field.rows || 3;
    input.value = field.value ?? "";
    if (field.monospace) input.className = "mono";
  } else {
    input = document.createElement("input");
    input.type = field.type || "text";
    if (field.type === "number") {
      input.min = field.min ?? "";
      input.max = field.max ?? "";
      input.step = field.step ?? "1";
    }
    input.value = field.value ?? "";
    if (field.monospace) input.className = "mono";
  }
  input.id = id;
  input.name = field.name;
  input.dataset.field = field.name;
  input.dataset.type = field.type || "text";
  if (field.placeholder) input.placeholder = field.placeholder;
  if (field.autocomplete === false) input.autocomplete = "off";
  if (field.required) input.setAttribute("aria-required", "true");
  if (field.inputmode) input.inputMode = field.inputmode;
  input.setAttribute("aria-describedby", field.help ? `${errorId} ${helpId}` : errorId);
  wrap.append(input);
  if (field.help) wrap.append(helpText(field.help, helpId));
  wrap.append(errorText(errorId));
  return wrap;
}

function helpText(text, id) {
  const help = document.createElement("p");
  help.className = "field-help";
  if (id) help.id = id;
  help.textContent = text;
  return help;
}

function errorText(id) {
  const error = document.createElement("p");
  error.className = "field-error is-hidden";
  error.id = id;
  return error;
}

function readFieldValue(container, field) {
  if (field.type === "checks") {
    return Array.from(container.querySelectorAll(`input[data-field="${CSS.escape(field.name)}"]:checked`)).map(
      (input) => input.value,
    );
  }
  const input = container.querySelector(`[data-field="${CSS.escape(field.name)}"]`);
  if (!input) return field.type === "checkbox" ? false : "";
  if (field.type === "checkbox") return input.checked;
  return input.value.trim();
}

function setFieldError(container, name, message) {
  const input = container.querySelector(`[data-field="${CSS.escape(name)}"]`);
  const error = container.querySelector(`#${CSS.escape(fieldId(name))}-error`);
  if (input) input.setAttribute("aria-invalid", message ? "true" : "false");
  if (!error) return;
  error.textContent = message || "";
  error.classList.toggle("is-hidden", !message);
}

/**
 * Form dialog driven by a field list. Values are collected before calling
 * onSubmit; throwing from onSubmit keeps the dialog open and shows the error.
 */
export function formDialog(options) {
  const {
    title,
    description = "",
    fields,
    submitLabel = "Salvar",
    busyLabel = "Salvando…",
    cancelLabel = "Cancelar",
    onSubmit,
    size = "md",
    autofocus,
  } = options;

  const ref = openDialog({ title, description, size });
  const form = document.createElement("form");
  form.className = "dialog-form";
  form.noValidate = true;
  const errorBox = document.createElement("p");
  errorBox.className = "form-error is-hidden";
  errorBox.setAttribute("role", "alert");
  form.append(errorBox);

  const grid = document.createElement("div");
  grid.className = "form-grid";
  for (const field of fields) {
    grid.append(buildField(field, {}));
  }
  form.append(grid);
  const proxySubmit = document.createElement("button");
  proxySubmit.type = "submit";
  proxySubmit.hidden = true;
  form.append(proxySubmit);
  ref.body.append(form);

  const cancel = makeButton(cancelLabel, "btn", () => ref.close());
  const submit = document.createElement("button");
  submit.type = "button";
  submit.className = "btn btn-primary";
  submit.textContent = submitLabel;
  ref.footer.append(cancel, submit);

  const focusTarget = () => {
    if (autofocus) {
      const node = form.querySelector(`[data-field="${CSS.escape(autofocus)}"]`);
      if (node) {
        node.focus();
        return;
      }
    }
    const first = form.querySelector(FOCUSABLE);
    if (first) first.focus();
  };

  const submitHandler = async () => {
    errorBox.classList.add("is-hidden");
    const values = {};
    for (const field of fields) values[field.name] = readFieldValue(form, field);

    let firstInvalid = null;
    for (const field of fields) {
      let message = "";
      if (field.required) {
        const value = values[field.name];
        const empty = Array.isArray(value) ? value.length === 0 : value === "" || value === undefined;
        if (empty) message = "Campo obrigatório.";
      }
      if (!message && typeof field.validate === "function") {
        message = field.validate(values[field.name], values) || "";
      }
      setFieldError(form, field.name, message);
      if (message && !firstInvalid) firstInvalid = field.name;
    }
    if (firstInvalid) {
      const node = form.querySelector(`[data-field="${CSS.escape(firstInvalid)}"]`);
      if (node) node.focus();
      return;
    }

    submit.disabled = true;
    cancel.disabled = true;
    const previous = submit.textContent;
    submit.textContent = busyLabel;
    try {
      await onSubmit(values);
      ref.close();
    } catch (err) {
      errorBox.textContent = err && err.message ? err.message : "Falha ao salvar.";
      errorBox.classList.remove("is-hidden");
      errorBox.scrollIntoView({ block: "nearest" });
      submit.disabled = false;
      cancel.disabled = false;
      submit.textContent = previous;
    }
  };

  form.addEventListener("submit", (event) => {
    event.preventDefault();
    submitHandler();
  });
  submit.addEventListener("click", (event) => {
    event.preventDefault();
    submitHandler();
  });

  focusTarget();
  return ref;
}
