import { ReactFlowProvider } from '@xyflow/react';
import { Canvas } from './components/Canvas';
import { SidePanel } from './components/SidePanel';
import { TopBar } from './components/TopBar';

export function App() {
  return (
    <div className="app">
      <TopBar />
      <div className="main">
        <ReactFlowProvider>
          <Canvas />
        </ReactFlowProvider>
        <SidePanel />
      </div>
    </div>
  );
}
