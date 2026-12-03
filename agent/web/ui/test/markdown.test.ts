// SPDX-License-Identifier: GPL-3.0-or-later
import { describe, expect, it } from 'vitest';
import { continueList, excerpt, indentLines, renderMarkdown, safeHref, splitFrontMatter, toggleTask, wordCount, wrapSelection, type TextEdit } from '../src/lib/markdown';

const md = (s: string, resolve?: (t: string) => string | null) => renderMarkdown(s, { resolve });

describe('markdown: safety', () => {
  it('escapes raw HTML everywhere', () => {
    const h = md('<script>alert(1)</script>\n\n# <img src=x onerror=alert(1)>\n\n- <b>x</b>\n\n| <i>a</i> | b |\n|---|---|\n| <svg onload=x> | 2 |');
    expect(h).not.toMatch(/<script|<img src=x|<b>|<i>|<svg/);
    expect(h).toContain('&lt;script&gt;');
  });
  it('allows only http(s) and mailto links', () => {
    expect(md('[x](javascript:alert(1))')).not.toContain('javascript');
    expect(md('[x](data:text/html,hi)')).not.toContain('href="data');
    expect(md('[x](JAVASCRIPT:alert(1))')).not.toMatch(/href="javascript/i);
    expect(md('[x](https://a.b/c?d=1&e=2)')).toContain('href="https://a.b/c?d=1&amp;e=2"');
    expect(md('[mail](mailto:a@b.c)')).toContain('href="mailto:a@b.c"');
    expect(safeHref(' vbscript:x')).toBeNull();
  });
  it('quotes in image names and link targets stay inside attributes', () => {
    const h = md('![[a" onerror="alert(1).png]]\n\n[[x" onclick="y]]');
    expect(h).not.toMatch(/ onerror="alert/);
    expect(h).not.toMatch(/ onclick="y/);
    expect(h).toContain('&quot;');
  });
  it('never loads remote images', () => {
    const h = md('![pic](https://evil.example/track.png)');
    expect(h).not.toContain('<img');
    expect(h).toContain('href="https://evil.example/track.png"');
  });
  it('drops NUL placeholders smuggled in the text', () => {
    expect(md('a \u00000\u0000 b [[x]]')).not.toContain('\u0000');
  });
});

describe('markdown: Obsidian syntax', () => {
  const resolve = (t: string) => ({ Ideas: 'Ideas.md', 'img.png': 'Files/img.png' } as Record<string, string>)[t] ?? null;
  it('wiki links resolve or show as missing', () => {
    const h = md('See [[Ideas]] and [[Ideas|my ideas]] and [[Nope]].', resolve);
    expect(h).toContain('data-path="Ideas.md"');
    expect(h).toContain('>my ideas</a>');
    expect(h).toMatch(/class="wl missing" data-target="Nope"/);
  });
  it('embeds images from the vault', () => {
    expect(md('![[img.png]]', resolve)).toContain('<img src="/api/vault/file?path=Files%2Fimg.png"');
  });
  it('tags become chips, numbers and headings do not', () => {
    const h = md('# Title\n\nwork on #orbit/notes and issue #12');
    expect(h).toContain('data-tag="orbit/notes"');
    expect(h).not.toContain('data-tag="12"');
    expect(h).toContain('<h1>Title</h1>');
  });
  it('task lists, nested lists and ordered lists', () => {
    const h = md('- [ ] one\n- [x] two\n  - child\n1. a\n2. b');
    expect(h).toContain('<input type="checkbox" data-task="0" aria-label="Done">');
    expect(h).toContain('data-task="1" checked');
    expect(h).toContain('<li>child</li>');
    expect(h).toContain('<ol>');
  });
  it('tables with alignment', () => {
    const h = md('| a | b |\n|:-:|--:|\n| 1 | 2 |');
    expect(h).toContain('<th class="a-center">a</th>');
    expect(h).toContain('<td class="a-right">2</td>');
  });
  it('code is escaped and never formatted', () => {
    const h = md('```js\nconst a = "<b>" // #notatag **x**\n```\n\nand `**y** #z`');
    expect(h).toContain('<pre data-lang="js"><code class="lang-js">const a = &quot;&lt;b&gt;&quot; // #notatag **x**</code></pre>');
    expect(h).toContain('<code>**y** #z</code>');
  });
  it('emphasis, strike, highlight, callouts', () => {
    const h = md('**b** *i* ~~s~~ ==m== snake_case_name\n\n> [!warning] Careful\n> body');
    expect(h).toContain('<strong>b</strong> <em>i</em> <del>s</del> <mark>m</mark> snake_case_name');
    expect(h).toContain('class="callout c-warning"');
  });
  it('front matter is not rendered', () => {
    expect(md('---\ntitle: x\n---\nbody')).toBe('<p>body</p>');
    expect(splitFrontMatter('---\na: 1\n---\nrest').fm).toBe('a: 1');
    expect(splitFrontMatter('no fm').fm).toBeNull();
  });
});

describe('toggleTask', () => {
  it('flips the n-th task, skipping code and front matter', () => {
    const src = '---\nx: - [ ] no\n---\n- [ ] a\n```\n- [ ] in code\n```\n- [x] b\n> - [ ] quoted';
    expect(toggleTask(src, 0)).toContain('- [x] a');
    expect(toggleTask(src, 1)).toContain('- [ ] b');
    expect(toggleTask(src, 2)).toContain('> - [x] quoted');
    expect(toggleTask(src, 3)).toBe(src);
  });
  it('matches the renderer’s numbering', () => {
    const src = '- [ ] a\n  - [ ] nested\n- [ ] c';
    const h = md(src);
    expect(h).toContain('data-task="1"');
    expect(toggleTask(src, 1)).toBe('- [ ] a\n  - [x] nested\n- [ ] c');
  });
});

it('excerpt flattens Markdown', () => {
  expect(excerpt('---\na: 1\n---\n# Title\n\nSee [[Note|the note]] **now**')).toBe('Title See the note now');
});

describe('markdown: code labels, autolinks, callouts', () => {
  it('labels a code block with its language, and nothing but word characters gets into the attribute', () => {
    expect(md('```ts\nlet a = 1 < 2;\n```')).toBe('<pre data-lang="ts"><code class="lang-ts">let a = 1 &lt; 2;</code></pre>');
    expect(md('```\nplain\n```')).toBe('<pre><code>plain</code></pre>');
    const h = md('```js" onmouseover="alert(1)\nx\n```');
    expect(h).not.toMatch(/onmouseover="/);
    expect(h).toContain('<pre data-lang="js">');
    expect(md('```"><img src=x onerror=alert(1)>\nx\n```')).not.toMatch(/<img/);
  });
  it('angle-bracket autolinks: http(s) and mailto only', () => {
    expect(md('<https://a.b/c?x=1&y=2>')).toBe('<p><a href="https://a.b/c?x=1&amp;y=2" target="_blank" rel="noopener noreferrer">https://a.b/c?x=1&amp;y=2</a></p>');
    expect(md('<mailto:a@b.c>')).toContain('<a href="mailto:a@b.c"');
    const bad = md('<javascript:alert(1)> <data:text/html,x> <https://a.b/"onclick="x>');
    expect(bad).not.toMatch(/href="(javascript|data)/i);
    expect(bad).not.toMatch(/ onclick="x/);
    expect(bad).toContain('&lt;javascript:alert(1)&gt;');
  });
  it('callouts: a kind, an optional title, nothing from the note in the class', () => {
    expect(md('> [!warning] Careful\n> text')).toBe('<blockquote class="callout c-warning"><p class="ct">Careful</p><p>text</p></blockquote>');
    expect(md('> [!NOTE]\n> text')).toContain('<blockquote class="callout c-note"><p class="ct">Note</p>');
    expect(md('> [!tip]- Folded <b>x</b>\n> t')).toContain('<p class="ct">Folded &lt;b&gt;x&lt;/b&gt;</p>');
    expect(md('> [!x"onclick="y] t')).not.toMatch(/onclick="y/);
  });
});

describe('editor helpers', () => {
  const run = (text: string, ed: TextEdit | null) => (ed ? text.slice(0, ed.from) + ed.insert + text.slice(ed.to) : null);
  it('Enter continues bullets, numbers and tasks', () => {
    expect(run('- one', continueList('- one', 5))).toBe('- one\n- ');
    expect(run('  * one', continueList('  * one', 7))).toBe('  * one\n  * ');
    expect(run('9. nine', continueList('9. nine', 7))).toBe('9. nine\n10. ');
    expect(run('1) a', continueList('1) a', 4))).toBe('1) a\n2) ');
    expect(run('- [x] done', continueList('- [x] done', 10))).toBe('- [x] done\n- [ ] ');
    expect(run('> - quoted', continueList('> - quoted', 10))).toBe('> - quoted\n> - ');
    expect(run('a\n- one two\nb', continueList('a\n- one two\nb', 7))).toBe('a\n- one\n-  two\nb'); // mid-item: splits it
  });
  it('Enter in an empty item ends the list; outside a list it is a plain Enter', () => {
    expect(run('- one\n- ', continueList('- one\n- ', 8))).toBe('- one\n');
    expect(run('- [ ] ', continueList('- [ ] ', 6))).toBe('');
    expect(continueList('plain text', 5)).toBeNull();
    expect(continueList('- one', 1)).toBeNull(); // caret inside the marker
    expect(continueList('', 0)).toBeNull();
  });
  it('wraps and unwraps the selection', () => {
    expect(run('a word b', wrapSelection('a word b', 2, 6, '**'))).toBe('a **word** b');
    expect(run('a **word** b', wrapSelection('a **word** b', 4, 8, '**'))).toBe('a word b');
    expect(run('a **word** b', wrapSelection('a **word** b', 2, 10, '**'))).toBe('a word b');
    const empty = wrapSelection('ab', 1, 1, '*');
    expect([run('ab', empty), empty.caret]).toEqual(['a**b', 2]);
  });
  it('indents and outdents whole lines', () => {
    const t = 'a\n- b\n  - c\nd';
    expect(run(t, indentLines(t, 2, 11, false))).toBe('a\n  - b\n    - c\nd');
    expect(run(t, indentLines(t, 2, 11, true))).toBe('a\n- b\n- c\nd');
    expect(run(t, indentLines(t, 8, 8, true))).toBe('a\n- b\n- c\nd');
    expect(run('\tx', indentLines('\tx', 1, 1, true))).toBe('x');
  });
  it('counts words without the front matter', () => {
    expect(wordCount('---\ntitle: a b c\n---\n# Hello wörld\n\nIt’s a well-known thing, 42 times.')).toBe(8);
    expect(wordCount('')).toBe(0);
  });
});
