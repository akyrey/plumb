import { describe, expect, it } from 'vitest';
import { sourceLabel } from './sourceLabel';

describe('sourceLabel', () => {
  const sources = [{ name: 'application', label: 'API' }, { name: 'usage' }, { name: 'access', label: '' }];

  it('shows the label of a Log Source', () => {
    expect(sourceLabel(sources, 'application')).toBe('API');
  });

  it('falls back to the name without a label, or for an unknown source', () => {
    expect(sourceLabel(sources, 'usage')).toBe('usage');
    expect(sourceLabel(sources, 'access')).toBe('access');
    expect(sourceLabel(sources, 'other')).toBe('other');
    expect(sourceLabel(sources, '')).toBe('');
  });
});
