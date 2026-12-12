import { useEffect, useState } from 'react';
import {
  Background, BackgroundVariant, Controls, MiniMap, ReactFlow, useNodesState, useReactFlow,
  type Edge, type Node,
} from '@xyflow/react';
import { useApp } from '../state/store';
import { layout } from '../layout/elk';
import { CardNode, GroupBox } from './Nodes';
import { FocusBar } from './FocusBar';
import { FlowEdge } from './FlowEdge';
import { nodeStatus, statusColor } from './format';
import { themeMeta, tokens, type Effects, type Mode } from '../theme/themes';

const nodeTypes = { card: CardNode, box: GroupBox };
/** Cards on the map above which only what's on screen is drawn. */
const BIG_MAP = 120;
const edgeTypes = { flow: FlowEdge };

export function Canvas({ mode, effects }: { mode: Mode; effects: Effects }) {
  const theme = useApp((s) => s.appearance.theme);
  const meta = themeMeta(theme);
  const t = tokens();
  const tree = useApp((s) => s.tree);
  const expanded = useApp((s) => s.expanded);
  const visEdges = useApp((s) => s.visEdges);
  const allowed = useApp((s) => s.viewAllowed);
  const impactOn = useApp((s) => !!s.impact);
  const select = useApp((s) => s.select);
  const toggleExpand = useApp((s) => s.toggleExpand);
  const [nodes, setNodes, onNodesChange] = useNodesState<Node>([]);
  const [edges, setEdges] = useState<Edge[]>([]);
  const { fitBounds } = useReactFlow();

  useEffect(() => {
    let cancelled = false;
    layout(tree, expanded, visEdges, allowed).then((res) => {
      if (cancelled) return;
      setNodes(res.nodes);
      setEdges(res.edges);
      // Fit to ELK's bounds: measured sizes can be stale when a node id changes from box to card.
      if (res.bounds.width > 0 && res.bounds.height > 0) {
        requestAnimationFrame(() => fitBounds(res.bounds, { padding: 0.06, duration: 450 }));
      }
    });
    return () => {
      cancelled = true;
    };
  }, [tree, expanded, visEdges, allowed, setNodes, fitBounds]);

  return (
    <ReactFlow
      nodes={nodes}
      edges={edges}
      onNodesChange={onNodesChange}
      nodeTypes={nodeTypes}
      edgeTypes={edgeTypes}
      onNodeClick={(_, n) => select({ type: 'node', id: n.id })}
      onEdgeClick={(_, e) => select({ type: 'edge', id: e.id })}
      onPaneClick={() => select(null)}
      onNodeDoubleClick={(_, n) => toggleExpand(n.id)}
      nodesConnectable={false}
      // Big maps: draw only what's on screen.
      onlyRenderVisibleElements={nodes.length > BIG_MAP}
      zoomOnDoubleClick={false}
      minZoom={0.05}
      maxZoom={2.5}
      forceColorMode={mode}
      // Links (z 999) above service/module boxes, below cards (z 1000). React Flow's default
      // would lift links into nested boxes above everything.
      zIndexMode="manual"
      className={`fx-${effects} ${impactOn ? 'impact-active' : ''}`}
    >
      {meta.background === 'grid' ? (
        <>
          <Background id="minor" variant={BackgroundVariant.Lines} gap={24} lineWidth={1} color={t.grid} />
          <Background id="major" variant={BackgroundVariant.Lines} gap={120} lineWidth={1} color={t.gridMajor} />
        </>
      ) : meta.background === 'cross' ? (
        <Background variant={BackgroundVariant.Cross} gap={28} size={5} lineWidth={1} color={t.grid} />
      ) : (
        <Background variant={BackgroundVariant.Dots} gap={22} size={theme === 'legacy' ? 1 : 1.4} color={t.grid} />
      )}
      <Controls showInteractive={false} />
      <FocusBar />
      <LiveMiniMap />
    </ReactFlow>
  );
}

/** Re-renders with each snapshot so node colours follow the simulation. */
function LiveMiniMap() {
  const viewNodes = useApp((s) => s.viewNodes);
  return (
    <MiniMap
      pannable
      zoomable
      nodeColor={(n) => (n.type === 'box' ? tokens().boxMini : statusColor(nodeStatus(viewNodes[n.id])))}
      nodeBorderRadius={4}
      maskColor={tokens().mask}
    />
  );
}
