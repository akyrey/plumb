import { describe, expect, it } from 'vitest';
import { tokenize } from './insightsSyntax';

const types = (q: string) => tokenize(q).map((t) => `${t.type}:${t.text}`);

describe('tokenize', () => {
  it('tells commands, functions, keywords and fields apart', () => {
    expect(types('stats count(*) as n by route\n| sort n desc')).toEqual([
      'command:stats', 'function:count', 'punctuation:(', 'operator:*', 'punctuation:)', 'keyword:as', 'field:n', 'keyword:by', 'field:route',
      'pipe:|', 'command:sort', 'field:n', 'keyword:desc',
    ]);
  });

  it('reads literals whole, pipes and escapes included', () => {
    expect(types('filter @message like /a\\/|b/ and x = "a\\"|b" and `a|b` = 1')).toEqual([
      'command:filter', 'field:@message', 'keyword:like', 'regex:/a\\/|b/', 'keyword:and', 'field:x', 'operator:=', 'string:"a\\"|b"',
      'keyword:and', 'field:`a|b`', 'operator:=', 'number:1',
    ]);
  });

  it('reads a slash as division between values and as a regex in parse', () => {
    expect(types('fields a / b / c')).toContain('operator:/');
    expect(types('parse @message /(?<x>.*)/')).toContain('regex:/(?<x>.*)/');
  });

  it('reads variables, comments, dotted paths and durations', () => {
    expect(types('# first | note\nfilter {{ account }} and ctx.user.id = 7\n| stats count(*) by bin(5m)')).toEqual(
      expect.arrayContaining(['comment:# first | note', 'command:filter', 'variable:{{ account }}', 'field:ctx.user.id', 'number:5m']),
    );
  });

  it('marks what is never closed', () => {
    expect(tokenize('filter x = "abc').at(-1)).toMatchObject({ type: 'string', open: true });
    expect(tokenize('filter {{acc').at(-1)).toMatchObject({ type: 'variable', open: true });
  });

  it('covers every character but white space', () => {
    const q = 'filter a.b[0] != -1.5 and {x} | ???';
    expect(tokenize(q).map((t) => t.text).join('')).toBe(q.replace(/\s/g, ''));
  });
});
