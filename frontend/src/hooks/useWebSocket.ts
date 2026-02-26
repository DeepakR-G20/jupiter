import { useEffect, useRef } from 'react';
import { wsClient } from '../api/websocket';

/**
 * React hook that connects to the shared WebSocket client,
 * subscribes to a channel, and cleans up on unmount.
 *
 * The WebSocket connection is established lazily on first use
 * and shared across all hook instances via the singleton wsClient.
 */
export function useWebSocket(
  channel: string,
  onMessage: (data: unknown) => void,
) {
  // Keep a stable ref to onMessage so we don't re-subscribe on every render
  const callbackRef = useRef(onMessage);
  callbackRef.current = onMessage;

  useEffect(() => {
    // Ensure the shared WebSocket is connected
    wsClient.connect();

    // Subscribe with a stable wrapper that always calls the latest callback
    const handler = (data: unknown) => {
      callbackRef.current(data);
    };

    const unsubscribe = wsClient.subscribe(channel, handler);

    return () => {
      unsubscribe();
    };
  }, [channel]);
}
