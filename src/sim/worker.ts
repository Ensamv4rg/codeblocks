// Runs the simulation off the UI thread and posts a snapshot ~10x per second.

import { Simulator } from './engine';
import type { SimCommand } from './protocol';

const ctx = self as unknown as {
  postMessage(message: unknown): void;
  onmessage: ((ev: MessageEvent<SimCommand>) => void) | null;
};
const TICK_MS = 100;
const SUBSTEPS = 4;

let sim: Simulator | null = null;
let running = true;

ctx.onmessage = (ev: MessageEvent<SimCommand>) => {
  const m = ev.data;
  switch (m.type) {
    case 'load':
      sim = new Simulator(m.graph, m.params);
      break;
    case 'params':
      if (sim) sim.params = { ...m.params };
      break;
    case 'overrides':
      sim?.setOverrides(m.nodes, m.edges);
      break;
    case 'entries':
      sim?.setEntries(m.entries);
      break;
    case 'reset':
      sim?.reset();
      break;
    case 'running':
      running = m.value;
      break;
  }
};

setInterval(() => {
  if (!sim || !running) return;
  const dt = (TICK_MS / 1000) * sim.params.speed;
  for (let i = 0; i < SUBSTEPS; i++) sim.step(dt / SUBSTEPS);
  ctx.postMessage(sim.snapshot());
}, TICK_MS);
