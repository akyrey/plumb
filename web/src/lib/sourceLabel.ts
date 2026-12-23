import type { LogSource } from './types';

/** What the UI calls the Log Source name: its label, else the name itself (as for "other"). */
export function sourceLabel(sources: readonly Pick<LogSource, 'name' | 'label'>[], name: string): string {
  return sources.find((s) => s.name === name)?.label || name;
}
