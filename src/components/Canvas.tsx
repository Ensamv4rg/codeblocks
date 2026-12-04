import { useEffect, useState } from 'react';
import {
  Background, BackgroundVariant, Controls, MiniMap, ReactFlow, useNodesState, useReactFlow,
  type Edge, type Node,
} from '@xyflow/react';
import { useApp } from '../state/store';
import { layout } from '../layout/elk';
import { CardNode, GroupBox } from './Nodes';
import { FlowEdge } from './FlowEdge';
import { nodeStatus, STATUS_COLOR } from './format';

const nodeTypes = { card: CardNode, box: GroupBox };
const edgeTypes = { flow: FlowEdge };

export function Canvas() {
  const tree = useApp((s) => s.tree);
  const expanded = useApp((s) => s.expanded);
  const visEdges = useApp((s) => s.visEdges);
  const select = useApp((s) => s.select);
  const toggleExpand = useApp((s) => s.toggleExpand);
  const [nodes, setNodes, onNodesChange] = useNodesState<Node>([]);
  const [edges, setEdges] = useState<Edge[]>([]);
  const { fitBounds } = useReactFlow();

  useEffect(() => {
    let cancelled = false;
    layout(tree, expanded, visEdges).then((res) => {
      if (cancelled) return;
      setNodes(res.nodes);
      setEdges(res.edges);
      // Fit to ELK's bounds: measured sizes can be stale when a node id changes from box to card.
      requestAnimationFrame(() => fitBounds(res.bounds, { padding: 0.06, duration: 450 }));
    });
    return () => {
      cancelled = true;
    };
  }, [tree, expanded, visEdges, setNodes, fitBounds]);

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
      zoomOnDoubleClick={false}
      minZoom={0.05}
      maxZoom={2.5}
      forceColorMode="dark"
    >
      <Background variant={BackgroundVariant.Dots} gap={22} size={1} color="#2a3242" />
      <Controls showInteractive={false} />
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
      nodeColor={(n) => (n.type === 'box' ? 'rgba(120,140,180,0.12)' : STATUS_COLOR[nodeStatus(viewNodes[n.id])])}
      maskColor="rgba(10,13,20,0.7)"
    />
  );
}
