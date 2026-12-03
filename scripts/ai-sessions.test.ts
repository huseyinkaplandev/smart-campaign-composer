import assert from 'node:assert/strict';
import { describe, it } from 'node:test';

import {
  countMasks,
  isMainSessionFile,
  maskText,
  parseMaskWords,
  parseSession,
  renderIndex,
  renderSession,
  scanText,
  sessionFileName,
  toolLine,
} from './ai-sessions.ts';
import type { IndexRow, MaskKind, MaskOptions, Session, SessionEvent } from './ai-sessions.ts';

const HOME = 'zeynepk';
const KINDS: MaskKind[] = [
  'private_key',
  'api_key',
  'token',
  'secret_value',
  'url_password',
  'email',
  'home_user',
  'word',
];

const ANTHROPIC_KEY = 'sk-ant-' + 'api03-' + 'a1B2'.repeat(10);
const OTHER_SK_KEY = 'sk-' + 'Ab12'.repeat(6);
const AWS_KEY = 'AKIA' + 'ABCDEFGH12345678';
const GOOGLE_KEY = 'AIza' + 'a1B2c3D4'.repeat(4) + 'xyz';
const GITHUB_TOKEN = 'ghp_' + 'a1B2c3D4e5F6'.repeat(3);
const SHA40 = '1f3abcd9e8' + '7c6b5a4d3e' + '2f1a0b9c8d' + '7e6f5a4b3c';
const SHORT_SHA = '3abcd12';
const SHORT_SHA_TWO = 'abcdef1';
const SESSION_ID = '0b8f2c1e-1111-4222-8333-444455556666';

function mask(text: string, words: string[] = [], homeUser: string = HOME): string {
  return maskText(text, { homeUser, words });
}

function makeOptions(words: string[] = []): MaskOptions {
  return { homeUser: HOME, words };
}

function pem(label: string): string {
  const begin = '-----BEGIN ' + label + 'PRIVATE KEY-----';
  const end = '-----END ' + label + 'PRIVATE KEY-----';
  return [begin, 'QUJDREVGR0hJSktMTU5PUA==', 'UVJTVFVWV1hZWjAxMjM0NTY=', end].join('\n');
}

describe('parseMaskWords', () => {
  it('trims, drops blanks, handles CRLF and BOM, dedupes by case, longest first', () => {
    const bom = String.fromCodePoint(0xfeff);
    const content =
      bom +
      'Acmecorp\r\n  Beta Holding  \r\n\r\n\n acmecorp\ncd\nBETA HOLDING\nlonger phrase here\n';
    const result = parseMaskWords(content);
    assert.deepEqual(
      result.map((word) => word.toLowerCase()),
      ['longer phrase here', 'beta holding', 'acmecorp', 'cd'],
    );
    assert.equal(result.length, 4);
    assert.ok(result.every((word) => !word.includes(bom) && word === word.trim()));
  });

  it('a longer phrase wins over a shorter one it contains', () => {
    const words = parseMaskWords('acmecorp\nacmecorp holding\n');
    assert.equal(mask('Acmecorp Holding Ltd', words), '[MASKED_WORD] Ltd');
  });
});

describe('maskText: private key', () => {
  for (const label of ['RSA ', 'OPENSSH ', '']) {
    it(`replaces a multi-line ${label}PRIVATE KEY block with one label`, () => {
      const text = 'before\n' + pem(label) + '\nafter';
      assert.equal(mask(text), 'before\n[MASKED_PRIVATE_KEY]\nafter');
    });
  }
});

describe('maskText: api_key', () => {
  const cases: [string, string][] = [
    ['anthropic sk-ant', ANTHROPIC_KEY],
    ['other sk- with 20+ chars', OTHER_SK_KEY],
    ['AKIA plus 16', AWS_KEY],
    ['Google AIza plus 35', GOOGLE_KEY],
  ];
  for (const [name, key] of cases) {
    it(`masks ${name}`, () => {
      assert.equal(mask(`use ${key} now`), 'use [MASKED_API_KEY] now');
    });
  }

  it('leaves a short sk- word alone while masking a real key next to it', () => {
    assert.equal(
      mask(`sk-learn and ${OTHER_SK_KEY}`),
      'sk-learn and [MASKED_API_KEY]',
    );
  });
});

describe('maskText: token', () => {
  const cases: [string, string][] = [
    ['ghp_', GITHUB_TOKEN],
    ['gho_', 'gho_' + 'a1B2c3D4e5F6g7H8i9J0'],
    ['ghs_', 'ghs_' + 'a1B2c3D4e5F6g7H8i9J0'],
    ['ghu_', 'ghu_' + 'a1B2c3D4e5F6g7H8i9J0'],
    ['ghr_', 'ghr_' + 'a1B2c3D4e5F6g7H8i9J0'],
    ['github_pat_', 'github_pat_' + 'A1b2C3d4E5'.repeat(5)],
    ['npm_ plus 36', 'npm_' + 'a1B2c3'.repeat(6)],
    ['Slack xoxb-', 'xoxb-' + '123456789012-' + 'AbCdEfGhIjKlMnOp'],
    [
      'JWT',
      ['eyJhbGciOiJIUzI1NiJ9', 'eyJzdWIiOiIxMjM0NTY3ODkwIn0', 'abc_DEF-123xyz'].join('.'),
    ],
  ];
  for (const [name, token] of cases) {
    it(`masks ${name}`, () => {
      assert.equal(mask(`use ${token} now`), 'use [MASKED_TOKEN] now');
    });
  }

  it('masks Bearer with 16+ chars, keeps the word, ignores a short one', () => {
    assert.equal(
      mask('Authorization: Bearer a1B2c3D4e5F6g7H8\nsend Bearer abc12 here'),
      'Authorization: Bearer [MASKED_TOKEN]\nsend Bearer abc12 here',
    );
  });
});

describe('maskText: secret_value', () => {
  const cases: [string, string, string][] = [
    [
      'single quotes kept',
      "POSTGRES_PASSWORD='hunter22x'",
      "POSTGRES_PASSWORD='[MASKED_SECRET_VALUE]'",
    ],
    ['double quotes kept', 'JWT_SECRET="s3cr3tvalue"', 'JWT_SECRET="[MASKED_SECRET_VALUE]"'],
    ['unquoted KEY', 'OPENAI_API_KEY=abcdef123456', 'OPENAI_API_KEY=[MASKED_SECRET_VALUE]'],
    ['unquoted TOKEN', 'GITHUB_TOKEN=abcdef123456', 'GITHUB_TOKEN=[MASKED_SECRET_VALUE]'],
    ['exactly 6 chars', 'APP_KEY=abcdef', 'APP_KEY=[MASKED_SECRET_VALUE]'],
    ['header lower case', 'x-api-key: secretvalue99', 'x-api-key: [MASKED_SECRET_VALUE]'],
    ['header upper case', 'X-API-KEY: secretvalue99', 'X-API-KEY: [MASKED_SECRET_VALUE]'],
    ['header mixed case', 'X-Api-Key: secretvalue99', 'X-Api-Key: [MASKED_SECRET_VALUE]'],
  ];
  for (const [name, input, expected] of cases) {
    it(`masks the value only: ${name}`, () => {
      assert.equal(mask(input), expected);
    });
  }

  it('does not mask empty, $-prefixed, short values or names like LLM_MAX_TOKENS', () => {
    const text =
      'LLM_MAX_TOKENS=4096\nAPI_KEY=\nDB_PASSWORD=$DB_PASSWORD\nAPP_KEY=abcde\nPORT=8080';
    assert.equal(mask(text), text);
  });
});

describe('maskText: url_password', () => {
  it('masks the password and does not then treat the rest as an email', () => {
    assert.equal(
      mask('postgres://app:pa55w0rd@db.example.com:5432/x'),
      'postgres://app:[MASKED_URL_PASSWORD]@db.example.com:5432/x',
    );
  });

  it('works for https URLs too', () => {
    assert.equal(
      mask('see https://bob:s3cret99@example.com/path'),
      'see https://bob:[MASKED_URL_PASSWORD]@example.com/path',
    );
  });
});

describe('maskText: email', () => {
  const addresses = [
    'jane.doe+tag@example.com',
    'noreply@anthropic.com',
    'no-reply@accounts.example.com',
    '123456+octocat@users.noreply.github.com',
    'noreply@github.com',
  ];
  for (const address of addresses) {
    it(`masks ${address}`, () => {
      assert.equal(mask(`write to ${address} now`), 'write to [MASKED_EMAIL] now');
    });
  }

  it('does not touch package or action references', () => {
    const text = 'uses: actions/checkout@v7 and pkg@1.2.3 with @playwright/test';
    assert.equal(mask(text), text);
  });

  it('masks an address while leaving package references around it', () => {
    assert.equal(
      mask('actions/checkout@v7 mail a.b@example.org pkg@1.2.3'),
      'actions/checkout@v7 mail [MASKED_EMAIL] pkg@1.2.3',
    );
  });
});

describe('maskText: home_user', () => {
  const cases: [string, string, string][] = [
    ['path', '/Users/zeynepk/proj/x.ts', '/Users/[MASKED_HOME_USER]/proj/x.ts'],
    ['dashed project dir', '-Users-zeynepk-proj-x', '-Users-[MASKED_HOME_USER]-proj-x'],
    ['any case', 'Hello ZEYNEPK and Zeynepk', 'Hello [MASKED_HOME_USER] and [MASKED_HOME_USER]'],
    [
      'Shared stays',
      '/Users/Shared/smart-campaign-composer and /Users/zeynepk/a',
      '/Users/Shared/smart-campaign-composer and /Users/[MASKED_HOME_USER]/a',
    ],
  ];
  for (const [name, input, expected] of cases) {
    it(`masks the home user: ${name}`, () => {
      assert.equal(mask(input), expected);
    });
  }
});

describe('maskText: word', () => {
  it('is case-insensitive and matches inside longer words for 4+ characters', () => {
    assert.equal(
      mask('AcmeCorp and xacmecorpy and getAcmecorpName', ['acmecorp']),
      '[MASKED_WORD] and x[MASKED_WORD]y and get[MASKED_WORD]Name',
    );
  });

  it('matches multi-word phrases', () => {
    assert.equal(mask('the Beta Holding group', ['beta holding']), 'the [MASKED_WORD] group');
  });

  const turkish: [string, string, string, string][] = [
    ['dotted capital I in text', 'istanbulx', 'from İSTANBULX city', 'from [MASKED_WORD] city'],
    ['dotted capital I in word', 'İSTANBULX', 'from istanbulx city', 'from [MASKED_WORD] city'],
    ['ASCII capitals', 'istanbulx', 'from ISTANBULX city', 'from [MASKED_WORD] city'],
    ['dotless i in text', 'ISIK', 'a ısık b', 'a [MASKED_WORD] b'],
    ['dotless i in word', 'ısık', 'a ISIK b', 'a [MASKED_WORD] b'],
  ];
  for (const [name, word, input, expected] of turkish) {
    it(`handles Turkish case folding: ${name}`, () => {
      assert.equal(mask(input, [word]), expected);
    });
  }

  it('matches a Turkish suffix after the word', () => {
    assert.equal(
      mask("acmecorp'un ve acmecorplar", ['acmecorp']),
      "[MASKED_WORD]'un ve [MASKED_WORD]lar",
    );
  });

  it('masks a 3-character word only as a whole word', () => {
    assert.equal(
      mask("abc abcd xabc abc'de abc.", ['abc']),
      "[MASKED_WORD] abcd xabc [MASKED_WORD]'de [MASKED_WORD].",
    );
  });

  it('matches decomposed (NFD) text against a composed word and the other way round', () => {
    const composed = 'çiğdemx';
    const decomposed = composed.normalize('NFD');
    assert.notEqual(composed, decomposed);
    assert.equal(mask(`a ${decomposed} b`, [composed]), 'a [MASKED_WORD] b');
    assert.equal(mask(`a ${composed} b`, [decomposed]), 'a [MASKED_WORD] b');
  });

  it('treats regex metacharacters in words as literals', () => {
    assert.equal(mask('x a+b.c y aabbc z', ['a+b.c']), 'x [MASKED_WORD] y aabbc z');
    assert.equal(mask('call (secret)? [now]', ['(secret)?']), 'call [MASKED_WORD] [now]');
  });

  it('prefers the longest word when a shorter one it contains is listed first', () => {
    assert.equal(
      mask('Acmecorp Holding Ltd', ['acmecorp', 'acmecorp holding']),
      '[MASKED_WORD] Ltd',
    );
  });
});

describe('maskText: commit hashes', () => {
  it('never touches 40-hex and 7-hex hashes even when a word occurs inside them', () => {
    const text = `commit ${SHA40} and ${SHORT_SHA} and ${SHORT_SHA_TWO}`;
    assert.equal(mask(text, ['abcd']), text);
  });

  it('keeps hashes next to masked items while masking the rest', () => {
    assert.equal(
      mask(`abcd mail jane@example.com fixed in ${SHORT_SHA} by ZEYNEPK; full ${SHA40}`, ['abcd']),
      `[MASKED_WORD] mail [MASKED_EMAIL] fixed in ${SHORT_SHA} by [MASKED_HOME_USER]; ` +
        `full ${SHA40}`,
    );
  });
});

describe('maskText: labels and plain text', () => {
  it('does not re-mask labels produced earlier in the same call', () => {
    const url = 'postgres://app:pa55w0rd@db.example.com/x';
    const text =
      `write jane@example.com from /Users/${HOME}/app with ${ANTHROPIC_KEY}, ${GITHUB_TOKEN}, ` +
      `MY_KEY=abcdef123456, ${url}, ${pem('')}; the email is masked`;
    const words = ['email', 'masked', 'home', 'secret', 'value', 'password', 'private', 'token'];
    assert.equal(
      mask(text, words),
      'write [MASKED_EMAIL] from /Users/[MASKED_HOME_USER]/app with [MASKED_API_KEY], ' +
        '[MASKED_TOKEN], MY_KEY=[MASKED_SECRET_VALUE], ' +
        'postgres://app:[MASKED_URL_PASSWORD]@db.example.com/x, [MASKED_PRIVATE_KEY]; ' +
        'the [MASKED_WORD] is [MASKED_WORD]',
    );
  });

  it('leaves ordinary Turkish text and code exactly as is', () => {
    const text = [
      'Merhaba dünya, bugün İstanbul’da hava çok güzel. Şu ığ.',
      'const total = items.reduce((sum, item) => sum + item.price, 0); // 100% ok',
      'if (a < b && c > d) { return `${a}-${b}`; }',
    ].join('\n');
    assert.equal(mask(text, ['acmecorp']), text);
  });

  it('is idempotent', () => {
    const dirty = `jane@example.com /Users/${HOME}/x acmecorp ${ANTHROPIC_KEY} MY_KEY=abcdef123456`;
    const expected =
      '[MASKED_EMAIL] /Users/[MASKED_HOME_USER]/x [MASKED_WORD] [MASKED_API_KEY] ' +
      'MY_KEY=[MASKED_SECRET_VALUE]';
    const once = mask(dirty, ['acmecorp']);
    assert.equal(once, expected);
    assert.equal(mask(once, ['acmecorp']), expected);
  });
});

describe('countMasks', () => {
  it('returns all eight kinds with zeros for clean text', () => {
    assert.deepEqual(countMasks('nothing to see here'), {
      private_key: 0,
      api_key: 0,
      token: 0,
      secret_value: 0,
      url_password: 0,
      email: 0,
      home_user: 0,
      word: 0,
    });
  });

  it('counts each label by kind', () => {
    const text = KINDS.map((kind, index) =>
      `[MASKED_${kind.toUpperCase()}]`.repeat(index + 1),
    ).join(' and ');
    const expected = Object.fromEntries(KINDS.map((kind, index) => [kind, index + 1]));
    assert.deepEqual(countMasks(text), expected);
  });
});

describe('isMainSessionFile', () => {
  it('accepts only <uuid>.jsonl', () => {
    const names: [string, boolean][] = [
      [`${SESSION_ID}.jsonl`, true],
      ['agent-abc.jsonl', false],
      [SESSION_ID, false],
      [`${SESSION_ID}.jsonl.bak`, false],
      ['notes.jsonl', false],
    ];
    assert.deepEqual(
      names.map(([name]) => isMainSessionFile(name)),
      names.map(([, expected]) => expected),
    );
  });
});

let uuidCounter = 0;
function nextUuid(): string {
  uuidCounter += 1;
  return `uuid-${uuidCounter}`;
}

const TIMESTAMP = '2026-01-02T10:00:00.000Z';

function userLine(content: unknown, extra: Record<string, unknown> = {}): string {
  return JSON.stringify({
    type: 'user',
    uuid: nextUuid(),
    timestamp: TIMESTAMP,
    origin: { kind: 'human' },
    message: { role: 'user', content },
    ...extra,
  });
}

function assistantLine(
  content: unknown,
  extra: Record<string, unknown> = {},
  uuid: string = nextUuid(),
): string {
  return JSON.stringify({
    type: 'assistant',
    uuid,
    timestamp: TIMESTAMP,
    message: { role: 'assistant', content },
    ...extra,
  });
}

function attachmentLine(originKind: string, prompt: string): string {
  return JSON.stringify({
    type: 'attachment',
    uuid: nextUuid(),
    timestamp: TIMESTAMP,
    attachment: {
      type: 'queued_command',
      commandMode: 'prompt',
      origin: { kind: originKind },
      prompt,
    },
  });
}

function parse(lines: string[]): Session {
  return parseSession('sess-1', lines.join('\n'));
}

function userEvent(text: string): SessionEvent {
  return { kind: 'user', text };
}

describe('parseSession: user messages', () => {
  it('reads string content and text blocks, dropping image blocks', () => {
    const session = parse([
      userLine('hello'),
      userLine([
        { type: 'image', source: { type: 'base64', media_type: 'image/png', data: 'AAAA' } },
        { type: 'text', text: 'look at this' },
      ]),
    ]);
    assert.deepEqual(session.events, [userEvent('hello'), userEvent('look at this')]);
  });

  const excluded: [string, () => string][] = [
    ['isMeta', () => userLine('excluded', { isMeta: true })],
    ['isSidechain', () => userLine('excluded', { isSidechain: true })],
    ['isCompactSummary', () => userLine('excluded', { isCompactSummary: true })],
    [
      'task-notification origin',
      () => userLine('excluded', { origin: { kind: 'task-notification' } }),
    ],
    ['peer origin', () => userLine('excluded', { origin: { kind: 'peer' } })],
    [
      'no origin',
      () =>
        JSON.stringify({
          type: 'user',
          uuid: nextUuid(),
          timestamp: TIMESTAMP,
          message: { role: 'user', content: 'excluded' },
        }),
    ],
    [
      'tool_result block',
      () => userLine([{ type: 'tool_result', tool_use_id: 't1', content: 'excluded' }]),
    ],
  ];
  for (const [name, build] of excluded) {
    it(`is not a user event: ${name}`, () => {
      const session = parse([userLine('real'), build(), userLine('after')]);
      assert.deepEqual(session.events, [userEvent('real'), userEvent('after')]);
    });
  }

  it('turns a queued human prompt attachment into a user event', () => {
    const session = parse([attachmentLine('human', 'queued text')]);
    assert.deepEqual(session.events, [userEvent('queued text')]);
  });

  for (const kind of ['peer', 'task-notification']) {
    it(`ignores a queued attachment with origin ${kind}`, () => {
      const session = parse([
        userLine('real'),
        attachmentLine(kind, 'excluded'),
        attachmentLine('human', 'queued text'),
      ]);
      assert.deepEqual(session.events, [userEvent('real'), userEvent('queued text')]);
    });
  }
});

describe('parseSession: user text cleanup', () => {
  it('removes multi-line system-reminder blocks', () => {
    const session = parse([
      userLine('<system-reminder>\nx\ny\n</system-reminder>\nhello'),
      userLine('world\n<system-reminder>a</system-reminder>'),
    ]);
    assert.deepEqual(session.events, [userEvent('hello'), userEvent('world')]);
  });

  it('removes pasted_content tags but keeps the inner text', () => {
    const session = parse([userLine('see <pasted_content id="x">inner text</pasted_content> now')]);
    assert.deepEqual(session.events, [userEvent('see inner text now')]);
  });

  it('collapses a slash command into name and args', () => {
    const session = parse([
      userLine(
        '<command-message>slice-start is running</command-message>\n' +
          '<command-name>/slice-start</command-name>\n' +
          '<command-args>D3 1b</command-args>',
      ),
    ]);
    assert.deepEqual(session.events, [userEvent('/slice-start D3 1b')]);
  });

  it('yields no event for a message that becomes empty', () => {
    const session = parse([
      userLine('<system-reminder>only this</system-reminder>'),
      userLine('   \n  '),
      userLine('after'),
    ]);
    assert.deepEqual(session.events, [userEvent('after')]);
  });
});

describe('parseSession: assistant and structure', () => {
  it('maps text and tool_use blocks, drops thinking, blanks, sidechain and duplicates', () => {
    const session = parse([
      assistantLine([
        { type: 'thinking', thinking: 'hidden', signature: 's' },
        { type: 'redacted_thinking', data: 'hidden' },
        { type: 'text', text: 'answer' },
        { type: 'text', text: '   \n ' },
        { type: 'tool_use', id: 't1', name: 'Bash', input: { command: 'ls' } },
      ], {}, 'dup-1'),
      assistantLine([{ type: 'text', text: 'duplicate' }], {}, 'dup-1'),
      assistantLine([{ type: 'text', text: 'side' }], { isSidechain: true }),
    ]);
    assert.deepEqual(session.events, [
      { kind: 'assistant', text: 'answer' },
      { kind: 'tool', name: 'Bash', input: { command: 'ls' } },
    ]);
  });

  it('ignores bad lines, keeps order, takes first/last timestamp and last title', () => {
    const start = '2026-01-02T09:00:00.000Z';
    const end = '2026-01-02T11:30:00.000Z';
    const session = parse([
      '',
      'not json',
      '{"type":"user"',
      JSON.stringify({ type: 'queue-operation', timestamp: start }),
      JSON.stringify({ type: 'custom-title', customTitle: 'First Title' }),
      userLine('a', { timestamp: '2026-01-02T10:00:00.000Z' }),
      '   ',
      assistantLine([{ type: 'text', text: 'b' }], { timestamp: '2026-01-02T10:05:00.000Z' }),
      JSON.stringify({ type: 'custom-title', customTitle: 'Last Title' }),
      userLine('c', { timestamp: '2026-01-02T10:10:00.000Z' }),
      JSON.stringify({ type: 'system', timestamp: end }),
      '{broken',
    ]);
    assert.deepEqual(session, {
      id: 'sess-1',
      start,
      end,
      title: 'Last Title',
      events: [userEvent('a'), { kind: 'assistant', text: 'b' }, userEvent('c')],
    });
  });

  it('has a null title when there is no custom-title line', () => {
    const session = parse([userLine('only')]);
    assert.deepEqual(session, {
      id: 'sess-1',
      start: TIMESTAMP,
      end: TIMESTAMP,
      title: null,
      events: [userEvent('only')],
    });
  });
});

function codePoints(text: string): number {
  return Array.from(text).length;
}

function bash(command: string, words: string[] = []): string {
  return toolLine('Bash', { command }, makeOptions(words));
}

describe('toolLine: length and format', () => {
  it('keeps a line of exactly 150 code points uncut', () => {
    const expected = '- `Bash: ' + 'x'.repeat(140) + '`';
    assert.equal(codePoints(expected), 150);
    assert.equal(bash('x'.repeat(140)), expected);
  });

  it('cuts a line of 151 code points to 150 ending with an ellipsis and the backtick', () => {
    const line = bash('x'.repeat(141));
    assert.equal(line, '- `Bash: ' + 'x'.repeat(139) + '…`');
    assert.equal(codePoints(line), 150);
  });

  it('counts code points, not UTF-16 units', () => {
    const astral = String.fromCodePoint(0x10400);
    const line = bash(astral.repeat(300));
    assert.equal(line, '- `Bash: ' + astral.repeat(139) + '…`');
    assert.equal(codePoints(line), 150);
  });

  it('collapses newlines and tabs to single spaces on one line', () => {
    assert.equal(bash('echo a\n\n\tb\tc\nd'), '- `Bash: echo a b c d`');
  });

  it('replaces inner backticks with apostrophes', () => {
    assert.equal(bash('echo `date` now'), "- `Bash: echo 'date' now`");
  });
});

describe('toolLine: summaries', () => {
  const cases: [string, Record<string, unknown>, string][] = [
    ['Bash', { command: 'npm test', description: 'run' }, '- `Bash: npm test`'],
    ['Read', { file_path: '/a/b.ts', offset: 3 }, '- `Read: /a/b.ts`'],
    ['Write', { file_path: '/a/b.ts', content: 'body text' }, '- `Write: /a/b.ts`'],
    [
      'Edit',
      { file_path: '/a/b.ts', old_string: 'old text', new_string: 'new text' },
      '- `Edit: /a/b.ts`',
    ],
    [
      'Agent',
      { subagent_type: 'Explore', description: 'find x', prompt: 'long prompt text' },
      '- `Agent: Explore: find x`',
    ],
    [
      'WebFetch',
      { url: 'https://example.com/x', prompt: 'p' },
      '- `WebFetch: https://example.com/x`',
    ],
    ['WebSearch', { query: 'node test runner' }, '- `WebSearch: node test runner`'],
    ['ToolSearch', { query: 'select:Read' }, '- `ToolSearch: select:Read`'],
    ['Glob', { pattern: '**/*.ts' }, '- `Glob: {"pattern":"**/*.ts"}`'],
    ['Read', { file_path: `/Users/${HOME}/a.ts` }, '- `Read: /Users/[MASKED_HOME_USER]/a.ts`'],
  ];
  for (const [name, input, expected] of cases) {
    it(`summarises ${name}: ${expected}`, () => {
      assert.equal(toolLine(name, input, makeOptions()), expected);
    });
  }

  it('summarises Skill with skill and args', () => {
    const line = toolLine('Skill', { skill: 'slice-start', args: 'D3 1b' }, makeOptions());
    assert.match(line, /^- `Skill: slice-start\W+D3 1b`$/);
  });

  const odd: [string, Record<string, unknown>][] = [
    ['Bash', {}],
    ['Bash', { command: 42 }],
    ['Read', { file_path: null }],
    ['Write', {}],
    ['Agent', {}],
    ['Agent', { subagent_type: 3, description: ['x'] }],
    ['Skill', { skill: 5 }],
    ['WebFetch', { url: {} }],
    ['WebSearch', { query: undefined }],
    ['ToolSearch', {}],
  ];
  for (const [name, input] of odd) {
    it(`does not throw for ${name} with ${JSON.stringify(input)}`, () => {
      let line = '';
      assert.doesNotThrow(() => {
        line = toolLine(name, input, makeOptions());
      });
      assert.ok(line.startsWith('- `' + name), `unexpected line: ${line}`);
      assert.ok(line.endsWith('`'), `unexpected line: ${line}`);
      assert.ok(!/[\r\n]/.test(line));
    });
  }
});

describe('toolLine: masking before cutting', () => {
  it('masks a key that straddles the cut and keeps the rest of the line', () => {
    const command = 'x'.repeat(120) + ANTHROPIC_KEY + ' ' + 'y'.repeat(100);
    const line = bash(command);
    assert.equal(
      line,
      '- `Bash: ' + 'x'.repeat(120) + '[MASKED_API_KEY]' + ' ' + 'yy' + '…`',
    );
    assert.equal(codePoints(line), 150);
  });

  it('leaves no piece of a key that starts just before column 150', () => {
    const line = bash('x'.repeat(135) + ANTHROPIC_KEY + ' tail');
    assert.ok(line.startsWith('- `Bash: ' + 'x'.repeat(135)));
    assert.ok(!line.includes('sk-'));
    assert.ok(!line.includes('api03'));
    assert.equal(codePoints(line), 150);
    assert.ok(line.endsWith('…`'));
  });
});

function makeSession(partial: Partial<Session> = {}): Session {
  return { id: SESSION_ID, start: null, end: null, title: null, events: [], ...partial };
}

describe('sessionFileName', () => {
  it('uses the UTC start date and the first 8 characters of the id', () => {
    assert.equal(
      sessionFileName(makeSession({ start: '2026-03-04T23:59:59.000Z' })),
      '2026-03-04-0b8f2c1e.md',
    );
  });

  it('converts to UTC before taking the date', () => {
    assert.equal(
      sessionFileName(makeSession({ start: '2026-03-05T01:30:00+03:00' })),
      '2026-03-04-0b8f2c1e.md',
    );
  });

  it('falls back to undated when start is null', () => {
    assert.equal(sessionFileName(makeSession()), 'undated-0b8f2c1e.md');
  });
});

describe('renderSession', () => {
  const events: SessionEvent[] = [
    userEvent('first question about jane@example.com'),
    { kind: 'assistant', text: 'answer one for acmecorp' },
    { kind: 'tool', name: 'Bash', input: { command: 'ls' } },
    { kind: 'assistant', text: 'answer two' },
    userEvent('second question'),
    { kind: 'assistant', text: 'last answer' },
  ];

  it('groups events under Ben and Asistan headings in order', () => {
    const output = renderSession(
      makeSession({ start: TIMESTAMP, title: 'Plan', events }),
      makeOptions(['acmecorp']),
    );
    const lines = output.split('\n');
    assert.ok(lines[0].startsWith('# '), `first line: ${lines[0]}`);
    assert.deepEqual(
      lines.filter((line) => line.startsWith('## ')),
      ['## Ben', '## Asistan', '## Ben', '## Asistan'],
    );
    const positions = [
      'first question about',
      'answer one for',
      '- `Bash: ls`',
      'answer two',
      'second question',
      'last answer',
    ].map((fragment) => output.indexOf(fragment));
    assert.ok(positions.every((position) => position >= 0), `positions: ${positions}`);
    assert.deepEqual(positions, [...positions].sort((first, second) => first - second));
    assert.ok(output.includes('first question about [MASKED_EMAIL]'));
    assert.ok(output.includes('answer one for [MASKED_WORD]'));
    assert.ok(!output.includes('jane@example.com'));
    assert.ok(!output.includes('acmecorp'));
  });

  it('ends with exactly one newline', () => {
    const output = renderSession(makeSession({ events }), makeOptions());
    assert.ok(output.startsWith('# '));
    assert.ok(output.endsWith('\n'));
    assert.ok(!output.endsWith('\n\n'));
  });

  it('masks the title', () => {
    const output = renderSession(
      makeSession({ title: 'Fix acmecorp bug', events }),
      makeOptions(['acmecorp']),
    );
    assert.ok(output.startsWith('# '));
    assert.ok(!output.toLowerCase().includes('acmecorp'));
  });

  it('renders a notice for an empty session', () => {
    const output = renderSession(makeSession(), makeOptions());
    assert.ok(output.startsWith('# '));
    assert.ok(output.split('\n').some((line) => line.includes('Dışa aktarılacak mesaj yok.')));
    assert.ok(output.endsWith('\n') && !output.endsWith('\n\n'));
  });
});

describe('renderIndex', () => {
  const first: IndexRow = {
    file: '2026-03-04-0b8f2c1e.md',
    source: 'proj-a',
    session: makeSession({
      start: '2026-03-04T10:00:00.000Z',
      end: '2026-03-04T11:00:00.000Z',
      title: 'Plan | draft\nsecond line',
      events: [
        userEvent('q1'),
        { kind: 'assistant', text: 'a1' },
        { kind: 'tool', name: 'Bash', input: { command: 'ls' } },
        { kind: 'tool', name: 'Read', input: { file_path: '/a' } },
        { kind: 'tool', name: 'Edit', input: { file_path: '/a' } },
        userEvent('q2'),
      ],
    }),
  };
  const second: IndexRow = {
    file: 'undated-aaaaaaaa.md',
    source: 'proj-b',
    session: makeSession({ id: 'aaaaaaaa-0000', title: 'Mail jane@example.com', events: [] }),
  };

  it('renders a table with one row per session in the given order', () => {
    const output = renderIndex([first, second], makeOptions());
    const tableLines = output.split('\n').filter((line) => line.startsWith('|'));
    assert.equal(tableLines.length, 4);
    assert.match(tableLines[1] ?? '', /^\|(\s*:?-+:?\s*\|)+$/);
    const row = tableLines[2] ?? '';
    assert.ok(row.includes('[2026-03-04-0b8f2c1e.md](2026-03-04-0b8f2c1e.md)'));
    assert.ok(row.includes('proj-a'));
    assert.ok(row.includes('2026-03-04'));
    const cells = row.split(/(?<!\\)\|/).map((cell) => cell.trim());
    assert.ok(cells.includes('2'), `cells: ${cells}`);
    assert.ok(cells.includes('3'), `cells: ${cells}`);
    assert.ok(cells.indexOf('2') < cells.indexOf('3'));
    const secondRow = tableLines[3] ?? '';
    assert.ok(secondRow.includes('[undated-aaaaaaaa.md](undated-aaaaaaaa.md)'));
    assert.ok(secondRow.includes('proj-b'));
  });

  it('escapes pipes, collapses newlines and masks the title', () => {
    const output = renderIndex([first, second], makeOptions());
    assert.ok(output.includes('Plan \\| draft second line'));
    assert.ok(output.includes('Mail [MASKED_EMAIL]'));
    assert.ok(!output.includes('jane@example.com'));
  });

  it('links the manual records below the table', () => {
    const output = renderIndex([first, second], makeOptions(), [
      { file: 'review.md', title: 'Second review' },
    ]);
    const lines = output.trimEnd().split('\n');
    assert.equal(lines.at(-1), '- [review.md](review.md): Second review');
    assert.equal(lines.filter((line) => line.startsWith('|')).length, 4);
  });

  it('has no manual section without manual records', () => {
    const output = renderIndex([first, second], makeOptions(), []);
    assert.ok(output.trimEnd().endsWith('|'));
  });
});

describe('scanText', () => {
  const words = ['acmecorp', 'email', 'abcd'];

  it('reports only the dirty lines, ascending and unique', () => {
    const text = [
      'a clean line',
      `jane@example.com and ${ANTHROPIC_KEY}`,
      '[MASKED_EMAIL] and [MASKED_WORD] in a line',
      `commit ${SHA40} short ${SHORT_SHA}`,
      `token ${GITHUB_TOKEN}`,
      `/Users/${HOME}/x`,
      'plain Acmecorp here',
      'Merhaba dünya',
    ].join('\n');
    assert.deepEqual(scanText(text, makeOptions(words)), [2, 5, 6, 7]);
  });

  it('reports a line mixed into clean ones only once even with several problems', () => {
    const text = `ok\nok\n${HOME} ${HOME} jane@example.com acmecorp\nok`;
    assert.deepEqual(scanText(text, makeOptions(words)), [3]);
  });

  it('matches mask words ignoring diacritics', () => {
    const word = 'çiğdemx';
    const text = 'nothing here\nabout cigdemx today\nok\nÇİğDEMX\nend';
    assert.deepEqual(scanText(text, makeOptions([word])), [2, 4]);
    const reverse = 'ok\n' + word + ' here\nok';
    assert.deepEqual(scanText(reverse, makeOptions(['cigdemx'])), [2]);
  });

  it('never counts labels even when words contains email', () => {
    const text = 'clean\n[MASKED_EMAIL] [MASKED_API_KEY]\nmail jane@example.com';
    assert.deepEqual(scanText(text, makeOptions(['email', 'masked'])), [3]);
  });
});
