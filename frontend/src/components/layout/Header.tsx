import { LogOut, User as UserIcon } from 'lucide-react';
import { useAuthStore } from '../../store/authStore';

export default function Header() {
  const { user, logout } = useAuthStore();

  return (
    <header className="flex h-14 items-center justify-between border-b border-slate-800 bg-slate-900 px-6">
      {/* Left: page context (can be extended) */}
      <div className="flex items-center gap-2">
        <span className="text-sm font-medium text-slate-400">
          Trading Platform
        </span>
      </div>

      {/* Right: user info + logout */}
      <div className="flex items-center gap-4">
        {user && (
          <div className="flex items-center gap-2 text-sm text-slate-300">
            <UserIcon size={16} className="text-slate-500" />
            <span>{user.username}</span>
            <span className="rounded bg-slate-800 px-1.5 py-0.5 text-xs text-slate-400">
              {user.role}
            </span>
          </div>
        )}
        <button
          onClick={logout}
          className="flex items-center gap-1.5 rounded-md px-2 py-1.5 text-sm text-slate-400 transition-colors hover:bg-slate-800 hover:text-slate-200"
          title="Logout"
        >
          <LogOut size={16} />
          <span className="hidden sm:inline">Logout</span>
        </button>
      </div>
    </header>
  );
}
