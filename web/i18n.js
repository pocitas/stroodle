// All application copy lives here.
export const messages = {
  en: {
    title: "Shifts", subtitle: "Plan the schedule together", language: "Language", languageEnglish: "English", languageCzech: "Čeština",
    voter: "My availability", admin: "Administration", signIn: "Sign in", signOut: "Sign out", token: "Access token",
    tokenHint: "Enter the token you received from your administrator.", adminTokenHint: "Enter your administrator token.", connect: "Continue",
    loading: "Loading…", saving: "Saving…", saved: "Saved", retry: "Try again",
    error: "Something went wrong. Please try again.", unauthorized: "The access token was not accepted.", network: "The server could not be reached. Please try again.",
    greeting: "Hello, {name}", noMonths: "There are no months available yet.",
    availabilityHint: "Select a day to cycle through your availability. Changes are saved automatically.",
    disabled: "Disabled", draft: "Draft", open: "Open", closed: "Closed", status: "Status",
    noChoice: "No response", can: "Available", if_necessary: "If necessary", cannot: "Unavailable",
    availabilityFor: "{day}: {choice}. Select to change.", day: "Day", availability: "Availability", today: "Today",
    employees: "Employees", employeeName: "Employee name", addEmployee: "Add employee", active: "Active", inactive: "Inactive", deactivate: "Deactivate", activate: "Activate",
    regenerate: "Regenerate token", regenerateConfirm: "Regenerate this token? The old link will stop working.", copyLink: "Copy voter link", copied: "Link copied.",
    copyFailed: "Could not copy the link. Copy it from the field instead.", voterLink: "Voter link for {name}", noEmployees: "No employees yet.",
    months: "Months", newMonth: "New month", addMonth: "Add month", noAdminMonths: "No months yet. Add one to start planning.", selectMonth: "Select a month",
    planning: "Planning", planningHint: "Disable days in draft. Close voting to edit assignments; select a cell to assign, move or remove an employee.",
    votes: "Responses", assignment: "Assignment", unassigned: "Unassigned", disableDay: "Disable {day}", enableDay: "Enable {day}",
    saveAssignments: "Save assignments", exportCsv: "Download CSV", inactiveSuffix: " (inactive)", unsaved: "You have unsaved assignments.",
    discardConfirm: "Discard unsaved assignments?", assigned: "Assigned", coverage: "Assigned {assigned} of {total} days",
    availableTotal: "Available / if necessary", zeroAvailable: "No available responses", conflict: "Assigned despite unavailable response",
    cannotConfirm: "{name} marked {day} unavailable. Assign anyway?", cell: "{day}, {name}: {choice}{assigned}", assignedSuffix: ", assigned",
    counts: "{can} available, {ifNecessary} if necessary, {cannot} unavailable, {assigned} assigned",
    weekdayMon: "Mon", weekdayTue: "Tue", weekdayWed: "Wed", weekdayThu: "Thu", weekdayFri: "Fri", weekdaySat: "Sat", weekdaySun: "Sun",
    saveFailed: "Save failed", zeroVotes: "Employees with no responses", none: "None",
    pendingConfirm: "Availability is still saving. Sign out anyway?",
    pendingEmployee: "Save or remove this employee's new assignments before deactivating them."
  },
  cs: {
    title: "Směny", subtitle: "Plánujte směny společně", language: "Jazyk", languageEnglish: "English", languageCzech: "Čeština",
    voter: "Moje dostupnost", admin: "Správa", signIn: "Přihlášení", signOut: "Odhlásit", token: "Přístupový token",
    tokenHint: "Zadejte token od správce.", adminTokenHint: "Zadejte token správce.", connect: "Pokračovat",
    loading: "Načítání…", saving: "Ukládání…", saved: "Uloženo", retry: "Zkusit znovu",
    error: "Něco se pokazilo. Zkuste to prosím znovu.", unauthorized: "Přístupový token nebyl přijat.", network: "Server není dostupný. Zkuste to prosím znovu.",
    greeting: "Dobrý den, {name}", noMonths: "Zatím nejsou k dispozici žádné měsíce.",
    availabilityHint: "Výběrem dne měníte svou dostupnost. Změny se ukládají automaticky.",
    disabled: "Vypnuto", draft: "Koncept", open: "Otevřeno", closed: "Uzavřeno", status: "Stav",
    noChoice: "Bez odpovědi", can: "Mohu", if_necessary: "V případě potřeby", cannot: "Nemohu",
    availabilityFor: "{day}: {choice}. Výběrem změníte.", day: "Den", availability: "Dostupnost", today: "Dnes",
    employees: "Zaměstnanci", employeeName: "Jméno", addEmployee: "Přidat zaměstnance", active: "Aktivní", inactive: "Neaktivní", deactivate: "Deaktivovat", activate: "Aktivovat",
    regenerate: "Obnovit token", regenerateConfirm: "Obnovit token? Starý odkaz přestane fungovat.", copyLink: "Kopírovat odkaz", copied: "Odkaz zkopírován.",
    copyFailed: "Odkaz se nepodařilo zkopírovat. Zkopírujte ho z pole.", voterLink: "Odkaz pro {name}", noEmployees: "Zatím žádní zaměstnanci.",
    months: "Měsíce", newMonth: "Nový měsíc", addMonth: "Přidat měsíc", noAdminMonths: "Zatím žádné měsíce. Začněte přidáním měsíce.", selectMonth: "Vyberte měsíc",
    planning: "Plánování", planningHint: "V konceptu vypněte dny. Po uzavření hlasování můžete výběrem buňky přiřadit, přesunout nebo odebrat zaměstnance.",
    votes: "Odpovědi", assignment: "Přiřazení", unassigned: "Nepřiřazeno", disableDay: "Vypnout {day}", enableDay: "Zapnout {day}",
    saveAssignments: "Uložit přiřazení", exportCsv: "Stáhnout CSV", inactiveSuffix: " (neaktivní)", unsaved: "Máte neuložená přiřazení.",
    discardConfirm: "Zahodit neuložená přiřazení?", assigned: "Přiřazeno", coverage: "Přiřazeno {assigned} z {total} dnů",
    availableTotal: "Mohou / v případě potřeby", zeroAvailable: "Žádné dostupné odpovědi", conflict: "Přiřazeno přes nedostupnost",
    cannotConfirm: "{name} označil/a {day} jako nedostupný. Přesto přiřadit?", cell: "{day}, {name}: {choice}{assigned}", assignedSuffix: ", přiřazeno",
    counts: "{can} mohou, {ifNecessary} v případě potřeby, {cannot} nemohou, {assigned} přiřazeno",
    weekdayMon: "Po", weekdayTue: "Út", weekdayWed: "St", weekdayThu: "Čt", weekdayFri: "Pá", weekdaySat: "So", weekdaySun: "Ne",
    saveFailed: "Uložení selhalo", zeroVotes: "Zaměstnanci bez odpovědí", none: "Žádní",
    pendingConfirm: "Dostupnost se stále ukládá. Přesto se odhlásit?",
    pendingEmployee: "Před deaktivací uložte nebo odeberte nová přiřazení tohoto zaměstnance."
  }
};

export function translate(language, key, values = {}) {
  return (messages[language]?.[key] ?? messages.en[key] ?? key)
    .replace(/\{(\w+)\}/g, (_, name) => String(values[name] ?? ""));
}
