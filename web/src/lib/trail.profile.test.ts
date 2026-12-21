import { describe, expect, it } from 'vitest';
import { adHocStep, current, decodeTrail, encodeTrail, newTrail } from './trail';

const ctx = { env: 'staging', apps: [], range: { kind: 'relative' as const, ms: 3_600_000 } };

describe('profile steps in links', () => {
  it('still opens links made before profiles existed', () => {
    const t = newTrail(ctx, adHocStep());
    const back = decodeTrail(encodeTrail(t))!;
    expect(current(back).profile).toBeUndefined();
    expect(current(back).mode).toBe('query');
  });

  it('keeps the profile field of a profile step', () => {
    const step = { ...adHocStep(), mode: 'profile' as const, profile: 'account', text: '' };
    expect(current(decodeTrail(encodeTrail(newTrail(ctx, step)))!)).toMatchObject({ mode: 'profile', profile: 'account' });
  });
});
