import React from 'react';
import ErrorBoundary from './ErrorBoundary';
import Header from './Header';
import Sidebar from './Sidebar';

interface LayoutProps {
  children: React.ReactNode;
}

const Layout: React.FC<LayoutProps> = ({ children }) => {
  const [sidebarOpen, setSidebarOpen] = React.useState(true);

  return (
    <div className="app-layout">
      <ErrorBoundary
        title="Header unavailable"
        message="The header could not be rendered. Navigation remains available below."
      >
        <Header
          onMenuToggle={() => setSidebarOpen((prev) => !prev)}
        />
      </ErrorBoundary>
      <div className="app-body">
        <ErrorBoundary
          title="Sidebar unavailable"
          message="The sidebar failed to load. Main content is still available."
        >
          <Sidebar isOpen={sidebarOpen} />
        </ErrorBoundary>
        <main className="app-content">
          <ErrorBoundary
            title="Content unavailable"
            message="This page failed to render, but the application shell is still running."
          >
            {children}
          </ErrorBoundary>
        </main>
      </div>
    </div>
  );
};

export default Layout;
