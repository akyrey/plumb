import type { ApiErrorBody } from './types';

/** ApiError carries the server's error envelope. */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
  ) {
    super(message);
  }
}

export function sessionToken(): string {
  const meta = document.querySelector<HTMLMetaElement>('meta[name="plumb-token"]');
  return meta?.content || (import.meta.env.VITE_PLUMB_TOKEN as string | undefined) || '';
}

export async function api<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, {
      method,
      headers: { 'Content-Type': 'application/json', 'X-Plumb-Token': sessionToken() },
      body: body === undefined ? undefined : JSON.stringify(body),
      signal,
    });
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err;
    throw new ApiError(0, 'network', 'Cannot reach plumb: is `plumb serve` still running?');
  }
  let payload: { data?: T; error?: ApiErrorBody };
  try {
    payload = await res.json();
  } catch {
    throw new ApiError(res.status, 'bad_response', `Unexpected response from plumb (HTTP ${res.status})`);
  }
  if (!res.ok || payload.error) {
    const e = payload.error ?? { code: 'unknown', message: `HTTP ${res.status}` };
    throw new ApiError(res.status, e.code, e.message);
  }
  return payload.data as T;
}

export const get = <T>(path: string, signal?: AbortSignal) => api<T>('GET', path, undefined, signal);
export const post = <T>(path: string, body: unknown, signal?: AbortSignal) => api<T>('POST', path, body, signal);
export const del = <T>(path: string) => api<T>('DELETE', path);
export const put = <T>(path: string, body?: unknown) => api<T>('PUT', path, body);

export function tailURL(spec: unknown): string {
  const q = new URLSearchParams({ token: sessionToken(), spec: JSON.stringify(spec) });
  return `/api/tail?${q}`;
}
