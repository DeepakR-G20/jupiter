import ChatPricingPanel from '../components/chat/ChatPricingPanel';

export default function ChatPage() {
  return (
    <div className="flex h-full flex-col">
      <h1 className="mb-4 text-xl font-bold text-slate-100">Chat Pricing</h1>
      <div className="flex-1 overflow-hidden rounded-lg border border-slate-800 bg-slate-900">
        <ChatPricingPanel />
      </div>
    </div>
  );
}
