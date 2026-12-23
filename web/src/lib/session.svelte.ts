// Session state: the loaded config, the current Trail, and the runs that
// execute its current step. Components read from `session` and call its
// methods; all Trail changes go through setTrail so URL and runs follow.

import { ApiError, del, get, post, put } from './api';
import type { Bootstrap, Filter, QueryResult, QueryStats, RequestSet, Row, RunResponse, SavedQuery } from './types';
import { resolve, span, type TimeRange } from './time';
import { sourceLabel } from './sourceLabel';
import * as T from './trail';
import * as P from './patterns';
import * as Tabs from './tabs';
import * as Board from './board';
import * as C from './compare';
import * as Profile from './profile';
import type { TeamConfigTab } from './teamConfig';

const POLL_START_MS = 500;
const POLL_MAX_MS = 2000;
const CACHE_SIZE = 30;
export const DEFAULT_LIMIT = 1000;
export const MAX_LIMIT = 10000;
const TABS_STORAGE_KEY = 'plumb.tabs.v1';

function loadTabs(): Tabs.Tabs | null {
  try {
    return Tabs.parseTabs(localStorage.getItem(TABS_STORAGE_KEY));
  } catch {
    return null;
  }
}

function storeTabs(t: Tabs.Tabs) {
  try {
    localStorage.setItem(TABS_STORAGE_KEY, Tabs.serializeTabs(t));
  } catch {
    // Storage full or disabled: the tabs still work until the page reloads.
  }
}

export type RunPhase = 'idle' | 'starting' | 'running' | 'done' | 'error' | 'cancelled';

export interface RunState {
  phase: RunPhase;
  status?: string;
  fields?: string[];
  rows: Row[];
  stats?: QueryStats;
  query?: string;
  error?: string;
  errorCode?: string;
  bin?: string;
  startedAt?: number;
  finishedAt?: number;
  range?: { start: number; end: number };
  /** Not run on its own: the user runs it (a query just opened; a board on production, see board.ts). */
  held?: boolean;
}

export interface MenuTarget {
  x: number;
  y: number;
  path: string;
  value: string;
  /** Log Source of the entry the value came from, if any. */
  source?: string;
  /** The aggregated row clicked, for "show entries" and follow-ups. */
  row?: Row;
  /** Time of the entry the value came from (epoch ms), for "Open timeline". */
  at?: number;
  /** Set inside Live Tail: show only / hide the value locally, without restarting the stream (D56). */
  local?: (op: 'eq' | 'neq') => void;
}

export interface Toast {
  id: number;
  kind: 'info' | 'error';
  text: string;
}

const emptyRun = (): RunState => ({ phase: 'idle', rows: [] });

function message(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

class Session {
  boot = $state<Bootstrap | null>(null);
  bootError = $state('');
  /** The open tabs, each with its own Trail; null until a Trail exists. */
  tabs = $state<Tabs.Tabs | null>(null);
  run = $state<RunState>(emptyRun());
  histogram = $state<RunState>(emptyRun());
  /** The current step's Baseline run, when Compare is on (D54). */
  baseline = $state<RunState>(emptyRun());
  /** A third query beside the step's own: a profile's exceptions (D55). */
  extra = $state<RunState>(emptyRun());
  menu = $state<MenuTarget | null>(null);
  selected = $state<number | null>(null);
  confirm = $state<{ text: string; answer: (yes: boolean) => void } | null>(null);
  toasts = $state<Toast[]>([]);
  tailOpen = $state(false);
  /** True while the AWS settings dialog is open. */
  awsSettingsOpen = $state(false);
  /** True while the dialog choosing the session's account and role is open. */
  roleChooserOpen = $state(false);
  /** True while the team config (plumb.yaml) dialog is open. */
  teamConfigOpen = $state(false);
  /** The tab the team config dialog opens on. */
  teamConfigTab = $state<TeamConfigTab>('settings');
  paletteOpen = $state(false);
  busy = $state('');

  #runToken = 0;
  #baselineToken = 0;
  #baselineId: string | null = null;
  #cache = new Map<string, { run: RunState; histogram: RunState; extra: RunState }>();
  #liveIds: string[] = [];
  #toastId = 0;

  get cfg() {
    return this.boot!.config;
  }

  /** The active tab's Trail. */
  get trail(): T.Trail | null {
    return this.tabs ? Tabs.activeTab(this.tabs).trail : null;
  }

  get step(): T.Step | null {
    return this.trail ? T.current(this.trail) : null;
  }

  get environment() {
    const env = this.trail?.ctx.env;
    return this.boot?.catalog?.environments.find((e) => e.name === env);
  }

  get danger(): boolean {
    return !!this.environment?.danger;
  }

  savedQuery(id: string | undefined): SavedQuery | undefined {
    return id ? this.boot?.config.queries.find((q) => q.id === id) : undefined;
  }

  notify(text: string, kind: Toast['kind'] = 'info') {
    const id = ++this.#toastId;
    this.toasts = [...this.toasts, { id, kind, text }];
    setTimeout(() => (this.toasts = this.toasts.filter((t) => t.id !== id)), kind === 'error' ? 8000 : 4000);
  }

  // ------------------------------------------------------------ loading

  async init() {
    await this.loadBootstrap(false);
    window.addEventListener('popstate', () => this.#fromLocation());
    this.#fromLocation();
  }

  /** Opens the team config dialog on tab. */
  openTeamConfig(tab: TeamConfigTab = 'settings') {
    this.teamConfigTab = tab;
    this.teamConfigOpen = true;
  }

  /** True when the team config comes from a git repository, which plumb never writes to. */
  get configReadOnly(): boolean {
    return !!this.boot?.configSource?.readOnly;
  }

  async loadBootstrap(refresh: boolean) {
    try {
      this.boot = await get<Bootstrap>(`/api/bootstrap${refresh ? '?refresh=1' : ''}`);
      this.bootError = '';
    } catch (err) {
      this.bootError = message(err);
    }
  }

  /** Reloads everything after signing in or out of AWS: identity, log groups, then the current step. */
  async reconnect() {
    await this.loadBootstrap(true);
    if (this.trail) this.#execute(!this.step?.held);
    else this.#fromLocation();
  }

  #defaultTrail(): T.Trail | null {
    const envs = this.boot?.catalog?.environments ?? [];
    if (!envs.length) return null;
    const env = envs.find((e) => !e.danger) ?? envs[0];
    const range: TimeRange = { kind: 'relative', ms: this.cfg.guardrails.defaultRangeMs };
    return T.newTrail({ env: env.name, apps: [], range }, this.#startStep());
  }

  /** What a new tab opens on: the Endpoint health board when the team has one, else an empty query. */
  #startStep(): T.Step {
    const board = this.boot?.config.board;
    return board ? Board.boardStep(board) : this.#blankStep();
  }

  /** An empty ad-hoc query, waiting to be written and run. */
  #blankStep(): T.Step {
    return { ...T.adHocStep(), held: true };
  }

  /**
   * Shows the Trail in the URL: in the tab that holds it (back and forward
   * move between tabs too), else in a new tab. Without one in the URL, the
   * tabs from the last visit, or a default Trail.
   */
  #fromLocation() {
    const base = this.tabs ?? loadTabs();
    const fromUrl = T.trailFromHash(location.hash);
    let next: Tabs.Tabs | null = base;
    if (fromUrl && base) {
      const id = Tabs.tabFor(base, fromUrl);
      next = id ? Tabs.withActiveTrail(Tabs.switchTab(base, id), fromUrl) : Tabs.openTab(base, fromUrl);
    } else if (!base) {
      const t = fromUrl ?? this.#defaultTrail();
      next = t ? Tabs.singleTab(t) : null;
    }
    if (!next) return;
    this.#setTabs(next);
    history.replaceState(null, '', T.hashFor(this.trail!));
    this.#execute(false);
  }

  #setTabs(t: Tabs.Tabs) {
    this.tabs = t;
    this.selected = null;
    storeTabs(t);
  }

  /** Changes the active tab's Trail and its URL without running anything. */
  #replaceQuietly(t: T.Trail) {
    if (!this.tabs) return;
    const selected = this.selected;
    this.#setTabs(Tabs.withActiveTrail(this.tabs, t));
    this.selected = selected;
    history.replaceState(null, '', T.hashFor(t));
  }

  /** Shows the active tab's Trail in the URL (push = new history entry) and runs it. */
  #show(opts: { push?: boolean; force?: boolean }) {
    const url = T.hashFor(this.trail!);
    if (opts.push) history.pushState(null, '', url);
    else history.replaceState(null, '', url);
    this.#execute(!!opts.force);
  }

  // ------------------------------------------------------------ trail

  /** Applies a change to the active tab's Trail: updates the URL (push = new history entry) and runs. */
  setTrail(t: T.Trail, opts: { push?: boolean; force?: boolean } = {}) {
    this.#setTabs(this.tabs ? Tabs.withActiveTrail(this.tabs, t) : Tabs.singleTab(t));
    this.#show(opts);
  }

  /** Opens a Trail in a new tab next to the active one, keeping the others. */
  openTrail(t: T.Trail) {
    this.#setTabs(this.tabs ? Tabs.openTab(this.tabs, t) : Tabs.singleTab(t));
    this.#show({ push: true });
  }

  switchTab(id: string) {
    if (!this.tabs || id === this.tabs.active) return;
    this.#setTabs(Tabs.switchTab(this.tabs, id));
    this.#show({ push: true });
  }

  /** Closes a tab; closing the last one leaves an empty ad-hoc query. */
  closeTab(id: string = this.tabs?.active ?? '') {
    if (!this.tabs) return;
    const next = Tabs.closeTab(this.tabs, id);
    if (next) {
      this.#setTabs(next);
      this.#show({ push: true });
      return;
    }
    this.setTrail(T.newTrail(this.trail!.ctx, this.#startStep()), { push: true });
  }

  update(fn: (t: T.Trail) => T.Trail, opts: { push?: boolean; force?: boolean } = { push: true }) {
    if (!this.trail) return;
    this.setTrail(fn(this.trail), opts);
  }

  /** Opens a Trail from History or the saved ones in a new tab, without running it. */
  openStoredTrail(encoded: string) {
    const t = T.decodeTrail(encoded);
    if (!t) {
      this.notify('This Trail could not be read (saved by an older version?)', 'error');
      return;
    }
    this.openTrail(T.hold(t));
  }

  /**
   * Shows the tab opened on a Saved Query, else opens one, keeping
   * Environment, Apps and range. The query waits for Run.
   */
  startFromSaved(q: SavedQuery) {
    if (!this.trail || !this.tabs) return;
    const open = Tabs.tabForSaved(this.tabs, q.id);
    if (open) this.switchTab(open);
    else this.openTrail(T.hold(T.newTrail(this.trail.ctx, T.stepFromSaved(q))));
  }

  /** Keeps what was typed in a query that has not run yet, so leaving it loses nothing. */
  keepDraft(patch: Pick<T.Step, 'text' | 'params' | 'paramValues'>) {
    if (this.trail && this.step?.held && this.run.held) this.#replaceQuietly(T.replaceCurrent(this.trail, patch));
  }

  /** Writes changes to a Saved Query, then follows them in the open tabs; nothing runs. */
  async editSaved(old: SavedQuery, query: Omit<SavedQuery, 'id'>): Promise<string> {
    const res = await put<{ path: string }>(`/api/saved-queries/${encodeURIComponent(old.id)}`, { query });
    await this.loadBootstrap(false);
    if (this.tabs) {
      this.tabs = Tabs.relabelSaved(this.tabs, old.id, old.name, query.name);
      this.#replaceQuietly(this.trail!);
    }
    return res.path;
  }

  /** Deletes a Saved Query's file. Tabs opened from it stay, as ad-hoc queries. */
  async deleteSaved(q: SavedQuery): Promise<string> {
    const res = await del<{ path: string }>(`/api/saved-queries/${encodeURIComponent(q.id)}`);
    await this.loadBootstrap(false);
    return res.path;
  }

  /** Opens a new tab on the board (or an empty query), keeping Environment, Apps and range. */
  newQuery() {
    if (!this.trail) return;
    this.openTrail(T.newTrail(this.trail.ctx, this.#startStep()));
  }

  /** Replaces the current step with an empty ad-hoc query (from the board). */
  blankQuery() {
    this.update((t) => T.replaceCurrent(t, this.#blankStep()), { push: false });
  }

  /** Closes a step of the Trail (the current one by default); closing its last step closes the tab. */
  closeStep(index: number = this.trail?.cursor ?? 0) {
    if (!this.trail) return;
    const next = T.closeStep(this.trail, index);
    if (next) this.setTrail(next, { push: true });
    else this.closeTab();
  }

  refresh() {
    this.#execute(true);
  }

  // ------------------------------------------------------------ drill-down actions

  filter(path: string, value: string, op: 'eq' | 'neq', source?: string) {
    const step = this.step;
    if (!step) return;
    const sources = source ? [source] : step.sources;
    const f = T.filterFor(this.cfg, path, value, op, sources);
    this.update((t) => T.addFilter(t, this.cfg, f));
  }

  /** A Log Source facet's Filter / Exclude: change the step's Log Sources. */
  narrowSources(source: string, op: 'eq' | 'neq') {
    const trail = this.trail;
    if (!trail) return;
    const next = T.narrowSources(trail, this.cfg, source, op);
    if (next === trail) this.notify(`Can't ${op === 'eq' ? 'filter on' : 'exclude'} Log Source ${sourceLabel(this.cfg.sources, source)} here`, 'error');
    else this.setTrail(next, { push: true });
  }

  groupBy(path: string, source?: string) {
    const step = this.step;
    if (!step) return;
    const canonical = T.canonicalOf(this.cfg, path, source ? [source] : step.sources);
    try {
      this.update((t) => T.groupBy(t, this.cfg, canonical ?? path, !canonical));
    } catch (err) {
      this.notify(message(err), 'error');
    }
  }

  showEntries(row: Row) {
    const template = row['@pattern'];
    if (this.step?.pattern && template !== undefined) {
      this.showPatternEntries(template);
      return;
    }
    this.update((t) => T.showEntries(t, this.cfg, row));
  }

  /** Groups the current step's entries by Message Pattern of field (D46). */
  groupByPattern(field: string) {
    if (!this.step || !field.trim()) return;
    this.update((t) => P.groupByPattern(t, field.trim()));
  }

  /** From a pattern step, lists the entries of one pattern. */
  showPatternEntries(template: string) {
    try {
      this.update((t) => P.patternEntries(t, template));
    } catch (err) {
      this.notify(message(err), 'error');
    }
  }

  zoomTo(start: number, end: number) {
    if (end <= start) return;
    this.setRange({ kind: 'absolute', start, end });
  }

  /** The current step's own window when it has one, else the shared Context's. */
  setRange(range: TimeRange) {
    this.update((t) => T.withRange(t, range));
  }

  /** Opens one Request's Timeline around the entry at time `at` (epoch ms). */
  openTimeline(requestId: string, at: number) {
    if (!requestId || Number.isNaN(at)) return;
    this.update((t) => T.openTimeline(t, this.cfg, requestId, at));
  }

  /** Opens an empty ad-hoc query in a new tab, keeping Environment, Apps and range. */
  openBlank() {
    if (!this.trail) return;
    this.openTrail(T.newTrail(this.trail.ctx, this.#blankStep()));
  }

  /** Opens the Endpoint health board in a new tab, when the team has one. */
  openBoard() {
    const board = this.boot?.config.board;
    if (!this.trail || !board) return;
    this.openTrail(T.newTrail(this.trail.ctx, Board.boardStep(board)));
  }

  /** Finds one value from every Log Source in a new tab: its entries, or a Request's Timeline. */
  openFind(f: Filter, timeline: boolean) {
    if (!this.trail) return;
    this.openTrail(T.newTrail(this.trail.ctx, T.findStep(this.cfg, f, timeline)));
  }

  /** Opens the Jobs view over the current Environment, Apps and range, in a new tab. */
  openJobs() {
    if (!this.trail) return;
    this.openTrail(T.newTrail(this.trail.ctx, T.jobsStep()));
  }

  /** From the Jobs view, lists the Jobs of one name. */
  openJobName(name: string) {
    this.update((t) => T.openJobName(t, name));
  }

  /** Shows every entry of the Trail's Apps around time `at` (epoch ms), whatever the current filters. */
  openAround(at: number) {
    if (Number.isNaN(at)) return;
    this.tailOpen = false;
    this.update((t) => T.openAround(t, at));
  }

  /** Changes how the current step is shown, without running it again. */
  setView(patch: T.ViewSettings) {
    if (this.trail) this.#replaceQuietly(T.setStepView(this.trail, patch));
  }

  widenStep() {
    this.update((t) => T.widenStep(t));
  }

  async followUp(fuIndex: number, row: Row) {
    const step = this.step;
    const fu = this.savedQuery(step?.queryId)?.followUps?.[fuIndex];
    if (!step || !fu || !this.trail) return;
    const target = this.savedQuery(fu.query);
    if (!target) {
      this.notify(`Follow-up target "${fu.query}" no longer exists`, 'error');
      return;
    }
    if (!fu.requestSet) {
      this.update((t) => T.followUp(t, target, fu.bind ?? { [fu.on]: fu.on }, row));
      return;
    }
    await this.collectRequestSet([...step.filters, ...T.rowFilters(this.cfg, step, row)], target, fu.label);
  }

  /** Collects the Requests behind the current step (plus extra filters) and opens target on them. */
  async collectRequestSet(filters: Filter[], target: SavedQuery, label: string) {
    const step = this.step;
    if (!step || !this.trail) return;
    const found = await this.#collect({ ...step, filters });
    if (found) this.update((t) => T.requestSetStep(t, this.cfg, target, found.set.ids, found.info, label, found.window));
  }

  /**
   * Collects the Requests behind step over the current scope. Null when
   * declined, failed (already reported) or empty.
   */
  async #collect(step: T.Step): Promise<{ set: RequestSet; info: T.RequestSetInfo; window: { start: number; end: number } } | null> {
    this.busy = 'Collecting the Request Set…';
    // Keep the window the ids were collected in: resolving a relative range again later would start it late.
    let scope = this.#scope(false);
    try {
      const set = await this.#withConfirm((confirmed) => {
        scope = { ...scope, confirmed };
        return post<RequestSet>('/api/request-sets', { ...scope, input: T.toInput(step) });
      });
      if (!set) return null;
      if (!set.ids.length) {
        this.notify('No Requests found for this selection');
        return null;
      }
      const info = { count: set.ids.length, total: set.total, saturated: set.saturated };
      return { set, info, window: { start: scope.start, end: scope.end } };
    } catch (err) {
      this.notify(message(err), 'error');
      return null;
    } finally {
      this.busy = '';
    }
  }

  /** Opens one board Endpoint's entries in a new tab. */
  openEndpointEntries(row: Board.EndpointRow) {
    const board = this.boot?.config.board;
    if (!board || !this.trail) return;
    this.openTrail(T.newTrail(this.trail.ctx, Board.endpointEntriesStep(board, row)));
  }

  /**
   * Opens one board Endpoint's failing Requests in a new tab: its 5xx
   * entries, then the board's failing Saved Query on them as a Request Set.
   */
  async openFailingRequests(row: Board.EndpointRow) {
    const board = this.boot?.config.board;
    const target = this.savedQuery(board?.failing);
    if (!board || !target || !this.trail) return;
    const failing = Board.failingRequestsStep(this.cfg, board, row);
    const found = await this.#collect(failing);
    if (!found || !this.trail) return;
    const base = T.newTrail(this.trail.ctx, failing);
    this.openTrail(T.requestSetStep(base, this.cfg, target, found.set.ids, found.info, `${row.endpoint} · 5xx`, found.window));
  }

  // ------------------------------------------------------------ profiles (D55)

  /** Opens the profile of one profiled field's value, in a new tab. */
  openProfile(field: string, value: string) {
    if (!this.trail || !value || !Profile.canProfile(this.cfg, field)) return;
    this.openTrail(T.newTrail(this.trail.ctx, Profile.profileStep(this.cfg, field, value)));
  }

  /** From a profile, opens some of its entries in a new tab. */
  openProfileDrill(d: Profile.Drill) {
    const step = this.step;
    if (!this.trail || step?.mode !== 'profile') return;
    this.openTrail(T.newTrail(this.trail.ctx, Profile.drillStep(this.cfg, step, d)));
  }

  /** From a profile, opens the entries of one exception class in a new tab. */
  openProfileException(cls: string) {
    const step = this.step;
    if (!this.trail || step?.mode !== 'profile') return;
    this.openTrail(T.newTrail(this.trail.ctx, Profile.exceptionStep(this.cfg, step, cls)));
  }

  /** From a profile, opens its failing (5xx) Requests as a Request Set in a new tab, under the failing Saved Query. */
  async openProfileFailing() {
    const step = this.step;
    const target = this.savedQuery(this.cfg.profiles?.failing);
    if (!this.trail || step?.mode !== 'profile' || !target) return;
    const failing = Profile.failingStep(this.cfg, step);
    const found = await this.#collect(failing);
    if (!found || !this.trail) return;
    const base = T.newTrail(this.trail.ctx, failing);
    this.openTrail(T.requestSetStep(base, this.cfg, target, found.set.ids, found.info, failing.label, found.window));
  }

  // ------------------------------------------------------------ running

  #scope(confirmed: boolean) {
    const ctx = this.trail!.ctx;
    const { start, end } = resolve(T.stepRange(this.trail!));
    return { environment: ctx.env, apps: ctx.apps, start, end, confirmed };
  }

  /** Runs fn; on a guardrail 409 asks the user and retries with confirmation. */
  async #withConfirm<R>(fn: (confirmed: boolean) => Promise<R>, token?: number, what?: string): Promise<R | null> {
    try {
      return await fn(false);
    } catch (err) {
      if (!(err instanceof ApiError) || err.code !== 'confirmation_required') throw err;
      this.#dismissConfirm();
      const text = what ? `${what}: ${err.message}` : err.message;
      const yes = await new Promise<boolean>((answer) => (this.confirm = { text, answer }));
      this.confirm = null;
      // The user may have moved on while the dialog was open.
      if (token !== undefined && token !== this.#runToken) return null;
      return yes ? fn(true) : null;
    }
  }

  /** Declines a pending confirmation that no longer applies. */
  #dismissConfirm() {
    const pending = this.confirm;
    this.confirm = null;
    pending?.answer(false);
  }

  /** Stops a query whose result is no longer wanted, so it is not billed to completion. */
  #abandon(queryId: string) {
    del(`/api/runs/${encodeURIComponent(queryId)}`).catch(() => undefined);
  }

  #cacheKey(): string {
    const t = this.trail!;
    const step = T.current(t);
    const r = T.stepRange(t);
    const range = r.kind === 'absolute' ? r : { kind: 'relative', ms: span(r) };
    return JSON.stringify([t.ctx.env, t.ctx.apps, range, step.text, step.params, step.paramValues, step.sources, step.filters, step.mode, step.limit, step.profile]);
  }

  async #execute(force: boolean) {
    if (!this.trail || !this.boot?.catalog) return;
    const token = ++this.#runToken;
    this.#stopLive();
    this.#dismissConfirm();
    if (force && this.step?.held) this.#replaceQuietly(T.release(this.trail));
    const key = this.#cacheKey();
    const cached = this.#cache.get(key);
    if (cached && !force) {
      this.run = cached.run;
      this.histogram = cached.histogram;
      this.extra = cached.extra;
      void this.#executeBaseline(false);
      return;
    }
    this.#stopBaseline();
    this.baseline = emptyRun();
    const step = T.current(this.trail);
    const scope = this.#scope(false);
    const heldMode = step.mode === 'board' || step.mode === 'profile';
    const waits = heldMode && Board.needsManualRun(this.danger, scope.end - scope.start, this.cfg.guardrails.defaultRangeMs);
    if (!force && (step.held || waits)) {
      this.run = { ...emptyRun(), held: true };
      this.histogram = emptyRun();
      this.extra = emptyRun();
      return;
    }
    this.run = { phase: 'starting', rows: [], startedAt: Date.now() };
    this.histogram = emptyRun();
    this.extra = emptyRun();
    const secondary = this.#secondaryMode(step);
    const third = this.#extraMode(step);
    const body = (confirmed: boolean, mode: string) => ({
      ...this.#scope(confirmed),
      start: scope.start,
      end: scope.end,
      input: T.toInput(step),
      mode: mode === 'query' ? step.mode : mode,
      limit: step.limit ?? DEFAULT_LIMIT,
      title: step.label,
      trail: T.encodeTrail(this.trail!),
    });
    let confirmed = false;
    const alive = () => token === this.#runToken;
    try {
      const res = await this.#withConfirm(async (c) => {
        confirmed = c;
        return post<RunResponse>('/api/runs', body(c, 'query'));
      }, token);
      if (token !== this.#runToken) {
        if (res) this.#abandon(res.queryId);
        return;
      }
      if (!res) {
        this.run = { phase: 'cancelled', rows: [], error: 'Not run: confirmation declined.' };
        return;
      }
      this.run = { ...this.run, phase: 'running', query: res.query, range: scope };
      // After the step's own confirmation, so the two never ask at once.
      void this.#executeBaseline(force);
      await Promise.all([
        this.#poll(alive, res, 'run'),
        this.#runBeside(alive, secondary, 'histogram', (m) => body(confirmed, m)),
        this.#runBeside(alive, third, 'extra', (m) => body(confirmed, m)),
      ]);
      if (token === this.#runToken && this.run.phase === 'done') {
        this.#remember(key);
      }
    } catch (err) {
      if (token !== this.#runToken) return;
      const code = err instanceof ApiError ? err.code : undefined;
      this.run = { phase: 'error', rows: [], error: message(err), errorCode: code };
    }
  }

  /** Starts and polls a query run beside the step's own, into target; errors land in target. */
  async #runBeside(alive: () => boolean, mode: string | null, target: 'histogram' | 'extra', body: (mode: string) => object) {
    if (!mode) return;
    try {
      const h = await post<RunResponse>('/api/runs', body(mode));
      if (!alive()) {
        this.#abandon(h.queryId);
        return;
      }
      await this.#poll(alive, h, target);
    } catch (err) {
      if (alive()) this[target] = { phase: 'error', rows: [], error: message(err) };
    }
  }

  /** A profile's exceptions, when some Log Source has both its field and exception_class. */
  #extraMode(step: T.Step): string | null {
    if (step.mode !== 'profile' || !step.profile) return null;
    return this.cfg.profiles?.exceptionSources[step.profile]?.length ? 'profile-exceptions' : null;
  }

  /**
   * The query run beside a step's own, into `histogram`: the histogram, a
   * board's sparklines when the team asked for them, or none.
   */
  #secondaryMode(step: T.Step): string | null {
    // The Jobs view has no histogram: it would scan the same logs again (docs/adr/0005).
    if (step.mode === 'jobs') return null;
    if (step.mode === 'profile') return 'profile-trend';
    if (step.mode !== 'board') return 'histogram';
    return this.cfg.board?.trend ? 'board-trend' : null;
  }

  async #poll(alive: () => boolean, res: RunResponse, target: 'run' | 'histogram' | 'baseline' | 'extra') {
    this.#liveIds.push(res.queryId);
    let wait = POLL_START_MS;
    // Runs beside the step's own start here; the Baseline set its own state (with its window) already.
    if (target === 'histogram' || target === 'extra') this[target] = { phase: 'running', rows: [], query: res.query, bin: res.bin };
    for (;;) {
      if (!alive()) return;
      let r: QueryResult;
      try {
        r = await get<QueryResult>(`/api/runs/${encodeURIComponent(res.queryId)}`);
      } catch (err) {
        if (alive()) this[target] = { ...this[target], phase: 'error', error: message(err) };
        return;
      }
      if (!alive()) return;
      const terminal = !['Scheduled', 'Running'].includes(r.status);
      const failed = terminal && r.status !== 'Complete';
      this[target] = {
        ...this[target],
        phase: failed ? 'error' : terminal ? 'done' : 'running',
        status: r.status,
        fields: r.fields,
        rows: r.rows,
        stats: r.stats,
        error: failed ? `Query ${r.status.toLowerCase()}` : undefined,
        finishedAt: terminal ? Date.now() : undefined,
      };
      if (terminal) {
        this.#liveIds = this.#liveIds.filter((id) => id !== res.queryId);
        return;
      }
      await new Promise((r2) => setTimeout(r2, wait));
      wait = Math.min(wait * 1.5, POLL_MAX_MS);
    }
  }

  #remember(key: string) {
    this.#cache.set(key, { run: this.run, histogram: this.histogram, extra: this.extra });
    while (this.#cache.size > CACHE_SIZE) this.#cache.delete(this.#cache.keys().next().value!);
  }

  #stopLive() {
    for (const id of this.#liveIds) del(`/api/runs/${encodeURIComponent(id)}`).catch(() => undefined);
    this.#liveIds = [];
  }

  cancel() {
    this.#runToken++;
    this.#baselineToken++;
    this.#dismissConfirm();
    this.#stopLive();
    if (this.baseline.phase === 'starting' || this.baseline.phase === 'running') this.baseline = { ...this.baseline, phase: 'cancelled', error: 'Cancelled.' };
    this.run = { ...this.run, phase: 'cancelled', error: 'Cancelled.' };
    this.histogram = { ...this.histogram, phase: this.histogram.phase === 'done' ? 'done' : 'cancelled' };
    this.extra = { ...this.extra, phase: this.extra.phase === 'done' ? 'done' : 'cancelled' };
  }

  // ------------------------------------------------------------ compare (D54)

  /** Turns Compare on with a Baseline, or off; runs only the Baseline, never the step again. */
  setCompare(compare: C.Compare | undefined) {
    if (!this.trail) return;
    const t = T.setCompare(this.trail, compare);
    // A held step showing cached results counts as run: only the Baseline is missing.
    this.#replaceQuietly(this.run.phase === 'done' ? T.release(t) : t);
    void this.#executeBaseline(false);
  }

  /** Words for the current step's Baseline ("previous period", an Environment's label); empty when Compare is off. */
  get baselineLabel(): string {
    const c = this.step?.compare;
    if (!c) return '';
    return C.describeCompare(c, (n) => this.boot?.catalog?.environments.find((e) => e.name === n)?.label ?? n);
  }

  /** The window the step's own result covers: the one it ran over, else its range now. */
  #currentWindow(): { start: number; end: number } {
    return this.run.range ?? resolve(T.stepRange(this.trail!));
  }

  #stopBaseline() {
    this.#baselineToken++;
    const id = this.#baselineId;
    this.#baselineId = null;
    if (!id) return;
    this.#liveIds = this.#liveIds.filter((x) => x !== id);
    this.#abandon(id);
  }

  /**
   * Runs the current step's Baseline when Compare is on: the same query over
   * the Baseline's window and Environment, through the same endpoint, so the
   * server's guardrails (D28) apply to it too. Cached like the step's own run.
   */
  async #executeBaseline(force: boolean) {
    this.#stopBaseline();
    const token = this.#baselineToken;
    const alive = () => token === this.#baselineToken;
    const trail = this.trail;
    const step = trail ? T.current(trail) : null;
    if (!trail || !step?.compare || !C.canCompare(step)) {
      this.baseline = emptyRun();
      return;
    }
    const compare = step.compare;
    if (C.comparesWithItself(compare, trail.ctx.env)) {
      this.baseline = { phase: 'error', rows: [], error: 'The Baseline is the Environment shown: pick another one.' };
      return;
    }
    const window = C.baselineWindow(compare, this.#currentWindow());
    const environment = C.baselineEnv(compare, trail.ctx.env);
    // The step's own key fixes its window (or span, when relative); compare fixes the Baseline's.
    const key = JSON.stringify([this.#cacheKey(), compare]);
    const cached = this.#cache.get(key);
    if (cached && !force) {
      this.baseline = cached.run;
      return;
    }
    if (step.held) {
      this.baseline = emptyRun();
      return;
    }
    this.baseline = { phase: 'starting', rows: [], startedAt: Date.now() };
    const body = (confirmed: boolean) => ({
      environment,
      apps: trail.ctx.apps,
      ...window,
      confirmed,
      input: T.toInput(step),
      mode: step.mode,
      limit: step.limit ?? DEFAULT_LIMIT,
      baseline: true,
    });
    try {
      const res = await this.#withConfirm((c) => post<RunResponse>('/api/runs', body(c)), undefined, `Baseline (${this.baselineLabel})`);
      if (!alive()) {
        if (res) this.#abandon(res.queryId);
        return;
      }
      if (!res) {
        this.baseline = { phase: 'cancelled', rows: [], error: 'Baseline not run: confirmation declined.' };
        return;
      }
      this.#baselineId = res.queryId;
      this.baseline = { ...this.baseline, phase: 'running', query: res.query, range: window };
      await this.#poll(alive, res, 'baseline');
      if (alive() && this.baseline.phase === 'done') {
        this.#cache.set(key, { run: this.baseline, histogram: emptyRun(), extra: emptyRun() });
        while (this.#cache.size > CACHE_SIZE) this.#cache.delete(this.#cache.keys().next().value!);
      }
    } catch (err) {
      if (!alive()) return;
      const code = err instanceof ApiError ? err.code : undefined;
      this.baseline = { phase: 'error', rows: [], error: message(err), errorCode: code };
    }
  }

  // ------------------------------------------------------------ personal

  async toggleFavourite(id: string) {
    if (!this.boot) return;
    const on = !this.boot.favourites.includes(id);
    try {
      await (on ? put(`/api/favourites/${encodeURIComponent(id)}`) : del(`/api/favourites/${encodeURIComponent(id)}`));
      this.boot = { ...this.boot, favourites: on ? [...this.boot.favourites, id] : this.boot.favourites.filter((f) => f !== id) };
    } catch (err) {
      this.notify(message(err), 'error');
    }
  }
}

export const session = new Session();
