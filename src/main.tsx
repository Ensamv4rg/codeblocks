import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import '@xyflow/react/dist/style.css';
import './styles.css';
import { App } from './App';
import { useApp } from './state/store';
import { validateGraph } from './model/graph';
import sample from './samples/shop.graph.json';

const { graph, errors } = validateGraph(sample);
if (!graph) throw new Error(`Sample graph is invalid: ${errors.join(' ')}`);
useApp.getState().loadGraph(graph);

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
