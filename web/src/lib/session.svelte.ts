// Session state: the loaded config, the current Trail, and the runs that
// execute its current step. Components read from `session` and call its
// methods; all Trail changes go through setTrail so URL and runs follow.

import { ApiError, del, get, post, put } from './api';
import type { Bootstrap, Filter, QueryResult, QueryStats, RequestSet, Row, RunResponse, SavedQuery } from './types';
import { resolve, span, type TimeRange } from './time';
import * as T from './trail';

const POLL_START_MS = 500;
const POLL_MAX_MS = 2000;
const CACHE_SIZE = 30;
export const DEFAULT_LIMIT = 1000;
export const MAX_LIMIT = 10000;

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
  trail = $state<T.Trail | null>(null);
  run = $state<RunState>(emptyRun());
  histogram = $state<RunState>(emptyRun());
  menu = $state<MenuTarget | null>(null);
  selected = $state<number | null>(null);
  confirm = $state<{ text: string; answer: (yes: boolean) => void } | null>(null);
  toasts = $state<Toast[]>([]);
  tailOpen = $state(false);
  /** True while the AWS settings dialog is open. */
  awsSettingsOpen = $state(false);
  /** True while the team config (plumb.yaml) dialog is open. */
  teamConfigOpen = $state(false);
  busy = $state('');

  #runToken = 0;
  #cache = new Map<string, { run: RunState; histogram: RunState }>();
  #liveIds: string[] = [];
  #toastId = 0;

  get cfg() {
    return this.boot!.config;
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
    if (this.trail) this.refresh();
    else this.#fromLocation();
  }

  #defaultTrail(): T.Trail | null {
    const envs = this.boot?.catalog?.environments ?? [];
    if (!envs.length) return null;
    const env = envs.find((e) => !e.danger) ?? envs[0];
    const range: TimeRange = { kind: 'relative', ms: this.cfg.guardrails.defaultRangeMs };
    return T.newTrail({ env: env.name, apps: [], range }, T.adHocStep());
  }

  #fromLocation() {
    const t = T.trailFromHash(location.hash) ?? this.#defaultTrail();
    if (!t) return;
    this.trail = t;
    this.#execute(false);
  }

  // ------------------------------------------------------------ trail

  /** Applies a Trail change: updates the URL (push = new history entry) and runs. */
  setTrail(t: T.Trail, opts: { push?: boolean; force?: boolean } = {}) {
    this.trail = t;
    this.selected = null;
    const url = T.hashFor(t);
    if (opts.push) history.pushState(null, '', url);
    else history.replaceState(null, '', url);
    this.#execute(!!opts.force);
  }

  update(fn: (t: T.Trail) => T.Trail, opts: { push?: boolean; force?: boolean } = { push: true }) {
    if (!this.trail) return;
    this.setTrail(fn(this.trail), opts);
  }

  startFromSaved(q: SavedQuery, paramValues: Record<string, string> = {}) {
    if (!this.trail) return;
    this.setTrail(T.newTrail(this.trail.ctx, T.stepFromSaved(q, paramValues)), { push: true });
  }

  /** Starts a fresh Trail with an empty ad-hoc query, keeping Environment, Apps and range. */
  newQuery() {
    if (!this.trail) return;
    this.setTrail(T.newTrail(this.trail.ctx, T.adHocStep()), { push: true });
  }

  /** Closes a step of the Trail (the current one by default); closing the last one starts fresh. */
  closeStep(index: number = this.trail?.cursor ?? 0) {
    if (!this.trail) return;
    const next = T.closeStep(this.trail, index);
    if (next) this.setTrail(next, { push: true });
    else this.newQuery();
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

  groupBy(path: string, source?: string) {
    const step = this.step;
    if (!step) return;
    const canonical = T.canonicalFor(this.cfg, path, source ? [source] : step.sources) ?? (this.cfg.canonicalFields[path] ? path : undefined);
    try {
      this.update((t) => T.groupBy(t, this.cfg, canonical ?? path, !canonical));
    } catch (err) {
      this.notify(message(err), 'error');
    }
  }

  showEntries(row: Row) {
    this.update((t) => T.showEntries(t, this.cfg, row));
  }

  zoomTo(start: number, end: number) {
    if (end <= start) return;
    this.update((t) => T.withContext(t, { range: { kind: 'absolute', start, end } }));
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
    this.busy = 'Collecting the Request Set…';
    try {
      const set = await this.#withConfirm((confirmed) =>
        post<RequestSet>('/api/request-sets', { ...this.#scope(confirmed), input: { ...T.toInput(step), filters } }),
      );
      if (!set) return;
      if (!set.ids.length) {
        this.notify('No Requests found for this selection');
        return;
      }
      const info = { count: set.ids.length, total: set.total, saturated: set.saturated };
      this.update((t) => T.requestSetStep(t, this.cfg, target, set.ids, info, label));
    } catch (err) {
      this.notify(message(err), 'error');
    } finally {
      this.busy = '';
    }
  }

  // ------------------------------------------------------------ running

  #scope(confirmed: boolean) {
    const ctx = this.trail!.ctx;
    const { start, end } = resolve(ctx.range);
    return { environment: ctx.env, apps: ctx.apps, start, end, confirmed };
  }

  /** Runs fn; on a guardrail 409 asks the user and retries with confirmation. */
  async #withConfirm<R>(fn: (confirmed: boolean) => Promise<R>, token?: number): Promise<R | null> {
    try {
      return await fn(false);
    } catch (err) {
      if (!(err instanceof ApiError) || err.code !== 'confirmation_required') throw err;
      this.#dismissConfirm();
      const yes = await new Promise<boolean>((answer) => (this.confirm = { text: err.message, answer }));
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
    const range = t.ctx.range.kind === 'absolute' ? t.ctx.range : { kind: 'relative', ms: span(t.ctx.range) };
    return JSON.stringify([t.ctx.env, t.ctx.apps, range, step.text, step.params, step.paramValues, step.sources, step.filters, step.mode, step.limit]);
  }

  async #execute(force: boolean) {
    if (!this.trail || !this.boot?.catalog) return;
    const token = ++this.#runToken;
    this.#stopLive();
    this.#dismissConfirm();
    const key = this.#cacheKey();
    const cached = this.#cache.get(key);
    if (cached && !force) {
      this.run = cached.run;
      this.histogram = cached.histogram;
      return;
    }
    this.run = { phase: 'starting', rows: [], startedAt: Date.now() };
    this.histogram = emptyRun();
    const step = T.current(this.trail);
    const scope = this.#scope(false);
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
      const histPromise = post<RunResponse>('/api/runs', body(confirmed, 'histogram'))
        .then((h) => {
          if (token !== this.#runToken) {
            this.#abandon(h.queryId);
            return;
          }
          return this.#poll(token, h, 'histogram');
        })
        .catch((err) => {
          if (token === this.#runToken) this.histogram = { phase: 'error', rows: [], error: message(err) };
        });
      await Promise.all([this.#poll(token, res, 'run'), histPromise]);
      if (token === this.#runToken && this.run.phase === 'done') {
        this.#remember(key);
      }
    } catch (err) {
      if (token !== this.#runToken) return;
      const code = err instanceof ApiError ? err.code : undefined;
      this.run = { phase: 'error', rows: [], error: message(err), errorCode: code };
    }
  }

  async #poll(token: number, res: RunResponse, target: 'run' | 'histogram') {
    this.#liveIds.push(res.queryId);
    let wait = POLL_START_MS;
    if (target === 'histogram') this.histogram = { phase: 'running', rows: [], query: res.query, bin: res.bin };
    for (;;) {
      if (token !== this.#runToken) return;
      let r: QueryResult;
      try {
        r = await get<QueryResult>(`/api/runs/${encodeURIComponent(res.queryId)}`);
      } catch (err) {
        if (token === this.#runToken) this[target] = { ...this[target], phase: 'error', error: message(err) };
        return;
      }
      if (token !== this.#runToken) return;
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
    this.#cache.set(key, { run: this.run, histogram: this.histogram });
    while (this.#cache.size > CACHE_SIZE) this.#cache.delete(this.#cache.keys().next().value!);
  }

  #stopLive() {
    for (const id of this.#liveIds) del(`/api/runs/${encodeURIComponent(id)}`).catch(() => undefined);
    this.#liveIds = [];
  }

  cancel() {
    this.#runToken++;
    this.#dismissConfirm();
    this.#stopLive();
    this.run = { ...this.run, phase: 'cancelled', error: 'Cancelled.' };
    this.histogram = { ...this.histogram, phase: this.histogram.phase === 'done' ? 'done' : 'cancelled' };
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
