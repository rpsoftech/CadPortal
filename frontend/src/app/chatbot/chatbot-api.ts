import { HttpClient } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable } from 'rxjs';

/*
 * The chat bot module's screens talk only to its own API (/api/v1/chatbot), so the whole folder can go
 * into another app with the module. Types follow backend/chatbot/flow.go.
 */

export type NodeType =
  | 'message'
  | 'question'
  | 'condition'
  | 'check'
  | 'action'
  | 'api'
  | 'media'
  | 'set'
  | 'handoff'
  | 'end';

export interface Validate {
  pattern: string;
  error?: string;
  tries?: number;
}

export interface FollowUp {
  after: 'read' | 'delivered' | 'sent';
  wait_seconds: number;
  text: string;
}

export interface Rule {
  id: string;
  var: string;
  op: 'equals' | 'not_equals' | 'contains' | 'regex' | 'empty' | 'not_empty';
  value?: string;
}

export interface ApiMap {
  var: string;
  path: string;
}

export interface ApiStep {
  method: 'GET' | 'POST';
  url: string;
  body?: string;
  header?: string;
  secret?: string;
  timeout_seconds?: number;
  map?: ApiMap[];
}

export interface MediaStep {
  list: string;
  caption?: string;
  max?: number;
}

export interface Option {
  id: string;
  label: string;
  match?: string;
}

export interface FlowNode {
  id: string;
  type: NodeType;
  name?: string;
  x?: number;
  y?: number;
  text?: string;
  var?: string;
  save_to?: string;
  skip_if_known?: boolean;
  validate?: Validate;
  follow_up?: FollowUp;
  timeout_seconds?: number;
  rules?: Rule[];
  call?: string;
  args?: Record<string, string>;
  api?: ApiStep;
  media?: MediaStep;
  options?: Option[];
  buttons?: boolean;
  set_var?: string;
  value?: string;
  add?: boolean;
}

export interface FlowEdge {
  from: string;
  to: string;
  when?: string;
}

export interface Entry {
  id: string;
  match: 'code' | 'regex' | 'any';
  value?: string;
  node: string;
  restart?: boolean;
}

export interface FlowSettings {
  test_numbers?: string[];
  handoff_pattern?: string;
  handoff_text?: string;
  idle_seconds?: number;
  idle_nudge?: string;
  idle_end_text?: string;
}

export interface Graph {
  start: string;
  entries?: Entry[];
  nodes: FlowNode[];
  edges: FlowEdge[];
  settings: FlowSettings;
}

export interface Flow {
  id: number;
  key: string;
  name: string;
  on: boolean;
  trigger_code: string;
  trigger_pattern: string;
  starts_on: string;
  ends_on: string;
  extra_days: number;
  tz: string;
  graph: Graph;
  updated_at: string;
}

export type FlowInput = Omit<Flow, 'id' | 'updated_at'>;

export interface CatalogCall {
  key: string;
  label: string;
  outcomes?: string[];
}

export interface Catalog {
  fields: { key: string; label: string }[];
  checks: CatalogCall[];
  actions: CatalogCall[];
}

export interface BotSettings {
  secret_set: boolean;
  secret_last4: string;
  auto_reply_on: boolean;
  auto_reply_wait_seconds: number;
  auto_reply_text: string;
  built_in_auto_reply: string;
  api_hosts: string[];
  secrets: string[];
  handoff_numbers: string[];
  handoff_alert: string;
  built_in_handoff_alert: string;
}

export interface BotSettingsInput {
  secret?: string;
  auto_reply_on?: boolean;
  auto_reply_wait_seconds?: number;
  auto_reply_text?: string;
  api_hosts?: string[];
  handoff_numbers?: string[];
  handoff_alert?: string;
}

export interface Conversation {
  id: number;
  flow_id: number;
  flow_name: string;
  number: string;
  /** Their WhatsApp name, when a message gave one. */
  name: string;
  status: 'active' | 'paused' | 'done' | 'stopped';
  node_id: string;
  test: boolean;
  vars: Record<string, unknown>;
  last_text: string;
  started_at: string;
  updated_at: string;
}

export interface ChatLine {
  from: 'visitor' | 'bot' | 'staff';
  kind: string;
  text: string;
  at: string;
  /** The bot's messages only: empty while waiting to be sent. */
  delivery: '' | 'failed' | 'sent' | 'delivered' | 'read';
}

export interface ConversationDetail extends Conversation {
  lines: ChatLine[];
}

/** Someone who wrote while WhatsApp hides their phone number, so the bot cannot answer. */
export interface HiddenSender {
  lid: string;
  name: string;
  text: string;
  at: string;
}

export interface StepCount {
  node_id: string;
  reached: number;
  branches: Record<string, number>;
}

@Injectable({ providedIn: 'root' })
export class ChatbotApi {
  private readonly http = inject(HttpClient);
  private readonly base = '/api/v1/chatbot';

  catalog(): Observable<Catalog> {
    return this.http.get<Catalog>(`${this.base}/catalog`);
  }

  settings(): Observable<BotSettings> {
    return this.http.get<BotSettings>(`${this.base}/settings`);
  }

  saveSettings(body: BotSettingsInput): Observable<BotSettings> {
    return this.http.put<BotSettings>(`${this.base}/settings`, body);
  }

  saveSecret(name: string, value: string): Observable<BotSettings> {
    return this.http.put<BotSettings>(`${this.base}/secrets/${encodeURIComponent(name)}`, {
      value,
    });
  }

  flows(): Observable<Flow[]> {
    return this.http.get<Flow[]>(`${this.base}/flows`);
  }

  flow(id: number): Observable<Flow> {
    return this.http.get<Flow>(`${this.base}/flows/${id}`);
  }

  createFlow(body: FlowInput): Observable<Flow> {
    return this.http.post<Flow>(`${this.base}/flows`, body);
  }

  saveFlow(id: number, body: FlowInput): Observable<Flow> {
    return this.http.put<Flow>(`${this.base}/flows/${id}`, body);
  }

  deleteFlow(id: number): Observable<void> {
    return this.http.delete<void>(`${this.base}/flows/${id}`);
  }

  conversations(flowId: number, status = ''): Observable<Conversation[]> {
    const q = status ? `?status=${status}` : '';
    const path = flowId ? `flows/${flowId}/conversations` : 'conversations';
    return this.http.get<Conversation[]>(`${this.base}/${path}${q}`);
  }

  conversation(id: number): Observable<ConversationDetail> {
    return this.http.get<ConversationDetail>(`${this.base}/conversations/${id}`);
  }

  hiddenSenders(): Observable<HiddenSender[]> {
    return this.http.get<HiddenSender[]>(`${this.base}/hidden-senders`);
  }

  stats(flowId: number, test = false): Observable<StepCount[]> {
    return this.http.get<StepCount[]>(
      `${this.base}/flows/${flowId}/stats${test ? '?test=true' : ''}`,
    );
  }

  handBack(conversationId: number): Observable<{ ok: boolean }> {
    return this.http.post<{ ok: boolean }>(
      `${this.base}/conversations/${conversationId}/hand-back`,
      {},
    );
  }
}
