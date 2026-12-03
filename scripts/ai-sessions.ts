import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { homedir } from 'node:os';
import { basename, join } from 'node:path';

export type MaskKind =
  | 'private_key'
  | 'api_key'
  | 'token'
  | 'secret_value'
  | 'url_password'
  | 'email'
  | 'home_user'
  | 'word';

export interface MaskOptions {
  homeUser: string;
  words: string[];
}

export type SessionEvent =
  | { kind: 'user'; text: string }
  | { kind: 'assistant'; text: string }
  | { kind: 'tool'; name: string; input: Record<string, unknown> };

export interface Session {
  id: string;
  start: string | null;
  end: string | null;
  title: string | null;
  events: SessionEvent[];
}

export interface IndexRow {
  file: string;
  source: string;
  session: Session;
}

export interface ManualRecord {
  file: string;
  title: string;
}

const MASK_KINDS: MaskKind[] = [
  'private_key',
  'api_key',
  'token',
  'secret_value',
  'url_password',
  'email',
  'home_user',
  'word',
];
const TOOL_LINE_LIMIT = 150;
const SHORT_WORD_LENGTH = 3;
const LABEL = /\[MASKED_[A-Z_]+\]/g;
// A hash has a digit and a letter, so that a phone number is not taken for one.
const HASH = /\b(?=[0-9a-f]*[0-9])(?=[0-9a-f]*[a-f])[0-9a-f]{7,40}\b/g;
const PROTECTED = new RegExp(`(${LABEL.source}|${HASH.source})`, 'g');

function label(kind: MaskKind): string {
  return `[MASKED_${kind.toUpperCase()}]`;
}

// Each pattern captures what must stay in front of the secret as group 1.
const SECRET_PATTERNS: [MaskKind, RegExp][] = [
  [
    'private_key',
    /()-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----/g,
  ],
  ['api_key', /()sk-ant-[A-Za-z0-9_-]{6,}/g],
  ['api_key', /((?<![A-Za-z0-9]))sk-[A-Za-z0-9_-]{20,}/g],
  ['api_key', /((?<![A-Za-z0-9]))[sr]k_(?:live|test)_[A-Za-z0-9]{10,}/g],
  ['api_key', /()AKIA[A-Z0-9]{16}/g],
  ['api_key', /()AIza[A-Za-z0-9_-]{35}/g],
  ['token', /()gh[opsur]_[A-Za-z0-9]{20,}/g],
  ['token', /()github_pat_[A-Za-z0-9_]{20,}/g],
  ['token', /()npm_[A-Za-z0-9]{36}/g],
  ['token', /()xox[abeprs]-[A-Za-z0-9-]{10,}/g],
  ['token', /()glpat-[A-Za-z0-9_-]{20,}/g],
  ['token', /()eyJ[A-Za-z0-9_-]{5,}\.[A-Za-z0-9_-]{5,}\.[A-Za-z0-9_-]{5,}/g],
  ['token', /(\bBearer\s+)[A-Za-z0-9._~+/=-]{16,}/gi],
  ['url_password', /(\b[a-z][a-z0-9+.-]*:\/\/[^\s:@/]+:)(?!\[MASKED_)[^\s@/]+(?=@)/gi],
  [
    'secret_value',
    /(\b[A-Z0-9_]*(?:KEY|TOKEN|SECRET|PASSWORD)=\\?["'])(?!\$|\[MASKED_)[^"'\\\n]{6,}/g,
  ],
  [
    'secret_value',
    /(\b[A-Z0-9_]*(?:KEY|TOKEN|SECRET|PASSWORD)=)(?!\$|\[MASKED_)[^\s"'`\;,&|()<>]{6,}/g,
  ],
  ['secret_value', /(\bx-api-key["']?\s*[:=]\s*["']?)(?!\$|\[MASKED_)[^\s"'`\;,]{6,}/gi],
  [
    'email',
    /()[\p{L}\p{N}._%+-]+(?:@|%40)(?:[\p{L}\p{N}-]+\.)+[A-Za-z]{2,}(?![\p{L}\p{N}])/gu,
  ],
];

function foldCluster(cluster: string): string {
  return cluster.normalize('NFC').replace(/[İIı]/g, 'i').toLowerCase();
}

function fold(text: string): string {
  return (text.match(/\P{M}\p{M}*|\p{M}+/gu) ?? []).map(foldCluster).join('');
}

function escapeRegExp(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

function wordPattern(word: string): string {
  const folded = fold(word);
  const body = folded.split(/\s+/).map(escapeRegExp).join('\\s+');
  if (Array.from(folded).length > SHORT_WORD_LENGTH) {
    return body;
  }
  return `(?:(?<![\\p{L}\\p{N}])|(?<=\\\\[nrt]))${body}(?![\\p{L}\\p{N}])`;
}

function replaceFolded(text: string, pattern: RegExp, replacement: string): string {
  let folded = '';
  const starts: number[] = [];
  const ends: number[] = [];
  for (const match of text.matchAll(/\P{M}\p{M}*|\p{M}+/gu)) {
    const cluster = foldCluster(match[0]);
    for (let unit = 0; unit < cluster.length; unit += 1) {
      starts.push(match.index);
      ends.push(match.index + match[0].length);
    }
    folded += cluster;
  }
  let result = '';
  let position = 0;
  for (const match of folded.matchAll(pattern)) {
    result += text.slice(position, starts[match.index]) + replacement;
    position = ends[match.index + match[0].length - 1];
  }
  return result + text.slice(position);
}

function maskNames(text: string, kind: MaskKind, names: string[]): string {
  const folded = names.map(fold).filter((name) => name !== '');
  if (folded.length === 0) {
    return text;
  }
  const longestFirst = [...names]
    .filter((name) => fold(name) !== '')
    .sort((first, second) => second.length - first.length);
  const pattern = new RegExp(longestFirst.map(wordPattern).join('|'), 'gu');
  return text
    .split(PROTECTED)
    .map((segment, index) => {
      if (index % 2 === 0) {
        return replaceFolded(segment, pattern, label(kind));
      }
      return folded.includes(segment) ? label(kind) : segment;
    })
    .join('');
}

export function parseMaskWords(content: string): string[] {
  const words = new Map<string, string>();
  for (const line of content.replace(/^\uFEFF/, '').split(/\r?\n/)) {
    const word = line.trim();
    if (word !== '' && !words.has(fold(word))) {
      words.set(fold(word), word);
    }
  }
  return [...words.values()].sort((first, second) => second.length - first.length);
}

export function maskText(text: string, options: MaskOptions): string {
  let masked = text;
  for (const [kind, pattern] of SECRET_PATTERNS) {
    masked = masked.replace(pattern, (_match, kept: string) => kept + label(kind));
  }
  masked = maskNames(masked, 'home_user', [options.homeUser]);
  return maskNames(masked, 'word', options.words);
}

export function countMasks(text: string): Record<MaskKind, number> {
  const counts = Object.fromEntries(MASK_KINDS.map((kind) => [kind, 0])) as Record<
    MaskKind,
    number
  >;
  for (const kind of MASK_KINDS) {
    counts[kind] = text.split(label(kind)).length - 1;
  }
  return counts;
}

export function isMainSessionFile(name: string): boolean {
  return /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}\.jsonl$/.test(name);
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function parseLine(line: string): Record<string, unknown> | null {
  try {
    const value: unknown = JSON.parse(line);
    return isRecord(value) ? value : null;
  } catch {
    return null;
  }
}

function textBlocks(content: unknown): string {
  if (typeof content === 'string') {
    return content;
  }
  if (!Array.isArray(content)) {
    return '';
  }
  return content
    .filter((block) => isRecord(block) && block.type === 'text')
    .map((block) => String(block.text ?? ''))
    .join('\n\n');
}

function cleanUserText(text: string): string {
  return text
    .replace(/<system-reminder>[\s\S]*?<\/system-reminder>/g, '')
    .replace(/<\/?pasted_content\b[^>]*>/g, '')
    .replace(/<command-message>[\s\S]*?<\/command-message>\s*/g, '')
    .replace(/<command-name>([\s\S]*?)<\/command-name>/g, '$1')
    .replace(/\s*<command-args>([\s\S]*?)<\/command-args>/g, ' $1')
    .trim();
}

function isHuman(origin: unknown): boolean {
  return isRecord(origin) && origin.kind === 'human';
}

function userText(record: Record<string, unknown>): string {
  if (record.type === 'attachment') {
    const attachment = record.attachment;
    const isPrompt =
      isRecord(attachment) && attachment.type === 'queued_command' && isHuman(attachment.origin);
    return isPrompt ? cleanUserText(textBlocks(attachment.prompt)) : '';
  }
  if (record.isMeta === true || record.isCompactSummary === true || !isHuman(record.origin)) {
    return '';
  }
  return isRecord(record.message) ? cleanUserText(textBlocks(record.message.content)) : '';
}

function assistantEvents(record: Record<string, unknown>): SessionEvent[] {
  const content = isRecord(record.message) ? record.message.content : null;
  const blocks = Array.isArray(content) ? content.filter(isRecord) : [];
  const events: SessionEvent[] = [];
  for (const block of blocks) {
    if (block.type === 'text' && typeof block.text === 'string' && block.text.trim() !== '') {
      events.push({ kind: 'assistant', text: block.text.trim() });
    }
    if (block.type === 'tool_use') {
      const input = isRecord(block.input) ? block.input : {};
      events.push({ kind: 'tool', name: String(block.name), input });
    }
  }
  return events;
}

export function parseSession(id: string, jsonl: string): Session {
  const session: Session = { id, start: null, end: null, title: null, events: [] };
  const seen = new Set<unknown>();
  for (const line of jsonl.split('\n')) {
    const record = parseLine(line);
    if (record === null || record.isSidechain === true) {
      continue;
    }
    if (record.uuid !== undefined) {
      if (seen.has(record.uuid)) {
        continue;
      }
      seen.add(record.uuid);
    }
    if (typeof record.timestamp === 'string') {
      session.start ??= record.timestamp;
      session.end = record.timestamp;
    }
    if (record.type === 'custom-title' && typeof record.customTitle === 'string') {
      session.title = record.customTitle;
    }
    if (record.type === 'user' || record.type === 'attachment') {
      const text = userText(record);
      if (text !== '') {
        session.events.push({ kind: 'user', text });
      }
    }
    if (record.type === 'assistant') {
      session.events.push(...assistantEvents(record));
    }
  }
  return session;
}

function maskDeep(value: unknown, options: MaskOptions): unknown {
  if (typeof value === 'string') {
    return maskText(value, options);
  }
  if (Array.isArray(value)) {
    return value.map((item) => maskDeep(item, options));
  }
  if (isRecord(value)) {
    return Object.fromEntries(
      Object.entries(value).map(([key, item]) => [key, maskDeep(item, options)])
    );
  }
  return value;
}

const TOOL_FIELDS: Record<string, string[]> = {
  Bash: ['command'],
  Read: ['file_path'],
  Write: ['file_path'],
  Edit: ['file_path'],
  Agent: ['subagent_type', 'description'],
  Skill: ['skill', 'args'],
  WebFetch: ['url'],
  WebSearch: ['query'],
  ToolSearch: ['query'],
};

// Strings are masked before JSON.stringify: an escaped line break would put a
// letter in front of a short mask word and hide it from the whole-word rule.
export function toolLine(
  name: string,
  input: Record<string, unknown>,
  options: MaskOptions
): string {
  const fields = Object.hasOwn(TOOL_FIELDS, name) ? TOOL_FIELDS[name] : null;
  const summary =
    fields === null
      ? JSON.stringify(maskDeep(input, options))
      : fields
          .map((field) => input[field])
          .filter((value) => typeof value === 'string' && value !== '')
          .join(': ');
  const body = maskText(summary === '' ? name : `${name}: ${summary}`, options)
    .replace(/\s+/g, ' ')
    .replaceAll('`', "'")
    .trim();
  const limit = TOOL_LINE_LIMIT - Array.from('- ``').length;
  const points = Array.from(body);
  const cut = points.length > limit ? `${points.slice(0, limit - 1).join('')}…` : body;
  return `- \`${cut}\``;
}

export function sessionFileName(session: Session): string {
  const date =
    session.start === null ? 'undated' : new Date(session.start).toISOString().slice(0, 10);
  return `${date}-${session.id.slice(0, 8)}.md`;
}

export function renderSession(session: Session, options: MaskOptions): string {
  const title = session.title ?? `Oturum ${session.id.slice(0, 8)}`;
  const parts = [`# ${maskText(title, options).replace(/\s+/g, ' ')}`];
  parts.push(`Başlangıç: ${session.start ?? '-'}, bitiş: ${session.end ?? '-'} (UTC)`);
  if (session.events.length === 0) {
    parts.push('Dışa aktarılacak mesaj yok.');
  }
  let speaker = '';
  let previousKind = '';
  for (const event of session.events) {
    const nextSpeaker = event.kind === 'user' ? 'Ben' : 'Asistan';
    if (nextSpeaker !== speaker) {
      parts.push(`## ${nextSpeaker}`);
      speaker = nextSpeaker;
      previousKind = '';
    }
    if (event.kind !== 'tool') {
      parts.push(maskText(event.text, options));
    } else {
      const line = toolLine(event.name, event.input, options);
      if (previousKind === 'tool') {
        parts[parts.length - 1] += `\n${line}`;
      } else {
        parts.push(line);
      }
    }
    previousKind = event.kind;
  }
  return `${parts.join('\n\n').trimEnd()}\n`;
}

function formatMinute(timestamp: string | null): string {
  if (timestamp === null) {
    return '-';
  }
  return new Date(timestamp).toISOString().slice(0, 16).replace('T', ' ');
}

export function renderIndex(
  rows: IndexRow[],
  options: MaskOptions,
  manualRecords: ManualRecord[] = []
): string {
  const lines = [
    '# Oturumlar',
    '',
    '`make ai-sessions` ile üretildi; elle düzenlenmez. Saatler UTC.',
    '',
    '| Dosya | Kaynak | Başlangıç | Başlık | Mesajlarım | Araç çağrısı |',
    '| --- | --- | --- | --- | --- | --- |',
  ];
  for (const { file, source, session } of rows) {
    const title = maskText(session.title ?? '-', options)
      .replace(/\s+/g, ' ')
      .replaceAll('|', '\\|');
    const userCount = session.events.filter((event) => event.kind === 'user').length;
    const toolCount = session.events.filter((event) => event.kind === 'tool').length;
    lines.push(
      `| [${file}](${file}) | ${source} | ${formatMinute(session.start)} | ${title} ` +
        `| ${userCount} | ${toolCount} |`
    );
  }
  if (manualRecords.length > 0) {
    lines.push('', 'Elle eklenen kayıtlar:', '');
    lines.push(...manualRecords.map(({ file, title }) => `- [${file}](${file}): ${title}`));
  }
  return `${lines.join('\n')}\n`;
}

// The scan shares no pattern with maskText, so a hole in one does not hide in
// the other. It prefers a false alarm to a miss.
const SCAN_PATTERNS = [
  /[^\s@\[\]"'`<>()]@[^\s@"'`<>()]+\.[a-z]{2,}/i,
  /%40[a-z0-9-]+\.[a-z]{2,}/i,
  /PRIVATE KEY-----/,
  /\bsk-[a-z0-9]{2,}[-_a-z0-9]{8,}/i,
  /sk-ant-\w/i,
  /(?:gh[a-z]|npm|glpat|github_pat|xox[a-z])[-_][a-z0-9-]{12,}/i,
  /\b(?:AKIA|ASIA|AIza)[A-Za-z0-9_-]{12,}/,
  /\beyJ[\w-]{8,}\.[\w-]{4,}/,
  /\bbearer\s+[\w.+/=-]{12,}/i,
  /:\/\/[^\s:@/]+:[^\s@/]+@/,
  /(?:password|passwd|secret|api[_-]?key|token)\\?["']?\s*[=:]\s*\\?["']?[\w+/=-]{8,}/i,
  /(?=[\w+=]*[a-z])(?=[\w+=]*[A-Z])(?=[\w+=]*[0-9])(?=[A-Za-z0-9+=]{32,})/,
];

function plain(text: string): string {
  return text
    .normalize('NFKD')
    .replace(/\p{M}/gu, '')
    .toLowerCase()
    .replaceAll('ı', 'i');
}

function hasPlainName(line: string, name: string): boolean {
  const needle = plain(name);
  if (needle === '') {
    return false;
  }
  if (needle.length > SHORT_WORD_LENGTH) {
    return line.includes(needle);
  }
  return line.split(/[^\p{L}\p{N}]+/u).includes(needle);
}

export function scanText(text: string, options: MaskOptions): number[] {
  const names = [options.homeUser, ...options.words];
  const found: number[] = [];
  text.split('\n').forEach((line, index) => {
    const rest = line.replace(LABEL, ' ').replace(HASH, ' ');
    const folded = plain(rest);
    const isDirty =
      SCAN_PATTERNS.some((pattern) => pattern.test(rest)) ||
      names.some((name) => hasPlainName(folded, name));
    if (isDirty) {
      found.push(index + 1);
    }
  });
  return found;
}

const PROJECT_FOLDERS: [string, string][] = [
  ['smart-campaign-composer', '-Users-Shared-smart-campaign-composer'],
  ['scc-frontend', '-Users-Shared-scc-frontend'],
];
const OUTPUT_FOLDER = join(import.meta.dirname, '..', 'ai-sessions');
// Kept in the folder by hand. The export only links them; the scan reads them.
const MANUAL_RECORDS: ManualRecord[] = [
  { file: 'codex-review.md', title: 'İkinci model incelemesi (Codex), prompt ve cevap' },
];
const GENERATED_FILE = /^(?:\d{4}-\d{2}-\d{2}|undated)-[0-9a-f]{8}\.md$/;

function loadOptions(): MaskOptions {
  const maskFile = join(homedir(), 'scc-mask.txt');
  if (!existsSync(maskFile)) {
    throw new Error('~/scc-mask.txt is missing; nothing is exported without it');
  }
  return {
    homeUser: basename(homedir()),
    words: parseMaskWords(readFileSync(maskFile, 'utf8')),
  };
}

function loadRows(): IndexRow[] {
  const rows: IndexRow[] = [];
  for (const [source, folder] of PROJECT_FOLDERS) {
    const path = join(homedir(), '.claude', 'projects', folder);
    if (!existsSync(path)) {
      throw new Error(`Claude project folder ${folder} is missing`);
    }
    for (const name of readdirSync(path).filter(isMainSessionFile)) {
      const session = parseSession(
        basename(name, '.jsonl'),
        readFileSync(join(path, name), 'utf8')
      );
      rows.push({ file: sessionFileName(session), source, session });
    }
  }
  return rows.sort(
    (first, second) =>
      (first.session.start ?? '').localeCompare(second.session.start ?? '') ||
      first.file.localeCompare(second.file)
  );
}

function runExport(): void {
  const options = loadOptions();
  const rows = loadRows();
  const outputs = rows.map((row) => ({
    name: row.file,
    content: renderSession(row.session, options),
  }));
  outputs.push({ name: 'INDEX.md', content: renderIndex(rows, options, MANUAL_RECORDS) });

  mkdirSync(OUTPUT_FOLDER, { recursive: true });
  for (const name of readdirSync(OUTPUT_FOLDER).filter((file) => GENERATED_FILE.test(file))) {
    rmSync(join(OUTPUT_FOLDER, name));
  }
  for (const { name, content } of outputs) {
    writeFileSync(join(OUTPUT_FOLDER, name), content);
  }
  const counts = countMasks(outputs.map((output) => output.content).join('\n'));
  console.log(`sessions: ${rows.length}`);
  for (const kind of MASK_KINDS) {
    console.log(`${kind}: ${counts[kind]}`);
  }
}

function runScan(): void {
  const options = loadOptions();
  const findings = readdirSync(OUTPUT_FOLDER).flatMap((name) =>
    scanText(readFileSync(join(OUTPUT_FOLDER, name), 'utf8'), options).map(
      (line) => `ai-sessions/${name}:${line}`
    )
  );
  console.log(findings.length === 0 ? 'no findings' : findings.join('\n'));
  process.exitCode = findings.length === 0 ? 0 : 1;
}

if (import.meta.main) {
  if (process.argv[2] === 'scan') {
    runScan();
  } else {
    runExport();
  }
}
