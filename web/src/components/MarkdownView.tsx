import React, { useMemo } from 'react';
import { Button } from '@douyinfe/semi-ui';
import { IconCopy } from '@douyinfe/semi-icons';
import { copyToClipboard } from '../utils/clipboard';

interface MarkdownViewProps {
  content?: string | null;
  compact?: boolean;
  emptyText?: string;
  className?: string;
  style?: React.CSSProperties;
}

type BlockNode =
  | { type: 'heading'; level: number; text: string }
  | { type: 'hr' }
  | { type: 'code'; lang: string; code: string }
  | { type: 'blockquote'; lines: string[] }
  | { type: 'table'; headers: string[]; aligns: ('left' | 'center' | 'right')[]; rows: string[][] }
  | { type: 'list'; ordered: boolean; items: { text: string; checked?: boolean; indent: number }[] }
  | { type: 'paragraph'; text: string };

function isTableSeparator(line: string): boolean {
  const s = line.trim();
  if (!s.includes('|') && !s.includes('-')) return false;
  const cells = splitTableRow(s);
  if (cells.length === 0) return false;
  return cells.every((c) => /^:?-{2,}:?$/.test(c.trim()));
}

function splitTableRow(line: string): string[] {
  let s = line.trim();
  if (s.startsWith('|')) s = s.slice(1);
  if (s.endsWith('|')) s = s.slice(0, -1);
  return s.split('|').map((c) => c.trim());
}

function parseTableAligns(line: string): ('left' | 'center' | 'right')[] {
  return splitTableRow(line).map((cell) => {
    const c = cell.trim();
    if (c.startsWith(':') && c.endsWith(':')) return 'center';
    if (c.endsWith(':')) return 'right';
    return 'left';
  });
}

function parseBlocks(markdown: string): BlockNode[] {
  const lines = markdown.replace(/\r\n/g, '\n').split('\n');
  const blocks: BlockNode[] = [];
  let i = 0;

  while (i < lines.length) {
    const startI = i;
    const line = lines[i];
    const trimmed = line.trim();

    if (!trimmed) {
      i++;
      continue;
    }

    // Fenced code block ```lang
    const fenceMatch = trimmed.match(/^(`{3,}|~{3,})\s*([^\s`]*)/);
    if (fenceMatch) {
      const fence = fenceMatch[1][0].repeat(fenceMatch[1].length);
      const lang = fenceMatch[2] || '';
      const codeLines: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith(fence)) {
        codeLines.push(lines[i]);
        i++;
      }
      if (i < lines.length) i++;
      blocks.push({ type: 'code', lang, code: codeLines.join('\n') });
      continue;
    }

    // Heading #..######
    const headMatch = trimmed.match(/^(#{1,6})\s+(.+?)\s*#*$/);
    if (headMatch) {
      blocks.push({ type: 'heading', level: headMatch[1].length, text: headMatch[2] });
      i++;
      continue;
    }

    // Horizontal rule
    if (/^(-{3,}|\*{3,}|_{3,})$/.test(trimmed)) {
      blocks.push({ type: 'hr' });
      i++;
      continue;
    }

    // Blockquote
    if (trimmed.startsWith('>')) {
      const qLines: string[] = [];
      while (i < lines.length && lines[i].trim().startsWith('>')) {
        qLines.push(lines[i].trim().replace(/^>\s?/, ''));
        i++;
      }
      blocks.push({ type: 'blockquote', lines: qLines });
      continue;
    }

    // GFM Table
    if (trimmed.includes('|') && i + 1 < lines.length && isTableSeparator(lines[i + 1])) {
      const headers = splitTableRow(trimmed);
      const aligns = parseTableAligns(lines[i + 1]);
      const rows: string[][] = [];
      i += 2;
      while (i < lines.length && lines[i].trim() && lines[i].includes('|')) {
        rows.push(splitTableRow(lines[i]));
        i++;
      }
      blocks.push({ type: 'table', headers, aligns, rows });
      continue;
    }

    // Unordered or Ordered List
    const ulMatch = line.match(/^(\s*)([-*+])\s+(.*)$/);
    const olMatch = line.match(/^(\s*)(\d+)\.\s+(.*)$/);
    if (ulMatch || olMatch) {
      const ordered = !!olMatch;
      const items: { text: string; checked?: boolean; indent: number }[] = [];
      while (i < lines.length) {
        const cur = lines[i];
        if (!cur.trim()) break;
        const m = ordered ? cur.match(/^(\s*)\d+\.\s+(.*)$/) : cur.match(/^(\s*)[-*+]\s+(.*)$/);
        if (m) {
          const indent = Math.floor(m[1].length / 2);
          let text = m[2];
          let checked: boolean | undefined;
          const taskM = text.match(/^\[( |x|X)\]\s+(.*)$/);
          if (taskM) {
            checked = taskM[1].toLowerCase() === 'x';
            text = taskM[2];
          }
          items.push({ text, checked, indent });
          i++;
        } else if (/^\s{2,}/.test(cur) && items.length > 0) {
          // Continuation line of previous list item
          items[items.length - 1].text += '\n' + cur.trim();
          i++;
        } else {
          break;
        }
      }
      blocks.push({ type: 'list', ordered, items });
      continue;
    }

    // Paragraph (collect contiguous plain lines)
    const pLines: string[] = [];
    while (i < lines.length) {
      const cur = lines[i];
      const ct = cur.trim();
      if (!ct) break;
      if (
        /^(`{3,}|~{3,})/.test(ct) ||
        /^#{1,6}\s+/.test(ct) ||
        /^(-{3,}|\*{3,}|_{3,})$/.test(ct) ||
        ct.startsWith('>') ||
        /^(\s*)([-*+]|\d+\.)\s+/.test(cur) ||
        (ct.includes('|') && i + 1 < lines.length && isTableSeparator(lines[i + 1]))
      ) {
        break;
      }
      pLines.push(cur);
      i++;
    }
    if (pLines.length > 0) {
      blocks.push({ type: 'paragraph', text: pLines.join('\n') });
    }
    // Mathematical guarantee against any infinite loop in block parsing
    if (i <= startI) {
      blocks.push({ type: 'paragraph', text: trimmed });
      i = startI + 1;
    }
  }

  return blocks;
}

const INLINE_PATTERN =
  '(`[^`]+`)|(\\[([^\\]]+)\\]\\(([^)\\s]+)\\))|(\\*\\*\\*([^*]+)\\*\\*\\*)|(\\*\\*([^*]+)\\*\\*)|(__([^_]+)__)|(~~([^~]+)~~)|(\\*([^*\n]+)\\*)';

function renderInline(text: string, keyPrefix: string): React.ReactNode[] {
  const lines = text.split('\n');
  if (lines.length > 1) {
    const out: React.ReactNode[] = [];
    lines.forEach((ln, idx) => {
      if (idx > 0) out.push(<br key={`${keyPrefix}-br-${idx}`} />);
      out.push(...renderInlineSingle(ln, `${keyPrefix}-l${idx}`, 0));
    });
    return out;
  }
  return renderInlineSingle(text, keyPrefix, 0);
}

function renderInlineSingle(text: string, keyPrefix: string, depth: number): React.ReactNode[] {
  if (!text || depth > 5) {
    return text ? [text] : [];
  }
  const re = new RegExp(INLINE_PATTERN, 'g');
  const nodes: React.ReactNode[] = [];
  let lastIndex = 0;
  let match: RegExpExecArray | null;
  let seq = 0;

  while ((match = re.exec(text)) !== null) {
    if (re.lastIndex <= match.index) {
      re.lastIndex = match.index + 1;
      continue;
    }
    if (match.index > lastIndex) {
      nodes.push(text.slice(lastIndex, match.index));
    }
    const k = `${keyPrefix}-${seq++}`;
    if (match[1]) {
      // Inline code
      nodes.push(
        <code key={k} className="md-inline-code">
          {match[1].slice(1, -1)}
        </code>
      );
    } else if (match[2]) {
      // Link [label](url)
      const label = match[3];
      const rawUrl = match[4];
      const safe = /^(https?:\/\/|\/|#)/i.test(rawUrl);
      if (safe) {
        const external = /^https?:\/\//i.test(rawUrl);
        nodes.push(
          <a
            key={k}
            href={rawUrl}
            target={external ? '_blank' : undefined}
            rel={external ? 'noopener noreferrer' : undefined}
            className="md-link"
          >
            {renderInlineSingle(label, `${k}-a`, depth + 1)}
          </a>
        );
      } else {
        nodes.push(label);
      }
    } else if (match[5]) {
      nodes.push(
        <strong key={k}>
          <em>{renderInlineSingle(match[6], `${k}-bi`, depth + 1)}</em>
        </strong>
      );
    } else if (match[7]) {
      nodes.push(<strong key={k}>{renderInlineSingle(match[8], `${k}-b`, depth + 1)}</strong>);
    } else if (match[9]) {
      nodes.push(<strong key={k}>{renderInlineSingle(match[10], `${k}-b2`, depth + 1)}</strong>);
    } else if (match[11]) {
      nodes.push(<del key={k}>{renderInlineSingle(match[12], `${k}-d`, depth + 1)}</del>);
    } else if (match[13]) {
      nodes.push(<em key={k}>{renderInlineSingle(match[14], `${k}-i`, depth + 1)}</em>);
    }
    lastIndex = re.lastIndex;
  }

  if (lastIndex < text.length) {
    nodes.push(text.slice(lastIndex));
  }
  return nodes;
}

export const MarkdownView: React.FC<MarkdownViewProps> = ({
  content,
  compact = false,
  emptyText = '（暂无正文内容）',
  className = '',
  style,
}) => {
  const blocks = useMemo(() => {
    const raw = (content || '').trim();
    return raw ? parseBlocks(raw) : [];
  }, [content]);

  if (blocks.length === 0) {
    return (
      <div className={`md-view ${compact ? 'md-compact' : ''} ${className}`} style={{ color: 'var(--semi-color-text-3)', ...style }}>
        {emptyText}
      </div>
    );
  }

  return (
    <div className={`md-view ${compact ? 'md-compact' : ''} ${className}`} style={style}>
      {blocks.map((b, idx) => {
        const key = `blk-${idx}`;
        switch (b.type) {
          case 'heading': {
            const TagName = (`h${Math.min(6, Math.max(1, b.level))}`) as keyof JSX.IntrinsicElements;
            return <TagName key={key}>{renderInline(b.text, key)}</TagName>;
          }
          case 'hr':
            return <hr key={key} />;
          case 'code':
            return (
              <div key={key} className="md-code-block">
                <div className="md-code-header">
                  <span className="md-code-lang">{b.lang || 'code'}</span>
                  <Button
                    size="small"
                    theme="borderless"
                    icon={<IconCopy />}
                    onClick={() => void copyToClipboard(b.code, '代码已复制')}
                  >
                    复制
                  </Button>
                </div>
                <pre>
                  <code>{b.code}</code>
                </pre>
              </div>
            );
          case 'blockquote':
            return (
              <blockquote key={key}>
                {b.lines.map((ln, li) => (
                  <p key={`${key}-q-${li}`}>{renderInline(ln, `${key}-q-${li}`)}</p>
                ))}
              </blockquote>
            );
          case 'table':
            return (
              <div key={key} className="md-table-wrap">
                <table>
                  <thead>
                    <tr>
                      {b.headers.map((h, hi) => (
                        <th key={`${key}-th-${hi}`} style={{ textAlign: b.aligns[hi] || 'left' }}>
                          {renderInline(h, `${key}-th-${hi}`)}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {b.rows.map((row, ri) => (
                      <tr key={`${key}-tr-${ri}`}>
                        {b.headers.map((_, ci) => (
                          <td key={`${key}-td-${ri}-${ci}`} style={{ textAlign: b.aligns[ci] || 'left' }}>
                            {renderInline(row[ci] || '', `${key}-td-${ri}-${ci}`)}
                          </td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            );
          case 'list': {
            const ListTag = b.ordered ? 'ol' : 'ul';
            return (
              <ListTag key={key} className={b.items.some((x) => x.checked !== undefined) ? 'md-task-list' : undefined}>
                {b.items.map((it, ii) => (
                  <li
                    key={`${key}-li-${ii}`}
                    style={it.indent > 0 ? { marginLeft: `${Math.min(it.indent, 4) * 18}px` } : undefined}
                    className={it.checked !== undefined ? 'md-task-item' : undefined}
                  >
                    {it.checked !== undefined && (
                      <input type="checkbox" checked={it.checked} readOnly className="md-task-checkbox" />
                    )}
                    <span>{renderInline(it.text, `${key}-li-${ii}`)}</span>
                  </li>
                ))}
              </ListTag>
            );
          }
          case 'paragraph':
            return <p key={key}>{renderInline(b.text, key)}</p>;
        }
      })}
    </div>
  );
};
