type QuietHours = {start: string; end: string};
type Calendar = {zone: string; preset: string; days?: number[]; times?: string[]; quiet?: QuietHours; missed: string; catchUp: number; dailySlots: number};
type SourceRule = {id: string; url: string; license: string};
type Policy = {version: number; topic: string; voice: string; language: string; style?: {maxPartCharacters?: number; blockedPhrases?: string[]}; mix: {evergreen: number; alert: number; series: number}; calendar: Calendar; dailyCap: number; freshHours: number; sources: SourceRule[]; replies: boolean; paused: boolean};
type Source = {digest: string; id: string; topic: string; title: string; text: string; kind: string; url: string; published: string; captured: string; license: string};
type Suggestion = {source: Source; related: string[]; freshness: number; reason: string};
type Draft = {id: string; version: number; kind: string; topic: string; language: string; parts: string[]; citations: string[]; interaction?: string; ai: boolean};
type Action = {id: string; draft: string; version: number; state: string; reason: string; due: string; attempts: number; receipt?: string};
type Slot = {utc: string; local: string};
type Series = {id: string; draft: string; version: number; cursor: string; active: boolean};
type MixRow = {kind: string; targetPercent: number; queued: number};
type StudioData = {mix: MixRow[]; account: {id: string; revision: number; policy: Policy}; mode: string; globalPause: boolean; now: string; actions: Action[]; research: Suggestion[]; drafts: Draft[]; slots: Slot[]; series: Series[]};
type TimelineEvent = {sequence: number; action?: string; at: string; kind: string; data: unknown};
type ProviderCall = {key: string; outcome: string; at: string};
type Receipt = {id: string; bodyHash: string; at: string; simulated: boolean};

const byId = <T extends HTMLElement = HTMLElement>(id: string) => {
  const element = document.getElementById(id);
  if (!element) throw new Error(`Missing studio element ${id}`);
  return element as T;
};
const form = (id: string) => byId<HTMLFormElement>(id);
const field = (element: HTMLFormElement, key: string) => element.elements.namedItem(key) as HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement;
const value = (element: HTMLFormElement, key: string) => field(element, key).value;
const checked = (element: HTMLFormElement, key: string) => (field(element, key) as HTMLInputElement).checked;
const list = (text: string) => text.split(",").map(item => item.trim()).filter(Boolean);
const lines = (text: string) => text.split(/\r?\n/).map(item => item.trim()).filter(Boolean);
const toISO = (text: string) => new Date(text).toISOString();
const localDate = (text: string) => new Date(text).toLocaleString(undefined, {dateStyle: "medium", timeStyle: "short"});
const localizedInput = (text: string) => {
  const date = new Date(text);
  return new Date(date.getTime() - date.getTimezoneOffset() * 60_000).toISOString().slice(0, 16);
};

function element<K extends keyof HTMLElementTagNameMap>(tag: K, text?: string, className?: string): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  if (className) node.className = className;
  return node;
}
function link(text: string, url: string) {
  const a = element("a", text);
  a.href = url;
  if (url.startsWith("https://")) {
    a.target = "_blank";
    a.rel = "noreferrer";
  }
  return a;
}
function button(text: string, handler: () => void) {
  const node = element("button", text, "secondary");
  node.type = "button";
  node.addEventListener("click", handler);
  return node;
}
function fill(target: string, nodes: HTMLElement[], empty: string) {
  byId(target).replaceChildren(...(nodes.length ? nodes : [element("p", empty, "empty")]));
}
function announce(text: string, error = false) {
  const target = byId("message");
  target.textContent = text;
  target.classList.toggle("error", error);
}
async function api<T>(path: string, data?: unknown): Promise<T> {
  const result = await fetch("/api/" + path, data === undefined ? {} : {
    method: "POST",
    headers: {"Content-Type": "application/json"},
    body: JSON.stringify(data)
  });
  if (!result.ok) {
    const type = result.headers.get("Content-Type") ?? "";
    if (type.includes("application/json")) {
      const detail = await result.json() as {message?: string};
      throw new Error(detail.message ?? result.statusText);
    }
    throw new Error(result.statusText);
  }
  return result.json() as Promise<T>;
}

let data: StudioData | undefined;
let topicFilter = "";
let refreshVersion = 0;
let pendingPolicyReset = false;
let events: TimelineEvent[] = [];
let eventsDone = false;
let ledgerVersion = 0;
let eventsLoading = false;

function row(title: string, subtitle: string, right?: HTMLElement) {
  const entry = element("div", undefined, "row");
  const info = element("div");
  info.append(element("p", title), element("small", subtitle));
  entry.append(info);
  if (right) entry.append(right);
  return entry;
}
function pill(text: string) { return element("span", text, "flag " + text); }
function human(text: string) { return text.replaceAll("_", " "); }

function actionEntry(action: Action, controls: boolean) {
  const entry = row(action.id, `${action.draft} v${action.version} · ${localDate(action.due)} · ${human(action.reason)}`, pill(action.state));
  if (controls && action.state === "queued") {
    const change = element("form", undefined, "details bar");
    const label = element("label", "New due time");
    const input = element("input");
    input.type = "datetime-local";
    input.value = localizedInput(action.due);
    input.required = true;
    label.append(input);
    const reschedule = element("button", "Reschedule", "secondary");
    const cancel = button("Cancel action", () => { void mutate("change", {id: action.id, due: null}, "Action cancelled."); });
    change.append(label, reschedule, cancel);
    change.addEventListener("submit", event => {
      event.preventDefault();
      void mutate("change", {id: action.id, due: toISO(input.value)}, "Action rescheduled.");
    });
    const details = element("details", undefined, "details");
    details.append(element("summary", "Adjust schedule"), change);
    entry.append(details);
  }
  return entry;
}
function slotEntry(slot: Slot) {
  // Keep wall time and the UTC offset exactly as returned by the scheduler.
  const text = element("p", slot.local.slice(0, 10));
  text.append(element("span", slot.local.slice(11, 16) + " · UTC" + (slot.local.slice(19) === "Z" ? "+00:00" : slot.local.slice(19))));
  return text;
}
function researchCard(item: Suggestion) {
  const src = item.source;
  const article = element("article", undefined, "panel");
  const heading = element("div", undefined, "panel-head");
  heading.append(element("h2", src.title), pill(human(item.reason)));
  const details = element("details");
  details.append(element("summary", "Snapshot and receipt"), element("p", src.text, "post"), element("pre", JSON.stringify(src, null, 2)));
  article.append(heading, element("p", `${src.topic} · Freshness ${item.freshness}/100 · ${item.related.length} related`, "muted"),
    link("Open source", src.url), details, button("Compose with citation", () => {
      clearDraft();
      field(form("draft"), "topic").value = src.topic;
      field(form("draft"), "kind").value = src.kind === "trend" || src.kind === "discovery" ? src.kind : "alert";
      field(form("draft"), "citations").value = src.digest;
      preview();
      location.hash = "compose";
    }));
  return article;
}
function createRevision(draft: Draft) {
  const next = Math.max(draft.version, ...(data?.drafts.filter(item => item.id === draft.id).map(item => item.version) ?? [])) + 1;
  const composer = form("draft");
  const values = {id: draft.id, version: next, kind: draft.kind, language: draft.language, topic: draft.topic,
    body: draft.parts.join("\n\n"), citations: draft.citations?.join("\n") ?? "", interaction: draft.interaction ?? ""};
  for (const [key, v] of Object.entries(values)) field(composer, key).value = String(v);
  (field(composer, "ai") as HTMLInputElement).checked = draft.ai;
  preview();
  field(composer, "body").focus();
}
function draftEntry(draft: Draft) {
  const tools = element("div", undefined, "tools");
  tools.append(button("New version", () => createRevision(draft)), button("Use version", () => {
    const approval = form("approve");
    const scheduling = form("schedule");
    for (const target of [approval, scheduling]) {
      field(target, "draft").value = draft.id;
      field(target, "version").value = String(draft.version);
      (target.closest("details") as HTMLDetailsElement).open = true;
    }
    field(scheduling, "id").value = draft.id + "-v" + draft.version;
    field(approval, "reviewer").focus();
  }));
  return row(`${draft.id} · v${draft.version}`, `${draft.kind} · ${draft.topic} · ${draft.parts.length} part(s)`, tools);
}
function clearDraft() {
  form("draft").reset();
  if (data) {
    field(form("draft"), "topic").value = data.account.policy.topic;
    field(form("draft"), "language").value = data.account.policy.language;
  }
  preview();
}
function parts(text: string) {
  return text.split(/\r?\n\s*\r?\n/).map(part => part.trim()).filter(Boolean);
}
function preview() {
  const body = parts(value(form("draft"), "body"));
  const cap = data?.account.policy.style?.maxPartCharacters || 250;
  byId("preview-count").textContent = body.length ? body.map(part => [...part].length + "/" + cap).join(" · ") : cap + " characters per part";
  fill("preview", body.map(part => element("p", part, "post")), "Write a post to preview it.");
  const citations = lines(value(form("draft"), "citations"));
  byId("preview-citations").replaceChildren(...citations.map(digest => {
    const snapshot = data?.research.find(item => item.source.digest === digest)?.source;
    const safeUrl = snapshot?.url.startsWith("https://") ? snapshot.url : undefined;
    return safeUrl ? link(snapshot!.title, safeUrl) : element("small", digest);
  }));
}
function writePolicy(policy: Policy) {
  const calendar = policy.calendar;
  const values = {
    topic: policy.topic, language: policy.language, voice: policy.voice, ...policy.mix,
    maxPartCharacters: policy.style?.maxPartCharacters || "", blockedPhrases: policy.style?.blockedPhrases?.join("\n") ?? "",
    freshHours: policy.freshHours, dailyCap: policy.dailyCap, zone: calendar.zone, preset: calendar.preset,
    days: calendar.days?.join(",") ?? "", times: calendar.times?.join(",") ?? "",
    quietStart: calendar.quiet?.start ?? "", quietEnd: calendar.quiet?.end ?? "", missed: calendar.missed,
    catchUp: calendar.catchUp, dailySlots: calendar.dailySlots,
    sources: policy.sources?.map(source => [source.id, source.url, source.license].join("\t")).join("\n") ?? ""
  };
  for (const [key, v] of Object.entries(values)) field(form("policy"), key).value = String(v);
  (field(form("policy"), "replies") as HTMLInputElement).checked = policy.replies;
  (field(form("policy"), "paused") as HTMLInputElement).checked = policy.paused;
}
function readPolicy(f: HTMLFormElement): Policy {
  const calendar: Calendar = {zone: value(f,"zone"), preset: value(f,"preset"), missed: value(f,"missed"), catchUp: +value(f,"catchUp"), dailySlots: +value(f,"dailySlots")};
  if (calendar.preset === "custom") {
    calendar.days = list(value(f,"days")).map(Number);
    calendar.times = list(value(f,"times"));
  }
  if (value(f,"quietStart") || value(f,"quietEnd")) calendar.quiet = {start: value(f,"quietStart"), end: value(f,"quietEnd")};
  const cap = Number(value(f,"maxPartCharacters"));
  const phrases = lines(value(f,"blockedPhrases"));
  const style = cap || phrases.length ? {maxPartCharacters: cap, blockedPhrases: phrases} : undefined;
  return {
    version: 1, style, topic: value(f,"topic"), voice: value(f,"voice"), language: value(f,"language"),
    mix: {evergreen: +value(f,"evergreen"), alert: +value(f,"alert"), series: +value(f,"series")},
    dailyCap: +value(f,"dailyCap"), freshHours: +value(f,"freshHours"), calendar,
    sources: lines(value(f,"sources")).map(line => {
      const [id, url, license] = line.split("\t");
      if (!id || !url || !license) throw new Error("Each source needs an ID, URL and license separated by tabs.");
      return {id, url, license};
    }),
    replies: checked(f,"replies"), paused: checked(f,"paused")
  };
}
function seriesEntry(series: Series) {
  const entry = row(series.id, `${series.draft} v${series.version} · Cursor ${localDate(series.cursor)}`,
    button(series.active ? "Disable" : "Enable", () => {
      void mutate("series-status", {id:series.id,active:!series.active}, "Series updated.");
    }));
  const details = element("details", undefined, "details");
  const edit = element("form", undefined, "form-grid inline-form");
  const draftLabel = element("label", "Next draft ID");
  const draft = element("input");
  draft.value = series.draft;
  draft.required = true;
  draftLabel.append(draft);
  const versionLabel = element("label", "Next approved version");
  const version = element("input");
  version.type = "number";
  version.min = "1";
  version.required = true;
  version.value = String(series.version);
  versionLabel.append(version);
  edit.append(draftLabel, versionLabel, element("button", "Save edition", "fit"));
  edit.addEventListener("submit", event => {
    event.preventDefault();
    void mutate("series-edition", {
      id: series.id,
      expected: {draft: series.draft, version: series.version},
      next: {draft: draft.value, version: version.valueAsNumber}
    }, "Series edition updated.");
  });
  details.append(element("summary", "Change edition"), edit);
  entry.append(details);
  return entry;
}
function render(d: StudioData, resetPolicy: boolean) {
  const policy = d.account.policy;
  const actions = d.actions ?? [];
  const suggestions = d.research ?? [];
  const slots = d.slots ?? [];
  const paused = policy.paused || d.globalPause;
  const mode = d.mode === "sandbox" ? "Sandbox · simulated sends" : "X provider disabled";
  byId("account-label").textContent = d.account.id + " · policy v" + d.account.revision;
  byId("rail-mode").textContent = mode;
  byId("ledger-mode").textContent = paused ? `${mode} · publisher paused` : mode;
  byId("today").textContent = new Date(d.now).toLocaleDateString(undefined,{dateStyle:"full",timeZone:policy.calendar.zone});
  byId("topic").textContent = policy.topic;
  byId("voice").textContent = policy.voice + " · " + policy.language;
  byId("pause").textContent = d.globalPause ? "Resume publisher" : "Pause publisher";
  byId<HTMLButtonElement>("pause").disabled = false;
  byId("desk-zone").textContent = policy.calendar.zone;
  byId("calendar-zone").textContent = policy.calendar.zone + " · " + policy.calendar.preset;
  for (const state of ["queued","held","sent"]) byId(state + "-count").textContent = String(actions.filter(action => action.state === state).length);
  fill("desk-queue", actions.slice(0, 5).map(action => actionEntry(action, false)), "No actions have been queued.");
  fill("all-queue", actions.map(action => actionEntry(action, true)), "No actions have been queued.");
  fill("desk-research", suggestions.slice(0, 4).map(item => row(item.source.title, item.source.topic, pill(human(item.reason)))), "No captured sources.");
  fill("research-list", suggestions.map(researchCard), "No matching source snapshots.");
  fill("desk-slots", slots.slice(0, 6).map(slotEntry), "No upcoming slots.");
  fill("calendar-slots", slots.map(slotEntry), "No slots in this window.");
  const kindNames: Record<string,string> = {evergreen:"Evergreen",alert:"Source alerts",series:"Series"};
  fill("calendar-mix",d.mix.map(item => row(kindNames[item.kind] ?? item.kind,
    `${item.targetPercent}% target`,pill(`${item.queued} queued`))),"No mix targets.");
  fill("draft-history", (d.drafts ?? []).map(draftEntry), "No draft versions yet.");
  fill("series-list", (d.series ?? []).map(seriesEntry), "No recurring series.");
  if (resetPolicy) writePolicy(policy);
  preview();
}
async function refresh(resetPolicy = true) {
  const version = ++refreshVersion;
  pendingPolicyReset ||= resetPolicy;
  let response: StudioData;
  try {
    response = await api<StudioData>("studio?topic=" + encodeURIComponent(topicFilter));
  } catch (error) {
    if (version === refreshVersion) throw error;
    return;
  }
  if (version !== refreshVersion) return;
  const first = data === undefined;
  data = response;
  const shouldResetPolicy = pendingPolicyReset;
  pendingPolicyReset = false;
  render(data, shouldResetPolicy);
  if (first) clearDraft();
}
async function refreshLedger(reset: boolean) {
  if (!reset && (eventsLoading || eventsDone)) return;
  if (reset) { events = []; eventsDone = false; }
  const version = ++ledgerVersion;
  const load = byId<HTMLButtonElement>("load-events");
  eventsLoading = true;
  load.disabled = true;
  try {
    const page = await api<TimelineEvent[]>("timeline?after=" + (events.at(-1)?.sequence ?? 0)) ?? [];
    if (version !== ledgerVersion) return;
    events.push(...page);
    eventsDone = page.length < 500;
    fill("events", [...events].reverse().map(event => {
      const node = element("details", undefined, "row");
      node.append(element("summary", `${human(event.kind)} · ${event.action ?? "account"} · ${localDate(event.at)}`), element("pre",JSON.stringify(event.data,null,2),"details"));
      return node;
    }),"No events recorded.");
    const [receipts, calls] = await Promise.all([api<Receipt[] | null>("receipts"), api<ProviderCall[] | null>("provider-calls")]);
    if (version !== ledgerVersion) return;
    fill("provider-calls", (calls ?? []).map(call => row(call.key, localDate(call.at), pill(human(call.outcome)))), "No simulated calls recorded.");
    fill("receipts", (receipts ?? []).map(receipt => row(receipt.id,localDate(receipt.at) + " · " + receipt.bodyHash,pill("simulated"))),"No sandbox receipts.");
  } catch (error) {
    if (version === ledgerVersion) throw error;
  } finally {
    if (version === ledgerVersion) {
      eventsLoading = false;
      load.disabled = eventsDone;
    }
  }
}
async function mutate(path: string, body: unknown, message: string) {
  try {
    await api(path, body);
    await refresh(path === "policy");
    if (location.hash === "#ledger") await refreshLedger(true);
    announce(message);
  } catch(error) { announce(String(error),true); }
}
function bind(id: string, path: string, project: (f: HTMLFormElement) => unknown, message: string) {
  const f = form(id);
  f.addEventListener("submit", event => {
    event.preventDefault();
    try { void mutate(path, project(f), message); }
    catch (error) { announce(String(error), true); }
  });
}
function route() {
  const requested = location.hash.slice(1);
  const pages = [...document.querySelectorAll<HTMLElement>("[data-page]")];
  const name = pages.some(page => page.dataset.page === requested) ? requested : "desk";
  for (const page of pages) page.hidden = page.dataset.page !== name;
  for (const a of document.querySelectorAll("nav a")) {
    if (a.getAttribute("href") === "#" + name) a.setAttribute("aria-current","page");
    else a.removeAttribute("aria-current");
  }
  if (name === "ledger") void refreshLedger(true).catch(error => announce(String(error),true));
}

bind("draft","draft",f => ({
  id:value(f,"id"), version:+value(f,"version"), kind:value(f,"kind"), language:value(f,"language"), topic:value(f,"topic"),
  parts:parts(value(f,"body")), citations:lines(value(f,"citations")), interaction:value(f,"interaction"), ai:checked(f,"ai")
}),"Draft version saved.");
bind("approve","approve",f => ({draft:value(f,"draft"), version:+value(f,"version"), reviewer:value(f,"reviewer")}),"Draft version approved.");
bind("schedule","schedule",f => ({id:value(f,"id"), draft:value(f,"draft"), version:+value(f,"version"), due:toISO(value(f,"due"))}),"Action queued.");
bind("series","series",f => ({id:value(f,"id"), draft:value(f,"draft"), version:+value(f,"version"), cursor:toISO(value(f,"cursor"))}),"Series created.");
bind("consent","consent",f => ({actor:value(f,"actor"), allowed:checked(f,"allowed")}),"Consent recorded.");
bind("interaction","interaction",f => ({id:value(f,"id"), actor:value(f,"actor"), invited:checked(f,"invited")}),"Sandbox interaction captured.");
bind("capture","capture",f => ({
  id:value(f,"id"),kind:value(f,"kind"),topic:value(f,"topic"),title:value(f,"title"),text:value(f,"text"),url:value(f,"url"),published:toISO(value(f,"published"))
}),"Source snapshot captured.");
bind("policy","policy",f => ({revision:data?.account.revision,policy:readPolicy(f)}),"Policy saved.");
bind("import","policy",f => ({revision:data?.account.revision,policy:JSON.parse(value(f,"policy")) as unknown}),"Policy imported.");
form("draft").addEventListener("input",preview);
form("research-filter").addEventListener("submit",event => {
  event.preventDefault();
  topicFilter=value(form("research-filter"),"topic");
  void refresh(false).catch(error => announce(String(error),true));
});
byId("tick").addEventListener("click",() => { void mutate("tick",{limit:200},"Due work processed."); });
byId("pause").addEventListener("click",() => {
  if (data) void mutate("pause",{paused:!data.globalPause},data.globalPause ? "Publisher resumed." : "Publisher paused.");
});
byId("reload").addEventListener("click",() => {
  void refresh().then(async () => {
    if (location.hash === "#ledger") await refreshLedger(true);
    announce("Studio refreshed.");
  }).catch(error => announce(String(error),true));
});
byId("fresh-draft").addEventListener("click",clearDraft);
byId("load-events").addEventListener("click",() => { void refreshLedger(false).catch(error => announce(String(error),true)); });
byId("export").addEventListener("click",() => {
  if (!data) return;
  const href=URL.createObjectURL(new Blob([JSON.stringify(data.account.policy,null,2)+"\n"],{type:"application/json"}));
  const a=element("a");
  a.href=href; a.download=data.account.id+"-policy.json";
  a.click();
  setTimeout(() => URL.revokeObjectURL(href),1000);
});
window.addEventListener("hashchange",route);
route();
void refresh().catch(error => announce(String(error),true));
