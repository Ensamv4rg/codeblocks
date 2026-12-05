import { useEffect, useMemo, useRef } from 'react';
import { createPortal } from 'react-dom';
import { Marked } from 'marked';
// The same file as docs/USER_GUIDE.md in the repository, bundled at build time.
import guide from '../../docs/USER_GUIDE.md?raw';
import { Icon } from './Icons';

/** GitHub-style heading ids, so links like #interfaces-and-environments work. */
function slug(text: string): string {
  return text
    .toLowerCase()
    .replace(/<[^>]+>/g, '')
    .replace(/[^\p{L}\p{N}\s-]/gu, '')
    .trim()
    .replace(/\s+/g, '-');
}

const md = new Marked({
  gfm: true,
  renderer: {
    heading({ tokens, depth, text }) {
      return `<h${depth} id="${slug(text)}">${this.parser.parseInline(tokens)}</h${depth}>\n`;
    },
  },
});

/** The user guide, shown over the app (also reachable as #guide). */
export function GuidePage({ onClose }: { onClose: () => void }) {
  const html = useMemo(() => md.parse(guide) as string, []);
  const body = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onClose();
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  // Links inside the guide: #anchors scroll within it, others open in a new tab.
  const onClick = (e: React.MouseEvent) => {
    const a = (e.target as HTMLElement).closest('a');
    if (!a) return;
    const href = a.getAttribute('href') ?? '';
    e.preventDefault();
    if (href.startsWith('#')) {
      body.current?.querySelector(`#${CSS.escape(href.slice(1))}`)?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    } else if (/^https?:\/\//.test(href)) {
      window.open(href, '_blank', 'noopener,noreferrer');
    }
  };

  const toc = useMemo(
    () => [...guide.matchAll(/^## (.+)$/gm)].map((m) => ({ title: m[1], id: slug(m[1]) })),
    [],
  );

  // On <body>: the top bar's backdrop blur would otherwise contain a fixed overlay.
  return createPortal(
    <div className="guide-backdrop" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="guide" role="dialog" aria-modal="true" aria-label="User guide">
        <nav className="guide-toc" aria-label="Contents">
          <div className="guide-toc-title">Guide</div>
          {toc.map((t) => (
            <a
              key={t.id}
              href={`#${t.id}`}
              onClick={(e) => {
                e.preventDefault();
                body.current?.querySelector(`#${CSS.escape(t.id)}`)?.scrollIntoView({ behavior: 'smooth', block: 'start' });
              }}
            >
              {t.title}
            </a>
          ))}
        </nav>
        <div className="guide-body" ref={body} onClick={onClick} dangerouslySetInnerHTML={{ __html: html }} />
        <button className="guide-close btn icon-btn" onClick={onClose} title="Close (Esc)" aria-label="Close the guide">
          <Icon name="x" />
        </button>
      </div>
    </div>,
    document.body,
  );
}
