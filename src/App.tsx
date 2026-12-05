import { ReactFlowProvider } from '@xyflow/react';
import { Canvas } from './components/Canvas';
import { SidePanel } from './components/SidePanel';
import { TopBar } from './components/TopBar';
import { useAppearance } from './theme/useAppearance';

export function App() {
  const { mode, effects } = useAppearance();
  return (
    <div className="app">
      <TopBar mode={mode} />
      <div className="main">
        <ReactFlowProvider>
          <Canvas mode={mode} effects={effects} />
        </ReactFlowProvider>
        <SidePanel />
      </div>
    </div>
  );
}
