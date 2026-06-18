import React from 'react';

interface ErrorBoundaryProps {
  children: React.ReactNode;
  title?: string;
  message?: string;
  className?: string;
}

interface ErrorBoundaryState {
  hasError: boolean;
  error: Error | null;
}

const fallbackStyles: React.CSSProperties = {
  backgroundColor: '#1e293b',
  border: '1px solid #334155',
  borderRadius: 12,
  color: '#cbd5e1',
  padding: '1rem',
  width: '100%',
};

const titleStyles: React.CSSProperties = {
  color: '#f8fafc',
  fontSize: '1rem',
  fontWeight: 600,
  margin: '0 0 0.25rem',
};

const messageStyles: React.CSSProperties = {
  color: '#94a3b8',
  fontSize: '0.875rem',
  margin: 0,
};

const buttonStyles: React.CSSProperties = {
  backgroundColor: '#334155',
  border: '1px solid #475569',
  borderRadius: 8,
  color: '#e2e8f0',
  cursor: 'pointer',
  font: 'inherit',
  fontSize: '0.875rem',
  marginTop: '0.75rem',
  padding: '0.5rem 0.75rem',
};

class ErrorBoundary extends React.Component<ErrorBoundaryProps, ErrorBoundaryState> {
  state: ErrorBoundaryState = {
    hasError: false,
    error: null,
  };

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return {
      hasError: true,
      error,
    };
  }

  componentDidCatch(error: Error, info: React.ErrorInfo) {
    console.error('UI section render failed', error, info);
  }

  reset = () => {
    this.setState({
      hasError: false,
      error: null,
    });
  };

  render() {
    if (!this.state.hasError) {
      return this.props.children;
    }

    const title = this.props.title || 'Section unavailable';
    const message = this.props.message || 'This area failed to render. The rest of the dashboard is still available.';

    return (
      <div
        className={this.props.className || 'error-boundary-fallback'}
        role="alert"
        aria-live="polite"
        style={fallbackStyles}
      >
        <h3 style={titleStyles}>{title}</h3>
        <p style={messageStyles}>{message}</p>
        <button type="button" style={buttonStyles} onClick={this.reset}>
          Try again
        </button>
      </div>
    );
  }
}

export default ErrorBoundary;
