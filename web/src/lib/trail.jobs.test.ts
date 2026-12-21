import { describe, expect, it } from 'vitest';
import type { SavedQuery } from './types';
import { adHocStep, current, decodeTrail, encodeTrail, jobsStep, newTrail, openJobName, setStepView, stepFromSaved, INSIGHTS_ROW_LIMIT } from './trail';

const ctx = { env: 'production', apps: [], range: { kind: 'relative' as const, ms: 3600000 } };

describe('Jobs steps', () => {
  it('lists every Job of the Context, at the row maximum', () => {
    const s = jobsStep();
    expect(s).toMatchObject({ label: 'Jobs', text: '', sources: [], filters: [], mode: 'jobs', limit: INSIGHTS_ROW_LIMIT });
  });

  it('drills into one job name as a new step running the same query', () => {
    const t = openJobName(newTrail(ctx, jobsStep()), 'SyncOrderToWarehouse');
    const s = current(t);
    expect(t.steps).toHaveLength(2);
    expect(s).toMatchObject({ label: 'Jobs · SyncOrderToWarehouse', jobName: 'SyncOrderToWarehouse', mode: 'jobs', text: '' });
    expect(s.id).not.toBe(t.steps[0].id);
  });

  it('opens a Saved Query with view: jobs as a Jobs step over its filters', () => {
    const q: SavedQuery = { id: 'account-jobs', name: 'Jobs of an Account', view: 'jobs', query: 'filter ctx.account_id = 35' };
    expect(stepFromSaved(q)).toMatchObject({ mode: 'jobs', limit: INSIGHTS_ROW_LIMIT, text: 'filter ctx.account_id = 35' });
    expect(stepFromSaved(q).view).toBeUndefined();
  });

  it('round-trips its view settings through the URL', () => {
    const t = setStepView(openJobName(newTrail(ctx, jobsStep()), 'Mail'), { jobFilter: 'stuck', jobSort: { key: 'duration', desc: true } });
    const back = decodeTrail(encodeTrail(t))!;
    expect(current(back)).toMatchObject({ mode: 'jobs', jobName: 'Mail', jobFilter: 'stuck', jobSort: { key: 'duration', desc: true } });
  });

  it('rejects unknown Jobs settings from a link', () => {
    const bad = (patch: object) => decodeTrail(encodeTrail(newTrail(ctx, { ...jobsStep(), ...patch })));
    expect(bad({ jobFilter: 'nope' })).toBeNull();
    expect(bad({ jobSort: { key: 'nope', desc: true } })).toBeNull();
    expect(bad({ jobSort: { key: 'runs', desc: 'yes' } })).toBeNull();
    expect(bad({ jobName: 7 })).toBeNull();
    expect(bad({ mode: 'other' })).toBeNull();
  });

  it('still reads links made before Jobs existed', () => {
    const old = newTrail(ctx, adHocStep());
    expect(decodeTrail(encodeTrail(old))).toEqual(old);
  });
});
