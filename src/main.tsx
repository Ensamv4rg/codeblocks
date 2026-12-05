import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import '@xyflow/react/dist/style.css';
import './styles.css';
import './themes.css';
import { App } from './App';
import { applyAppearance } from './theme/themes';
import { useApp } from './state/store';
import { validateGraph } from './model/graph';
import sample from './samples/shop.graph.json';

const { graph, errors } = validateGraph(sample);
if (!graph) throw new Error(`Sample graph is invalid: ${errors.join(' ')}`);
useApp.getState().loadGraph(graph);

{
  const a = useApp.getState().appearance;
  const dark = a.mode === 'dark' || (a.mode === 'system' && matchMedia('(prefers-color-scheme: dark)').matches);
  applyAppearance(a.theme, dark ? 'dark' : 'light', 'lite');
}

// Dev builds only: inspect the store from the browser console.
if (import.meta.env.DEV) (window as unknown as { codeblocks: typeof useApp }).codeblocks = useApp;

// ?graph=<url> loads a graph.json from a URL instead of the built-in example.
const url = new URLSearchParams(location.search).get('graph');
if (url) {
  fetch(url)
    .then((r) => {
      if (!r.ok) throw new Error(`HTTP ${r.status}`);
      return r.json();
    })
    .then((raw) => {
      const res = validateGraph(raw);
      if (!res.graph) throw new Error(res.errors.slice(0, 3).join(' '));
      useApp.getState().loadGraph(res.graph);
    })
    .catch((e) => alert(`Could not load ${url}: ${(e as Error).message}`));
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
