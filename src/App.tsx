import { ReactFlowProvider } from '@xyflow/react';
import { Canvas } from './components/Canvas';
import { SidePanel } from './components/SidePanel';
import { Explorer } from './components/Explorer';
import { TopBar } from './components/TopBar';
import { useAppearance } from './theme/useAppearance';

export function App() {
  const { mode, effects } = useAppearance();
  return (
    <div className="app">
      <TopBar mode={mode} />
      <div className="main">
        <Explorer />
        <ReactFlowProvider>
          <Canvas mode={mode} effects={effects} />
        </ReactFlowProvider>
        <SidePanel />
      </div>
    </div>
  );
}
