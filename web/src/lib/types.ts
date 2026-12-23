// Mirrors of the Go API types (internal/httpapi, internal/config).

import type { ConfigSourceView } from './configSource';

export type FieldType = 'string' | 'int' | 'enum';

export interface Match {
  equals?: Record<string, string>;
  prefix?: Record<string, string>;
  /** Log Sources only (Go syntax); never in the timeline.jobs matches. */
  regex?: Record<string, string>;
  present?: string[];
}

export interface LogSource {
  name: string;
  label?: string;
  match: Match;
  defaultColumns?: string[];
}

export interface CanonicalField {
  label?: string;
  type: FieldType;
  values?: string[];
  paths?: Record<string, string>;
  composite?: string[];
}

export interface Param {
  name: string;
  label?: string;
  type?: FieldType;
  field?: string;
  values?: string[];
  default?: string;
  required?: boolean;
}

export interface FollowUp {
  on: string;
  label: string;
  query: string;
  bind?: Record<string, string>;
  requestSet?: boolean;
}

export interface SavedQuery {
  id: string;
  name: string;
  description?: string;
  tags?: string[];
  sources?: string[];
  params?: Param[];
  query: string;
  followUps?: FollowUp[];
  /** How the query opens (docs/adr/0004); jobs opens the Jobs view (docs/adr/0005). */
  view?: StepView | 'jobs';
}

export type StepView = 'table' | 'timeline';

/** Mirrors config.Timeline: how to draw a Request Timeline. */
export interface TimelineConfig {
  request?: { source: string; duration: { path: string; unit: 's' | 'ms' } };
  jobs?: { id: string; name?: string; start: Match; end: Match; failed?: Match; stuckAfterMs?: number };
}

/** Thresholds over which a board row is flagged; absent or 0 never flags. */
export interface BoardThresholds {
  serverErrorPercent?: number;
  clientErrorPercent?: number;
  p50Ms?: number;
  p95Ms?: number;
  p99Ms?: number;
}

/** Mirrors httpapi.boardSummary: the Endpoint health board (docs/adr/0006). */
export interface BoardConfig {
  name: string;
  source: string;
  latency: { path: string; unit: 's' | 'ms' };
  trend?: boolean;
  failing?: string;
  minRequests?: number;
  thresholds: BoardThresholds;
  /** Columns an Endpoint is grouped by: the endpoint field's parts. */
  endpointColumns: string[];
}

/** Mirrors httpapi.profilesSummary: profiles (D55), defaults applied. */
export interface ProfilesConfig {
  /** Log Source with one entry per Request. */
  source: string;
  /** Canonical Fields a profile can be opened for. */
  fields: string[];
  /** Saved Query opened on the failing Requests, as a Request Set. */
  failing?: string;
  /** Per profiled field, the Log Sources its exceptions are read from; absent: none. */
  exceptionSources: Record<string, string[]>;
  /** Columns an Endpoint is grouped by: the endpoint field's parts. */
  endpointColumns: string[];
}

export interface ConfigSummary {
  dir: string;
  region: string;
  sources: LogSource[];
  canonicalFields: Record<string, CanonicalField>;
  guardrails: { defaultRangeMs: number; confirmRangeOverMs: number; requestSetCap: number };
  queries: SavedQuery[];
  requestIdField: string;
  timeline?: TimelineConfig;
  board?: BoardConfig;
  profiles?: ProfilesConfig;
}

export interface App {
  name: string;
  label: string;
  logGroup: string;
  arn: string;
}

export interface Environment {
  name: string;
  label: string;
  danger: boolean;
  apps: App[];
}

export interface Catalog {
  environments: Environment[];
  /** Log groups left out because an earlier pattern already gave their App name. */
  warnings?: string[];
}

export interface ApiErrorBody {
  code: string;
  message: string;
}

export interface Identity {
  account: string;
  arn: string;
  userId: string;
  region: string;
}

export type LoginState = 'idle' | 'pending' | 'signed_in' | 'failed';

/** Progress of an AWS SSO sign-in started from the UI. */
export interface LoginStatus {
  state: LoginState;
  userCode?: string;
  verificationUrl?: string;
  expiresAt?: string;
  error?: string;
}

export interface Bootstrap {
  /** The running build's version ("dev" for local builds). */
  version: string;
  identity?: Identity;
  identityError?: ApiErrorBody;
  /** True when plumb can sign in to AWS SSO (false in demo mode). */
  canSignIn: boolean;
  /** True when AWS sessions can be managed from the UI (false in demo mode). */
  canConfigure: boolean;
  /** The AWS session in use, if any. */
  awsSession?: { id: string; alias: string };
  config: ConfigSummary;
  configError?: string;
  /** Where the team config comes from; a git source is read-only. */
  configSource: ConfigSourceView;
  catalog?: Catalog;
  catalogError?: ApiErrorBody;
  favourites: string[];
}

export type Op = 'eq' | 'neq' | 'in' | 'absent';

export interface Filter {
  field: string;
  raw?: boolean;
  op: Op;
  values: string[];
}

export interface QueryInput {
  text: string;
  params?: Param[];
  paramValues?: Record<string, string>;
  sources?: string[];
  filters?: Filter[];
  /** The Canonical Field a profile step summarises (D55). */
  profile?: string;
}

export type Row = Record<string, string>;

export type QueryStatus = 'Scheduled' | 'Running' | 'Complete' | 'Failed' | 'Cancelled' | 'Timeout' | 'Unknown';

export interface QueryStats {
  bytesScanned: number;
  recordsMatched: number;
  recordsScanned: number;
}

export interface QueryResult {
  status: QueryStatus;
  fields: string[];
  rows: Row[];
  stats: QueryStats;
}

export interface RunResponse {
  queryId: string;
  query: string;
  bin?: string;
}

export interface RequestSet {
  ids: string[];
  total: number;
  saturated: boolean;
  query: string;
}

export interface HistoryEntry {
  id: number;
  createdAt: string;
  environment: string;
  title: string;
  query: string;
  trail: string;
}

export interface SavedTrail {
  id: number;
  createdAt: string;
  name: string;
  trail: string;
}

export interface TailEvent {
  timestamp: number;
  logGroup: string;
  message: string;
  source?: string;
}

export interface TailTranslation {
  pattern: string;
  dropped: string[] | null;
}

/** Where plumb signs in through AWS SSO (mirrors config.SSO). */
export interface SSOSettings {
  startUrl: string;
  region: string;
  accountId: string;
  roleName: string;
}

/** The AWS connection (mirrors awsx.Settings). */
export interface AwsSettings {
  sso: SSOSettings;
  /** Region of the log groups; empty means the SSO region. */
  region?: string;
}

/** A saved AWS connection under an alias (mirrors awsx.NamedSession). */
export interface AwsSession {
  id: string;
  alias: string;
  settings: AwsSettings;
  /** The team session from plumb.yaml, which is edited there. */
  readOnly?: boolean;
  /** True when the account and role cannot be chosen (plumb.yaml sets both). */
  roleFixed?: boolean;
}

/** An AWS account the signed-in user can open (mirrors awsx.Account). */
export interface AwsAccount {
  id: string;
  name: string;
  email?: string;
}

export interface AwsSessionsView {
  sessions: AwsSession[];
  /** Id of the session in use; empty when none is. */
  active: string;
}
