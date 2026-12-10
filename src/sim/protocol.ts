import type { CodeGraph, EdgeOverride, Entrypoint, NodeOverride, SimParams } from '../model/types';

export type SimCommand =
  | { type: 'load'; graph: CodeGraph; params: SimParams }
  | { type: 'params'; params: SimParams }
  | { type: 'overrides'; nodes: Record<string, NodeOverride>; edges: Record<string, EdgeOverride> }
  | { type: 'entries'; entries: Entrypoint[] }
  | { type: 'reset' }
  | { type: 'running'; value: boolean };
