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
const initialToken = (!isAdmin && (fragment.startsWith("token=") ? new URLSearchParams(fragment).get("token") : decodeFragment(fragment))) || stored("shifts-voter-token");
if (!isAdmin && fragment) {
  store("shifts-voter-token", initialToken);
  history.replaceState(null, "", location.pathname + location.search);
}
const state = {
  language: localStorageLanguage(), role: isAdmin ? "admin" : "voter", tokens: {voter: initialToken},
  me: null, employees: [], months: [], month: "", overview: null, draft: {}, dirty: false,
  busy: false, notice: "", error: "", loadVersion: 0
};
let voteQueue = Promise.resolve();
let pendingVotes = 0;
const voteVersions = new Map();
const confirmedVotes = new Map();
const voteStates = new Map();
const liveVoteStatus = van.state("");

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
function confirmDiscard() { return !state.dirty || window.confirm(t("discardConfirm")); }
function focus(id) { if (id) document.getElementById(id)?.focus(); }
function render(focusId) {
  root.replaceChildren(app());
  focus(focusId);
}

async function load() {
  const version = ++state.loadVersion;
  state.busy = true;
  clearMessages();
  render();
  try {
    if (state.role === "voter") {
      const me = await api("/api/me");
      if (version !== state.loadVersion) return;
      state.me = me;
      for (const month of me.months || []) {
        for (const [day, choice] of Object.entries(month.votes || {})) confirmedVotes.set(`${state.tokens.voter}:${day}`, choice);
      }
    } else {
      const [employees, months] = await Promise.all([api("/api/admin/employees"), api("/api/admin/months")]);
      if (version !== state.loadVersion) return;
      state.employees = employees.employees || [];
      state.months = months.months || [];
      if (!state.months.some(item => item.month === state.month)) state.month = state.months[0]?.month || "";
      state.overview = state.month ? await api(`/api/admin/months/${encodeURIComponent(state.month)}/overview`) : null;
      if (version !== state.loadVersion) return;
      state.draft = {...(state.overview?.assignments || {})};
      state.dirty = false;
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
  if ((!confirmDiscard()) || (pendingVotes && !window.confirm(t("pendingConfirm")))) return;
  ++state.loadVersion;
  state.tokens[state.role] = "";
  store(`shifts-${state.role}-token`, "");
  state.me = null; state.overview = null; state.dirty = false; state.busy = false;
  clearMessages(); render();
}

function login() {
  const tokenInput = input({id: "token", type: "password", required: true, autocomplete: "off"});
  return section({class: "card login", "aria-labelledby": "login-title"},
    h2({id: "login-title"}, t("signIn")),
    p(t("tokenHint")),
    form({onsubmit: event => {
      event.preventDefault();
      state.tokens[state.role] = tokenInput.value.trim();
      if (!state.tokens[state.role]) return;
      store(`shifts-${state.role}-token`, state.tokens[state.role]);
      load();
    }}, label({for: "token"}, t("token")), tokenInput, button({type: "submit"}, t("connect"))));
}

function vote(month, day, choice) {
  const key = `${state.tokens.voter}:${day}`;
  const version = (voteVersions.get(key) || 0) + 1;
  voteVersions.set(key, version);
  voteStates.set(key, "saving");
  pendingVotes++;
  liveVoteStatus.val = t("saving");
  month.votes ||= {};
  month.votes[day] = choice;
  clearMessages();
  // Capture credentials: queued requests must not use a subsequently selected account.
  const token = state.tokens.voter;
  render(dayId(day));
  voteQueue = voteQueue.then(async () => {
    let response;
    try {
      response = await fetch("/api/vote", {
        method: "PUT", headers: {Authorization: ["Bearer", token].join(" "), "Content-Type": "application/json"},
        body: JSON.stringify({day, choice})
      });
      if (!response.ok) throw new Error(response.status === 401 || response.status === 403 ? "unauthorized" : "error");
      confirmedVotes.set(key, choice);
      if (voteVersions.get(key) === version) { voteStates.set(key, "saved"); liveVoteStatus.val = t("saved"); state.error = ""; }
    } catch (error) {
      if (voteVersions.get(key) === version) month.votes[day] = confirmedVotes.get(key) || "";
      if (voteVersions.get(key) === version) voteStates.set(key, "saveFailed");
      if (voteVersions.get(key) === version) liveVoteStatus.val = t("saveFailed");
      if (state.tokens.voter === token) showError(error instanceof TypeError ? new Error("network") : error);
    }
    pendingVotes--;
    if (state.role === "voter" && state.tokens.voter === token && state.me?.months?.includes(month)) {
      const focused = document.activeElement?.id;
      render(focused);
    }
  });
}

function voterView() {
  if (!state.me) return null;
  const months = state.me.months || [];
  return div(
    h2(t("greeting", {name: state.me.name})),
    p({class: "muted"}, t("availabilityHint")),
    p({class: "vote-live", role: "status"}, () => liveVoteStatus.val),
    months.length ? months.map(month => section({class: "card month", "aria-labelledby": `month-${month.month}`},
      h3({id: `month-${month.month}`}, textMonth(month.month)),
      div({class: "calendar"}, ["weekdayMon", "weekdayTue", "weekdayWed", "weekdayThu", "weekdayFri", "weekdaySat", "weekdaySun"].map(key => div({class: "weekday", "aria-hidden": "true"}, t(key))),
        Array.from({length: (dateFromParts(`${month.month}-01`).getDay() + 6) % 7}, () => div({class: "calendar-blank", "aria-hidden": "true"})),
        daysInMonth(month.month).map(day => {
        const disabled = (month.disabled_days || []).includes(day);
        const selected = month.votes?.[day] || "";
        const choices = ["", "can", "if_necessary", "cannot"];
        const weekend = [0, 6].includes(dateFromParts(day).getDay());
        const saveState = voteStates.get(`${state.tokens.voter}:${day}`);
        return button({type: "button", id: dayId(day), disabled, class: `calendar-day choice-${selected || "none"}${weekend ? " weekend" : ""}`,
          "aria-label": disabled ? `${textDate(day)}: ${t("disabled")}` : t("availabilityFor", {day: textDate(day), choice: choiceName(selected)}),
          onclick: () => vote(month, day, choices[(choices.indexOf(selected) + 1) % choices.length])},
          span({class: "date-number"}, String(Number(day.slice(-2)))),
          span({class: "calendar-choice"}, disabled ? t("disabled") : choiceName(selected)),
          saveState ? span({class: "save-state", "aria-live": "polite"}, t(saveState)) : null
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

function employeeSection() {
  const nameInput = input({id: "employee-name", required: true, maxlength: 200, autocomplete: "off"});
  return section({class: "card", "aria-labelledby": "employees-title"},
    h2({id: "employees-title"}, t("employees")),
    form({class: "inline-form", onsubmit: event => {
      event.preventDefault();
      const name = nameInput.value.trim();
      if (!name) return;
      mutate("/api/admin/employees", "POST", {name}, async () => {
        state.employees = (await api("/api/admin/employees")).employees || [];
        if (state.month) state.overview = await api(`/api/admin/months/${encodeURIComponent(state.month)}/overview`);
      }, "employee-name");
    }}, label({for: "employee-name"}, t("employeeName")), nameInput, button({type: "submit"}, t("addEmployee"))),
    state.employees.length ? div({class: "employee-list"}, state.employees.map(employee => {
      const id = idFor(employee.id);
      const link = input({id: `link-${id}`, type: "text", readonly: true, value: voterLink(employee.token), "aria-label": t("voterLink", {name: employee.name})});
      return div({class: "employee"},
        div({class: "employee-heading"}, span({class: "employee-name"}, employee.name), span({class: `badge ${employee.active ? "positive" : ""}`}, t(employee.active ? "active" : "inactive"))),
        div({class: "link-row"}, link, btn(t("copyLink"), async () => {
          try { await navigator.clipboard.writeText(link.value); state.notice = "copied"; state.error = ""; }
          catch { state.notice = ""; state.error = "copyFailed"; link.select(); }
          render(`link-${id}`);
        }, {class: "secondary"})),
        div({class: "actions"},
          btn(t(employee.active ? "deactivate" : "activate"), () => {
            if (employee.active && Object.entries(state.draft).some(([day, id]) =>
              String(id) === String(employee.id) && String(state.overview?.assignments?.[day] ?? "") !== String(id))) {
              state.error = "pendingEmployee"; state.notice = ""; render(`employee-toggle-${id}`); return;
            }
            mutate(`/api/admin/employees/${encodeURIComponent(employee.id)}`, "PATCH", {active: !employee.active}, async () => {
            state.employees = (await api("/api/admin/employees")).employees || [];
            if (state.month) state.overview = await api(`/api/admin/months/${encodeURIComponent(state.month)}/overview`);
            }, `employee-toggle-${id}`);
          }, {id: `employee-toggle-${id}`, class: "secondary"}),
          btn(t("regenerate"), () => {
            if (window.confirm(t("regenerateConfirm"))) mutate(`/api/admin/employees/${encodeURIComponent(employee.id)}/token`, "POST", undefined, async () => {
              state.employees = (await api("/api/admin/employees")).employees || [];
            }, `link-${id}`);
          }, {class: "secondary"}))
      );
    })) : p({class: "empty"}, t("noEmployees"))
  );
}

async function selectMonth(month) {
  if (month === state.month) return;
  if (!confirmDiscard()) { render("month-select"); return; }
  state.month = month; state.dirty = false; state.overview = null;
  const version = ++state.loadVersion;
  state.busy = true; clearMessages(); render();
  try {
    const overview = await api(`/api/admin/months/${encodeURIComponent(month)}/overview`);
    if (version !== state.loadVersion) return;
    state.overview = overview; state.draft = {...(overview.assignments || {})};
  } catch (error) { if (version === state.loadVersion) showError(error); }
  finally { if (version === state.loadVersion) { state.busy = false; render("month-select"); } }
}

function monthSection() {
  const newMonth = input({id: "new-month", type: "month", required: true});
  return section({class: "card", "aria-labelledby": "months-title"},
    h2({id: "months-title"}, t("months")),
    form({class: "inline-form", onsubmit: event => {
      event.preventDefault();
      const month = newMonth.value;
      if (!month || !confirmDiscard()) return;
      mutate("/api/admin/months", "POST", {month}, async () => {
        state.months = (await api("/api/admin/months")).months || [];
        state.month = month;
        state.overview = await api(`/api/admin/months/${encodeURIComponent(month)}/overview`);
        state.draft = {...(state.overview.assignments || {})}; state.dirty = false;
      }, "month-select");
    }}, label({for: "new-month"}, t("newMonth")), newMonth, button({type: "submit"}, t("addMonth"))),
    state.months.length ? div({class: "month-controls"},
      label({for: "month-select"}, t("selectMonth")),
      select({id: "month-select", value: state.month, onchange: event => selectMonth(event.target.value)},
        state.months.map(item => option({value: item.month, selected: item.month === state.month}, `${textMonth(item.month)} — ${statusName(item.status)}`))),
      state.overview ? div({class: "status-control"},
        label({for: "status-select"}, t("status")),
        select({id: "status-select", value: state.overview.status, onchange: event => {
          const status = event.target.value;
          if (!confirmDiscard()) { render("status-select"); return; }
          mutate(`/api/admin/months/${encodeURIComponent(state.month)}`, "PATCH", {status}, () => {
            state.overview.status = status;
            state.draft = {...(state.overview.assignments || {})}; state.dirty = false;
            const item = state.months.find(item => item.month === state.month);
            if (item) item.status = status;
          }, "status-select");
        }}, (state.overview.status === "draft" ? ["draft", "open"] : ["open", "closed"])
          .map(status => option({value: status, selected: status === state.overview.status}, t(status))))
      ) : null
    ) : p({class: "empty"}, t("noAdminMonths"))
  );
}

function planningSection() {
  const overview = state.overview;
  if (!overview) return null;
  const selectedIds = new Set([...Object.values(state.draft), ...Object.values(overview.assignments || {})].map(String));
  const employees = (overview.employees || []).filter(employee => employee.active || selectedIds.has(String(employee.id)));
  const days = daysInMonth(overview.month);
  const disabledDays = new Set(overview.disabled_days || []);
  const enabledDays = days.filter(day => !disabledDays.has(day));
  const assignedCount = enabledDays.filter(day => state.draft[day] != null).length;
  const zeroVotes = employees.filter(employee => !enabledDays.some(day => overview.votes?.[day]?.[employee.id]));
  return section({class: "card", "aria-labelledby": "planning-title"},
    div({class: "section-heading"}, h2({id: "planning-title"}, t("planning")), btn(t("exportCsv"), exportCsv, {class: "secondary"})),
    p({class: "muted"}, t("planningHint")),
    p({class: "coverage"}, t("coverage", {assigned: assignedCount, total: enabledDays.length})),
    p({class: "muted"}, `${t("zeroVotes")}: `, zeroVotes.length ? zeroVotes.map(employee => employee.name).join(", ") : t("none")),
    state.dirty ? p({class: "unsaved"}, t("unsaved")) : null,
    div({class: "table-wrap"}, table(
      thead(tr(th({scope: "col", class: "sticky-date"}, t("day")), th({scope: "col"}, t("disabled")), th({scope: "col"}, t("availableTotal")),
        employees.map(employee => th({scope: "col"}, employee.name, employee.active ? "" : t("inactiveSuffix"),
          div({class: "header-count"}, `${t("assigned")}: ${enabledDays.filter(day => String(state.draft[day] ?? "") === String(employee.id)).length}`))))),
      tbody(days.map(day => {
        const disabled = disabledDays.has(day);
        const assignment = state.draft[day] == null ? "" : String(state.draft[day]);
        const responses = overview.votes?.[day] || {};
        const available = employees.filter(employee => ["can", "if_necessary"].includes(responses[employee.id])).length;
        const weekend = [0, 6].includes(dateFromParts(day).getDay());
        return tr({class: `${disabled ? "disabled-day" : ""} ${weekend ? "weekend" : ""} ${!disabled && !assignment ? "unassigned" : ""}`},
          th({scope: "row", class: "sticky-date"}, textDate(day)),
          td(input({id: `disabled-${day}`, type: "checkbox", checked: disabled, disabled: overview.status !== "draft", "aria-label": t(disabled ? "enableDay" : "disableDay", {day: textDate(day)}), onchange: event => {
            const value = event.target.checked;
            mutate(`/api/admin/months/${encodeURIComponent(state.month)}/disabled`, "PUT", {day, disabled: value}, () => {
              const days = new Set(overview.disabled_days || []);
              value ? days.add(day) : days.delete(day);
              overview.disabled_days = [...days];
            }, `disabled-${day}`);
          }})),
          td({class: !disabled && available === 0 ? "zero-available" : "", title: !disabled && available === 0 ? t("zeroAvailable") : ""}, disabled ? "—" : String(available)),
          employees.map(employee => {
            const choice = responses[employee.id] || "";
            const assigned = assignment === String(employee.id);
            const cellId = `assignment-${day}-${idFor(employee.id)}`;
            return td({class: `vote-cell choice-${choice || "none"}${assigned ? " assigned" : ""}`},
              button({type: "button", id: cellId, disabled: disabled || overview.status !== "closed" || (!employee.active && !assigned),
                "aria-pressed": assigned ? "true" : "false",
                "aria-label": t("cell", {day: textDate(day), name: employee.name, choice: choiceName(choice), assigned: assigned ? t("assignedSuffix") : ""}) + (assigned && choice === "cannot" ? `. ${t("conflict")}` : ""),
                onclick: () => {
            if (!assigned && choice === "cannot" && !window.confirm(t("cannotConfirm", {name: employee.name, day: textDate(day)}))) return;
            if (assigned) delete state.draft[day]; else state.draft[day] = employee.id;
            state.dirty = JSON.stringify(sortedAssignments(state.draft)) !== JSON.stringify(sortedAssignments(overview.assignments || {}));
            render(cellId);
          }}, choiceName(choice), assigned ? span({class: "assignment-mark", title: choice === "cannot" ? t("conflict") : t("assigned")}, choice === "cannot" ? " ⚠" : " ✓") : null));
          })
        );
      })),
      tfoot(tr(th({scope: "row", class: "sticky-date"}, t("assigned")), td(""), td(""),
        employees.map(employee => {
          const counts = {can: 0, ifNecessary: 0, cannot: 0, assigned: 0};
          for (const day of enabledDays) {
            const choice = overview.votes?.[day]?.[employee.id];
            if (choice === "can") counts.can++;
            if (choice === "if_necessary") counts.ifNecessary++;
            if (choice === "cannot") counts.cannot++;
            if (String(state.draft[day] ?? "") === String(employee.id)) counts.assigned++;
          }
          return td({class: "counts", "aria-label": t("counts", counts)}, `${counts.can} / ${counts.ifNecessary} / ${counts.cannot} / ${counts.assigned}`);
        })))
    )), p({class: "muted counts-key"}, t("counts", {can: "●", ifNecessary: "●", cannot: "●", assigned: "●"})),
    div({class: "actions planning-actions"}, btn(t("saveAssignments"), () => {
      const assignments = {...state.draft};
      mutate(`/api/admin/months/${encodeURIComponent(state.month)}/assignments`, "PUT", {assignments}, () => {
        overview.assignments = {...assignments}; state.dirty = false;
      }, "save-assignments");
    }, {id: "save-assignments", disabled: !state.dirty || overview.status !== "closed"}))
  );
}

function sortedAssignments(assignments) {
  return Object.fromEntries(Object.entries(assignments).sort(([a], [b]) => a.localeCompare(b)).map(([day, id]) => [day, String(id)]));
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
  return div({class: "admin-layout"}, monthSection(), planningSection(), employeeSection());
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
        state.error ? p({class: "error", role: "alert"}, t(state.error), " ", btn(t("retry"), () => { if (confirmDiscard()) load(); }, {class: "text-button"})) : null,
        state.notice ? p({class: "success"}, t(state.notice)) : null),
      state.busy ? p({role: "status"}, t("loading")) :
        !isAdmin && !state.tokens.voter ? login() :
        state.role === "voter" ? voterView() : adminView()
    )
  );
}

window.addEventListener("beforeunload", event => {
  if (state.dirty || pendingVotes) { event.preventDefault(); event.returnValue = ""; }
});
document.documentElement.lang = state.language;
document.title = t("title");
render();
if (isAdmin || state.tokens.voter) load();
