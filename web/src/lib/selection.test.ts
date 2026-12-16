import { describe, expect, it } from 'vitest';
import { isChecked, selectionSummary, toggled, type PickerItem } from './selection';

const items: PickerItem[] = [
  { name: 'access', label: 'Access' },
  { name: 'usage', label: 'Usage' },
  { name: 'application', label: 'Application' },
];
const all = items.map((i) => i.name);

describe('toggled', () => {
  it('turns one off from "all"', () => {
    expect(toggled(all, [], 'usage')).toEqual(['access', 'application']);
  });

  it('turns one back on, collapsing to "all" when every item is on', () => {
    expect(toggled(all, ['access'], 'usage')).toEqual(['access', 'usage']);
    expect(toggled(all, ['access', 'application'], 'usage')).toEqual([]);
  });

  it('keeps at least one item', () => {
    expect(toggled(all, ['access'], 'access')).toBeNull();
  });
});

describe('isChecked', () => {
  it('treats an empty selection as all', () => {
    expect(isChecked([], 'usage')).toBe(true);
    expect(isChecked(['access'], 'usage')).toBe(false);
  });
});

describe('selectionSummary', () => {
  it('names all, one or two, then counts', () => {
    expect(selectionSummary(items, [], 'sources')).toBe('All sources (3)');
    expect(selectionSummary(items, ['usage'], 'sources')).toBe('Usage');
    expect(selectionSummary(items, ['usage', 'access'], 'sources')).toBe('Access, Usage');
    const more = [...items, { name: 'jobs', label: 'Jobs' }];
    expect(selectionSummary(more, ['usage', 'access', 'jobs'], 'sources')).toBe('3 of 4 sources');
  });

  it('falls back to the name for unknown items', () => {
    expect(selectionSummary(items, ['gone'], 'sources')).toBe('gone');
  });
});
