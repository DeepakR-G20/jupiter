import { BrowserRouter, Routes, Route } from 'react-router-dom';
import AppShell from './components/layout/AppShell';
import ProtectedRoute from './components/common/ProtectedRoute';
import LoginPage from './components/common/LoginPage';
import DashboardPage from './pages/DashboardPage';
import TradesPage from './pages/TradesPage';
import PositionsPage from './pages/PositionsPage';
import RiskPage from './pages/RiskPage';
import ChatPage from './pages/ChatPage';
import ReconPage from './pages/ReconPage';
import MarketDataPage from './pages/MarketDataPage';

export default function App() {
  return (
    <BrowserRouter>
      <Routes>
        {/* Public routes */}
        <Route path="/login" element={<LoginPage />} />

        {/* Protected routes */}
        <Route element={<ProtectedRoute />}>
          <Route element={<AppShell />}>
            <Route path="/" element={<DashboardPage />} />
            <Route path="/trades" element={<TradesPage />} />
            <Route path="/positions" element={<PositionsPage />} />
            <Route path="/market-data" element={<MarketDataPage />} />
            <Route path="/risk" element={<RiskPage />} />
            <Route path="/chat" element={<ChatPage />} />
            <Route path="/recon" element={<ReconPage />} />
          </Route>
        </Route>
      </Routes>
    </BrowserRouter>
  );
}
