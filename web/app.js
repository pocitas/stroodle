import van from "./vendor/van.js";
import {translate} from "./i18n.js";

const {a, button, div, form, h1, h2, h3, header, input, label,
  main, option, p, section, select, span, table, tbody, td, th, thead, tfoot, tr} = van.tags;
const root = document.querySelector("#app");
const isAdmin = location.pathname.endsWith("/admin.html");
const fragment = location.hash.slice(1);
const stored = key => { try { return sessionStorage.getItem(key) || ""; } catch { return ""; } };
const store = (key, value) => { try { value ? sessionStorage.setItem(key, value) : sessionStorage.removeItem(key); } catch { /* Storage is optional. */ } };
const decodeFragment = value => { try { return decodeURIComponent(value); } catch { return value; } };
// Accepts a plain token, "token=…" or a whole voter link with the token after "#".
const tokenFrom = value => {
  const part = value.trim().replace(/^[^#]*#/, "");
  return part.startsWith("token=") ? new URLSearchParams(part).get("token") : decodeFragment(part);
};
const initialToken = (!isAdmin && tokenFrom(fragment)) || stored("shifts-voter-token");
const monthCookie = () => document.cookie.match(/(?:^|; )shifts-month=(\d{4}-\d{2})/)?.[1] || "";
if (!isAdmin && fragment) {
  store("shifts-voter-token", initialToken);
  history.replaceState(null, "", location.pathname + location.search);
}
const state = {
  language: localStorageLanguage(), role: isAdmin ? "admin" : "voter", tokens: {voter: initialToken},
  me: null, employees: [], months: [], month: isAdmin ? monthCookie() : "", overview: null, tab: "planning", addingEmployee: false,
  busy: false, notice: "", error: "", loadVersion: 0
};
// Cells being saved (key -> what was clicked) and voter days whose last save failed.
const pending = new Map();
const failed = new Set();
let holidays = new Set();

function localStorageLanguage() {
  try { const saved = localStorage.getItem("shifts-language"); return ["en", "cs"].includes(saved) ? saved : (navigator.language.toLowerCase().startsWith("cs") ? "cs" : "en"); }
  catch { return "en"; }
}
const t = (key, values) => translate(state.language, key, values);
const locale = () => state.language === "cs" ? "cs-CZ" : "en-US";
const dateFromParts = value => {
  const [year, month, day = 1] = value.split("-").map(Number);
  const date = new Date(0);
  date.setHours(12, 0, 0, 0);
  date.setFullYear(year, month - 1, day);
  return date;
};
const textDate = day => new Intl.DateTimeFormat(locale(), {weekday: "short", day: "numeric", month: "short"}).format(dateFromParts(day));
const textMonth = month => new Intl.DateTimeFormat(locale(), {month: "long", year: "numeric", ...(month.startsWith("0000-") ? {era: "short"} : {})}).format(dateFromParts(month));
const daysInMonth = month => {
  const date = dateFromParts(month);
  date.setMonth(date.getMonth() + 1, 0);
  const count = date.getDate();
  return Array.from({length: count}, (_, i) => `${month}-${String(i + 1).padStart(2, "0")}`);
};
const isOffDay = day => [0, 6].includes(dateFromParts(day).getDay()) || holidays.has(day);
const monthName = item => textMonth(item.month) + (item.deleted ? ` ${t("deletedSuffix")}` : "");
const spinner = () => span({class: "spinner", role: "status", "aria-label": t("saving")});
const choiceName = choice => t(choice || "noChoice");
const statusName = status => ["draft", "open", "closed"].includes(status) ? t(status) : String(status);
const btn = (text, onclick, props = {}) => button({type: "button", onclick, ...props}, text);
const idFor = value => String(value).replace(/[^a-zA-Z0-9_-]/g, "_");
const dayId = day => `day-${day}`;

async function api(path, options = {}) {
  const headers = {};
  if (state.role === "voter") headers.Authorization = ["Bearer", state.tokens.voter].join(" ");
  if (options.body !== undefined) headers["Content-Type"] = "application/json";
  let response;
  try {
    response = await fetch(path, {...options, headers, body: options.body === undefined ? undefined : JSON.stringify(options.body)});
  } catch {
    throw new Error("network");
  }
  if (!response.ok) throw new Error(response.status === 401 || response.status === 403 ? "unauthorized" : "error");
  if (options.raw) return response;
  if (response.status === 204) return null;
  const body = await response.text();
  return body ? JSON.parse(body) : null;
}

function showError(error) {
  state.error = ["network", "unauthorized"].includes(error?.message) ? error.message : "error";
  state.notice = "";
}
function clearMessages() { state.error = ""; state.notice = ""; }
function focus(id) { if (id) document.getElementById(id)?.focus({preventScroll: true}); }
function render(focusId) {
  if (isAdmin && state.month) document.cookie = `shifts-month=${state.month}; Max-Age=31536000; SameSite=Strict`;
  const scrolled = root.querySelector(".table-wrap");
  const left = scrolled?.scrollLeft, top = scrolled?.scrollTop;
  root.replaceChildren(app());
  const table = root.querySelector(".table-wrap");
  if (table && scrolled) { table.scrollLeft = left; table.scrollTop = top; }
  focus(focusId);
}

// Shows a spinner while saving. apply() changes the displayed value, so it runs only after the server confirmed it.
async function save(key, clicked, focusId, request, apply) {
  if (pending.has(key)) return;
  const token = state.tokens.voter;
  pending.set(key, clicked);
  failed.delete(key);
  clearMessages();
  render(focusId);
  try {
    await request();
    apply();
  } catch (error) {
    failed.add(key);
    if (state.tokens.voter === token) showError(error);
  }
  pending.delete(key);
  render(document.activeElement?.id || focusId);
}

async function loadHolidays() {
  try {
    const response = await fetch("./holidays.json");
    holidays = new Set(Object.values(await response.json()).flat());
  } catch (error) { console.warn("Could not load holidays.json", error); }
}

async function load() {
  const version = ++state.loadVersion;
  state.busy = true;
  clearMessages();
  render();
  try {
    await loadHolidays();
    if (state.role === "voter") {
      const me = await api("/api/me");
      if (version !== state.loadVersion) return;
      state.me = me;
      failed.clear();
    } else {
      const [employees, months] = await Promise.all([api("/api/admin/employees"), api("/api/admin/months")]);
      if (version !== state.loadVersion) return;
      state.employees = employees.employees || [];
      state.months = months.months || [];
      if (!state.months.some(item => item.month === state.month)) {
        // Months are sorted by date with deleted ones last.
        state.month = (state.months.findLast(item => !item.deleted) || state.months.at(-1))?.month || "";
      }
      const overview = state.month ? await api(`/api/admin/months/${encodeURIComponent(state.month)}/overview`) : null;
      if (version !== state.loadVersion) return;
      state.overview = overview;
    }
  } catch (error) {
    if (version === state.loadVersion) showError(error);
  } finally {
    if (version === state.loadVersion) { state.busy = false; render(); }
  }
}

async function mutate(path, method, body, after, focusId) {
  if (state.busy) return;
  clearMessages();
  state.busy = true;
  render();
  try {
    const result = await api(path, {method, body});
    await after?.(result);
    state.notice = "saved";
  } catch (error) { showError(error); }
  state.busy = false;
  render(focusId);
}

function signOut() {
  if (pending.size && !window.confirm(t("pendingConfirm"))) return;
  ++state.loadVersion;
  state.tokens[state.role] = "";
  store(`shifts-${state.role}-token`, "");
  state.me = null; state.overview = null; state.busy = false;
  clearMessages(); render();
}

function login() {
  const tokenInput = input({id: "token", type: "password", required: true, autocomplete: "off"});
  return section({class: "card login", "aria-labelledby": "login-title"},
    h2({id: "login-title"}, t("signIn")),
    p(t("tokenHint")),
    form({onsubmit: event => {
      event.preventDefault();
      state.tokens[state.role] = tokenFrom(tokenInput.value) || "";
      if (!state.tokens[state.role]) return;
      store(`shifts-${state.role}-token`, state.tokens[state.role]);
      load();
    }}, label({for: "token"}, t("token")), tokenInput, button({type: "submit"}, t("connect"))));
}

const voteKey = day => `${state.tokens.voter}:${day}`;
const bulkKey = month => `${state.tokens.voter}:bulk:${month}`;
const myMonth = month => state.me?.months?.find(item => item.month === month);

function vote(month, day, choice) {
  save(voteKey(day), choice, dayId(day), () => api("/api/vote", {method: "PUT", body: {day, choice}}), () => {
    const item = myMonth(month);
    if (item) (item.votes ||= {})[day] = choice;
  });
}

// Sets every day of the month to one choice; "" clears the answers.
function bulkVote(month, choice, focusId) {
  save(bulkKey(month.month), choice, focusId, () => api("/api/vote/bulk", {method: "PUT", body: {month: month.month, choice}}), () => {
    const item = myMonth(month.month);
    if (!item) return;
    for (const day of daysInMonth(item.month)) {
      if ((item.disabled_days || []).includes(day)) continue;
      (item.votes ||= {})[day] = choice;
      failed.delete(voteKey(day));
    }
  });
}

function bulkButtons(month) {
  const busy = pending.has(bulkKey(month.month)) || daysInMonth(month.month).some(day => pending.has(voteKey(day)));
  const bulkButton = (text, id, choice, confirmation) => btn(t(text), () => {
    const overwrites = Object.values(month.votes || {}).some(current => current && current !== choice);
    if ((choice === "" || overwrites) && !window.confirm(t(confirmation))) return;
    bulkVote(month, choice, id);
  }, {id, class: "secondary", disabled: busy});
  return div({class: "month-actions"},
    bulkButton("bulkCannot", `bulk-${month.month}`, "cannot", "bulkConfirm"),
    bulkButton("clearMonth", `clear-${month.month}`, "", "clearConfirm"));
}

function voterView() {
  if (!state.me) return null;
  const months = state.me.months || [];
  return div(
    h2(t("greeting", {name: state.me.name})),
    p({class: "muted"}, t("availabilityHint")),
    months.length ? months.map(month => section({class: "card month", "aria-labelledby": `month-${month.month}`},
      div({class: "section-heading"}, h3({id: `month-${month.month}`}, textMonth(month.month)),
        bulkButtons(month)),
      div({class: "calendar"}, ["weekdayMon", "weekdayTue", "weekdayWed", "weekdayThu", "weekdayFri", "weekdaySat", "weekdaySun"].map(key => div({class: "weekday", "aria-hidden": "true"}, t(key))),
        Array.from({length: (dateFromParts(`${month.month}-01`).getDay() + 6) % 7}, () => div({class: "calendar-blank", "aria-hidden": "true"})),
        daysInMonth(month.month).map(day => {
        const disabled = (month.disabled_days || []).includes(day);
        const selected = month.votes?.[day] || "";
        const choices = ["can", "if_necessary", "cannot"];
        const saving = !disabled && (pending.has(voteKey(day)) || pending.has(bulkKey(month.month)));
        return button({type: "button", id: dayId(day), disabled: disabled || saving, "aria-busy": String(saving),
          class: `calendar-day choice-${selected || "none"}${isOffDay(day) ? " off-day" : ""}`,
          "aria-label": disabled ? `${textDate(day)}: ${t("disabled")}` : t("availabilityFor", {day: textDate(day), choice: choiceName(selected)}),
          onclick: () => vote(month.month, day, choices[(choices.indexOf(selected) + 1) % choices.length])},
          span({class: "date-number"}, String(Number(day.slice(-2)))),
          span({class: "calendar-choice"}, disabled ? t("disabled") : choiceName(selected)),
          saving ? spinner() : failed.has(voteKey(day)) ? span({class: "save-state"}, t("saveFailed")) : null
        );
      }))
    )) : p({class: "empty"}, t("noMonths"))
  );
}

function voterLink(token) {
  const url = new URL("/", location.origin);
  url.hash = encodeURIComponent(token || "");
  return url.href;
}

async function reloadEmployees() {
  state.employees = (await api("/api/admin/employees")).employees || [];
  if (state.month) state.overview = await api(`/api/admin/months/${encodeURIComponent(state.month)}/overview`);
}

// A non-modal popover: the browser closes it on any click outside.
function showLink(link, copied) {
  document.querySelector(".link-popup")?.remove();
  const popup = div({class: "link-popup", popover: "auto", role: "dialog", "aria-label": t(copied ? "copied" : "copyFailed")},
    p(t(copied ? "copied" : "copyFailed")), p({class: "link-text"}, link));
  popup.addEventListener("toggle", event => { if (event.newState === "closed") popup.remove(); });
  document.body.append(popup);
  popup.showPopover();
}

function employeeSection() {
  const nameInput = input({id: "employee-name", required: true, maxlength: 120, autocomplete: "off"});
  return section({class: "card", "aria-labelledby": "employees-title"},
    div({class: "section-heading"}, h2({id: "employees-title"}, t("employees")),
      btn("+", () => {
        state.addingEmployee = !state.addingEmployee;
        render(state.addingEmployee ? "employee-name" : "add-employee-toggle");
      }, {id: "add-employee-toggle", class: "secondary add-toggle", title: t("addEmployee"), "aria-label": t("addEmployee"), "aria-expanded": String(state.addingEmployee)})),
    state.addingEmployee ? form({class: "inline-form", onsubmit: event => {
      event.preventDefault();
      const name = nameInput.value.trim();
      if (!name) return;
      mutate("/api/admin/employees", "POST", {name}, async () => {
        state.addingEmployee = false;
        await reloadEmployees();
      }, "add-employee-toggle");
    }}, label({for: "employee-name"}, t("employeeName")), nameInput, button({type: "submit"}, t("addEmployee"))) : null,
    state.employees.length ? div({class: "employee-list"}, state.employees.map(employee => {
      const id = idFor(employee.id);
      const path = `/api/admin/employees/${encodeURIComponent(employee.id)}`;
      const url = voterLink(employee.token);
      const link = input({class: "employee-link", type: "text", readonly: true, value: url, "aria-label": t("voterLink", {name: employee.name})});
      return div({class: "employee"},
        div({class: "employee-heading"}, span({class: "employee-name"}, employee.name), span({class: `badge ${employee.active ? "positive" : ""}`}, t(employee.active ? "active" : "inactive"))),
        link,
        div({class: "actions"},
          btn(t("copyLink"), async () => {
            let copied = true;
            try { await navigator.clipboard.writeText(url); } catch { copied = false; }
            showLink(url, copied);
          }, {class: "secondary"}),
          btn(t("regenerate"), () => {
            if (window.confirm(t("regenerateConfirm"))) mutate(`${path}/token`, "POST", undefined, reloadEmployees, `regenerate-${id}`);
          }, {id: `regenerate-${id}`, class: "secondary"}),
          btn(t(employee.active ? "deactivate" : "activate"), () => {
            mutate(path, "PATCH", {active: !employee.active}, reloadEmployees, `employee-toggle-${id}`);
          }, {id: `employee-toggle-${id}`, class: "secondary"}),
          btn(t("delete"), () => {
            if (window.confirm(t("deleteEmployeeConfirm", {name: employee.name}))) mutate(path, "DELETE", undefined, reloadEmployees);
          }, {class: "secondary danger"}))
      );
    })) : p({class: "empty"}, t("noEmployees"))
  );
}

async function selectMonth(month) {
  if (month === state.month) return;
  state.month = month; state.overview = null;
  const version = ++state.loadVersion;
  state.busy = true; clearMessages(); render();
  try {
    const overview = await api(`/api/admin/months/${encodeURIComponent(month)}/overview`);
    if (version !== state.loadVersion) return;
    state.overview = overview;
  } catch (error) { if (version === state.loadVersion) showError(error); }
  finally { if (version === state.loadVersion) { state.busy = false; render("month-select"); } }
}

const selectedMonth = () => state.months.find(item => item.month === state.month);

async function reloadMonths() {
  state.months = (await api("/api/admin/months")).months || [];
}

function statusControls() {
  const item = selectedMonth();
  if (!item || !state.overview) return null;
  const path = `/api/admin/months/${encodeURIComponent(item.month)}`;
  const [next, action] = {draft: ["open", "openVoting"], open: ["closed", "closeVoting"], closed: ["open", "reopenVoting"]}[state.overview.status];
  const saving = pending.size > 0;
  return div({class: "status-control"},
    span({class: "badge"}, `${t("status")}: ${statusName(state.overview.status)}`),
    item.deleted ? btn(t("restore"), () => mutate(path, "PATCH", {deleted: false}, reloadMonths, "delete-month"), {id: "delete-month"}) : [
      btn(t(action), () => mutate(path, "PATCH", {status: next}, async () => {
        state.overview.status = next;
        await reloadMonths();
      }, "status-button"), {id: "status-button", disabled: saving}),
      btn(t("delete"), () => mutate(path, "PATCH", {deleted: true}, reloadMonths, "delete-month"), {id: "delete-month", class: "secondary danger", disabled: saving})
    ]);
}

function monthControls() {
  // A text field, because browsers with a month picker ignore placeholders.
  const newMonth = input({id: "new-month", type: "text", required: true, placeholder: "YYYY-MM",
    pattern: "\\d{4}-(0[1-9]|1[0-2])", title: "YYYY-MM", maxlength: 7, size: 9, autocomplete: "off"});
  return div({class: "month-bar"},
    state.months.length ? div({class: "month-controls"},
      label({for: "month-select"}, t("selectMonth")),
      select({id: "month-select", value: state.month, onchange: event => selectMonth(event.target.value)},
        state.months.map(item => option({value: item.month, selected: item.month === state.month}, `${monthName(item)} — ${statusName(item.status)}`))),
      statusControls()
    ) : p({class: "empty"}, t("noAdminMonths")),
    form({class: "inline-form", onsubmit: event => {
      event.preventDefault();
      const month = newMonth.value;
      if (!month) return;
      if (state.months.some(item => item.month === month && item.deleted)) { state.error = "monthDeleted"; state.notice = ""; render(); return; }
      mutate("/api/admin/months", "POST", {month}, async () => {
        await reloadMonths();
        state.month = month;
        state.overview = await api(`/api/admin/months/${encodeURIComponent(month)}/overview`);
      }, "month-select");
    }}, label({for: "new-month"}, t("newMonth")), newMonth, button({type: "submit"}, t("addMonth")))
  );
}

function planningTable() {
  const overview = state.overview;
  if (!overview) return null;
  const month = overview.month;
  const path = `/api/admin/months/${encodeURIComponent(month)}`;
  const deleted = selectedMonth()?.deleted;
  const draft = overview.status === "draft";
  const names = new Map((overview.employees || []).map(employee => [String(employee.id), employee.name]));
  const assignedIds = new Set(Object.values(overview.assignments || {}).map(String));
  const employees = (overview.employees || []).filter(employee => !employee.deleted && (employee.active || assignedIds.has(String(employee.id))));
  const days = daysInMonth(month);
  const disabledDays = new Set(overview.disabled_days || []);
  const enabledDays = days.filter(day => !disabledDays.has(day));
  const assignedCount = enabledDays.filter(day => overview.assignments?.[day] != null).length;
  const zeroVotes = employees.filter(employee => !days.some(day => overview.votes?.[day]?.[employee.id]));
  const dayKey = day => `assign:${month}:${day}`;
  // The month may have been reloaded or switched while the request was running.
  const update = change => { if (state.overview?.month === month) change(state.overview); };

  const toggleDay = (day, value) => save(dayKey(day), "disabled", `disabled-${day}`,
    () => api(`${path}/disabled`, {method: "PUT", body: {day, disabled: value}}),
    () => update(current => {
      const next = new Set(current.disabled_days || []);
      value ? next.add(day) : next.delete(day);
      current.disabled_days = [...next];
    }));
  const assign = (day, employeeId, cellId) => save(dayKey(day), cellId, cellId,
    () => api(`${path}/assignments`, {method: "PUT", body: {day, employee_id: employeeId}}),
    () => update(current => {
      current.assignments ||= {};
      if (employeeId) current.assignments[day] = employeeId; else delete current.assignments[day];
    }));

  return div(
    div({class: "section-heading"}, p({class: "coverage"}, t("coverage", {assigned: assignedCount, total: enabledDays.length})),
      btn(t("exportCsv"), exportCsv, {class: "secondary"})),
    p({class: "muted"}, t("planningHint")),
    p({class: "muted"}, `${t("zeroVotes")}: `, zeroVotes.length ? zeroVotes.map(employee => employee.name).join(", ") : t("none")),
    div({class: "table-wrap"}, table(
      thead(tr(th({scope: "col", class: "sticky-date"}, t("day")), draft ? th({scope: "col", class: "narrow"}, t("disabled")) : null,
        th({scope: "col"}, t("assigned")), th({scope: "col", class: "narrow"}, t("available")),
        employees.map(employee => th({scope: "col"}, employee.name, employee.active ? "" : t("inactiveSuffix"),
          div({class: "header-count"}, `${t("assigned")}: ${enabledDays.filter(day => String(overview.assignments?.[day] ?? "") === String(employee.id)).length}`))))),
      tbody(days.map(day => {
        const disabled = disabledDays.has(day);
        const assignment = overview.assignments?.[day] == null ? "" : String(overview.assignments[day]);
        const responses = overview.votes?.[day] || {};
        const willing = employees.filter(employee => ["can", "if_necessary"].includes(responses[employee.id])).length;
        const available = Math.max(0, willing - (assignment ? 1 : 0));
        const missing = !disabled && !assignment && available === 0;
        const clicked = pending.get(dayKey(day));
        return tr({class: `${disabled ? "disabled-day" : ""} ${isOffDay(day) ? "off-day" : ""} ${!disabled && !assignment ? "unassigned" : ""}`},
          th({scope: "row", class: "sticky-date"}, span({class: "day-text"}, textDate(day))),
          draft ? td({class: "narrow"}, input({id: `disabled-${day}`, type: "checkbox", checked: disabled, disabled: deleted || clicked != null,
            "aria-label": t(disabled ? "enableDay" : "disableDay", {day: textDate(day)}), onchange: event => toggleDay(day, event.target.checked)}),
            clicked === "disabled" ? spinner() : null) : null,
          td(disabled ? "—" : names.get(assignment) || "—"),
          td({class: `narrow${missing ? " zero-available" : ""}`, title: missing ? t("zeroAvailable") : ""}, disabled ? "—" : String(available)),
          employees.map(employee => {
            const choice = responses[employee.id] || "";
            const assigned = assignment === String(employee.id);
            const cellId = `assignment-${day}-${idFor(employee.id)}`;
            return td({class: `vote-cell choice-${choice || "none"}${assigned ? " assigned" : ""}`},
              button({type: "button", id: cellId, "aria-busy": String(clicked === cellId),
                disabled: deleted || disabled || clicked != null || overview.status !== "closed" || (!employee.active && !assigned),
                "aria-pressed": assigned ? "true" : "false",
                "aria-label": t("cell", {day: textDate(day), name: employee.name, choice: choiceName(choice), assigned: assigned ? t("assignedSuffix") : ""}) + (assigned && choice === "cannot" ? `. ${t("conflict")}` : ""),
                onclick: () => {
                  if (!assigned && choice === "cannot" && !window.confirm(t("cannotConfirm", {name: employee.name, day: textDate(day)}))) return;
                  assign(day, assigned ? 0 : employee.id, cellId);
                }}, choiceName(choice),
                assigned ? span({class: "assignment-mark", title: choice === "cannot" ? t("conflict") : t("assigned")}, choice === "cannot" ? " ⚠" : " ✓") : null,
                clicked === cellId ? spinner() : null));
          })
        );
      })),
      tfoot(tr(th({scope: "row", class: "sticky-date"}, t("assigned")), draft ? td("") : null, td(""), td(""),
        employees.map(employee => {
          const counts = {can: 0, ifNecessary: 0, cannot: 0, assigned: 0};
          for (const day of enabledDays) {
            const choice = overview.votes?.[day]?.[employee.id];
            if (choice === "can") counts.can++;
            if (choice === "if_necessary") counts.ifNecessary++;
            if (choice === "cannot") counts.cannot++;
            if (String(overview.assignments?.[day] ?? "") === String(employee.id)) counts.assigned++;
          }
          return td({class: "counts", "aria-label": t("counts", counts)}, `${counts.can} / ${counts.ifNecessary} / ${counts.cannot} / ${counts.assigned}`);
        })))
    )), p({class: "muted counts-key"}, t("counts", {can: "●", ifNecessary: "●", cannot: "●", assigned: "●"}))
  );
}

function planningSection() {
  return section({class: "card", "aria-labelledby": "planning-title"},
    h2({id: "planning-title"}, t("planning")), monthControls(), planningTable());
}

async function exportCsv() {
  clearMessages();
  try {
    const response = await api(`/api/admin/months/${encodeURIComponent(state.month)}/export`, {raw: true});
    const url = URL.createObjectURL(await response.blob());
    const link = a({href: url, download: `shifts-${state.month}.csv`});
    document.body.append(link); link.click(); link.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  } catch (error) { showError(error); render(); }
}

function adminView() {
  return div({class: "admin-layout"},
    div({class: "tabs", role: "tablist"}, ["planning", "employees"].map(tab => btn(t(tab), () => {
      state.tab = tab; clearMessages(); render(`tab-${tab}`);
    }, {id: `tab-${tab}`, role: "tab", "aria-selected": String(state.tab === tab), class: state.tab === tab ? "selected" : ""}))),
    div({role: "tabpanel", "aria-labelledby": `tab-${state.tab}`}, state.tab === "planning" ? planningSection() : employeeSection()));
}

function app() {
  return div(
    header({class: "site-header"}, div({class: "header-inner"},
      div(h1(t("title")), p(t("subtitle"))),
      div({class: "header-controls"},
        label({for: "language"}, t("language")),
        select({id: "language", value: state.language, onchange: event => {
          state.language = event.target.value;
          document.documentElement.lang = state.language;
          document.title = t("title");
          try { localStorage.setItem("shifts-language", state.language); } catch { /* Storage is optional. */ }
          render("language");
        }}, option({value: "en", selected: state.language === "en"}, t("languageEnglish")), option({value: "cs", selected: state.language === "cs"}, t("languageCzech")))
      )
    )),
    main({class: "container"},
      div({class: "navigation"}, span({class: "page-label"}, t(isAdmin ? "admin" : "voter")),
        !isAdmin && state.tokens.voter ? btn(t("signOut"), signOut, {class: "text-button", disabled: state.busy}) : null),
      div({class: "messages", "aria-live": "polite", "aria-atomic": "true"},
        state.error ? p({class: "error", role: "alert"}, t(state.error), " ", btn(t("retry"), () => load(), {class: "text-button"})) : null,
        state.notice ? p({class: "success"}, t(state.notice)) : null),
      state.busy ? p({role: "status"}, t("loading")) :
        !isAdmin && !state.tokens.voter ? login() :
        state.role === "voter" ? voterView() : adminView()
    )
  );
}

window.addEventListener("beforeunload", event => {
  if (pending.size) { event.preventDefault(); event.returnValue = ""; }
});
document.documentElement.lang = state.language;
document.title = t("title");
render();
if (isAdmin || state.tokens.voter) load();
