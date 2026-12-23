import { describe, expect, it } from 'vitest';
import {
  activeTab,
  closeTab,
  openTab,
  parseTabs,
  serializeTabs,
  singleTab,
  switchTab,
  tabFor,
  tabForSaved,
  relabelSaved,
  tabLabel,
  withActiveTrail,
  type Tabs,
} from './tabs';
import { adHocStep, current, newTrail, push, type Trail } from './trail';

const ctx = { env: 'staging', apps: [], range: { kind: 'relative' as const, ms: 3600000 } };
const trail = (label: string): Trail => newTrail(ctx, { ...adHocStep(), label });

/** Three tabs a, b, c with b active. */
function three(): Tabs {
  const a = singleTab(trail('a'));
  const abc = openTab(openTab(a, trail('b')), trail('c'));
  return switchTab(abc, abc.list[1].id);
}

const labels = (t: Tabs) => t.list.map(tabLabel);

describe('opening and switching', () => {
  it('starts with one active tab', () => {
    const t = singleTab(trail('a'));
    expect(labels(t)).toEqual(['a']);
    expect(tabLabel(activeTab(t))).toBe('a');
  });

  it('opens a tab right after the active one and activates it', () => {
    const t = openTab(three(), trail('new'));
    expect(labels(t)).toEqual(['a', 'b', 'new', 'c']);
    expect(tabLabel(activeTab(t))).toBe('new');
  });

  it('switches to a tab and ignores unknown ids', () => {
    const t = three();
    expect(tabLabel(activeTab(switchTab(t, t.list[2].id)))).toBe('c');
    expect(switchTab(t, 'nope')).toBe(t);
  });

  it('replaces the active Trail without touching the others or the input', () => {
    const before = three();
    const next = push(activeTab(before).trail, { ...adHocStep(), label: 'drill' });
    const after = withActiveTrail(before, next);
    expect(activeTab(after).trail.steps).toHaveLength(2);
    expect(activeTab(before).trail.steps).toHaveLength(1);
    expect(after.list[0]).toBe(before.list[0]);
  });
});

describe('tabs of a Saved Query', () => {
  const saved = (label: string): Trail => newTrail(ctx, { ...adHocStep(), label, queryId: 'errors' });

  it('finds the tab opened on it, drilled down or not, the active one first', () => {
    const t = openTab(three(), push(saved('Errors'), { ...adHocStep(), label: 'drill' }));
    expect(tabForSaved(switchTab(t, t.list[0].id), 'errors')).toBe(t.active);
    const twice = openTab(t, saved('Errors'));
    expect(tabForSaved(twice, 'errors')).toBe(twice.active);
    expect(tabForSaved(t, 'other')).toBeUndefined();
  });

  it('is not found by a query only drilled into', () => {
    const t = singleTab(push(trail('a'), current(saved('Errors'))));
    expect(tabForSaved(t, 'errors')).toBeUndefined();
  });

  it('follows a rename, except for steps with their own label', () => {
    const t = openTab(singleTab(saved('Errors')), saved('Account = 35'));
    expect(labels(relabelSaved(t, 'errors', 'Errors', 'Failures'))).toEqual(['Failures', 'Account = 35']);
  });
});

describe('closeTab', () => {
  it('activates the tab before the closed active one', () => {
    const t = three();
    const after = closeTab(t, activeTab(t).id)!;
    expect(labels(after)).toEqual(['a', 'c']);
    expect(tabLabel(activeTab(after))).toBe('a');
  });

  it('activates the next tab when the first one is closed while active', () => {
    const t = three();
    const after = closeTab(switchTab(t, t.list[0].id), t.list[0].id)!;
    expect(tabLabel(activeTab(after))).toBe('b');
  });

  it('keeps the active tab when another one is closed', () => {
    const t = three();
    expect(tabLabel(activeTab(closeTab(t, t.list[2].id)!))).toBe('b');
  });

  it('returns null for the last tab and ignores unknown ids', () => {
    const one = singleTab(trail('a'));
    expect(closeTab(one, one.active)).toBeNull();
    const t = three();
    expect(closeTab(t, 'nope')).toBe(t);
  });
});

describe('tabFor', () => {
  it('finds the tab that holds a Trail\'s current step', () => {
    const t = three();
    const c = t.list[2];
    expect(tabFor(t, c.trail)).toBe(c.id);
    expect(tabFor(t, trail('elsewhere'))).toBeUndefined();
  });
});

describe('tabLabel', () => {
  it('names a tab after the step its Trail started from', () => {
    const t = singleTab(trail('Server errors'));
    const drilled = withActiveTrail(t, push(activeTab(t).trail, { ...adHocStep(), label: 'by Account' }));
    expect(tabLabel(activeTab(drilled))).toBe('Server errors');
  });
});

describe('storage', () => {
  it('round-trips tabs', () => {
    const t = three();
    const back = parseTabs(serializeTabs(t))!;
    expect(labels(back)).toEqual(['a', 'b', 'c']);
    expect(back.active).toBe(t.active);
    expect(back.list[2].trail).toEqual(t.list[2].trail);
  });

  it('drops unreadable tabs and falls back to the first one', () => {
    const t = three();
    const raw = JSON.parse(serializeTabs(t));
    raw.list[1].trail = 'garbage';
    const back = parseTabs(JSON.stringify(raw))!;
    expect(labels(back)).toEqual(['a', 'c']);
    expect(back.active).toBe(back.list[0].id);
  });

  it('returns null for missing or invalid input', () => {
    expect(parseTabs(null)).toBeNull();
    expect(parseTabs('not json')).toBeNull();
    expect(parseTabs('{"list":[]}')).toBeNull();
  });
});
