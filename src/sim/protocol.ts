import type { CodeGraph, EdgeOverride, NodeOverride, SimParams } from '../model/types';

export type SimCommand =
  | { type: 'load'; graph: CodeGraph; params: SimParams }
  | { type: 'params'; params: SimParams }
  | { type: 'overrides'; nodes: Record<string, NodeOverride>; edges: Record<string, EdgeOverride> }
  | { type: 'reset' }
  | { type: 'running'; value: boolean };
