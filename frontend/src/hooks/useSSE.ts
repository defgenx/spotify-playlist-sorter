import { useEffect, useRef, useState, useCallback } from 'react';
import type { ProgressEvent } from '@/lib/types';

interface UseSSEOptions {
  onOpen?: () => void;
  onMessage?: (event: ProgressEvent) => void;
  onError?: (error: Event) => void;
  onComplete?: () => void;
}

export function useSSE(endpoint: string | null, options: UseSSEOptions = {}) {
  const [events, setEvents] = useState<ProgressEvent[]>([]);
  const [isConnected, setIsConnected] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // Callbacks are read through a ref so a re-render never reconnects the stream.
  const optionsRef = useRef(options);
  optionsRef.current = options;

  useEffect(() => {
    if (!endpoint) return;

    const eventSource = new EventSource(endpoint, { withCredentials: true });

    eventSource.onopen = () => {
      setIsConnected(true);
      setError(null);
      optionsRef.current.onOpen?.();
    };

    eventSource.onmessage = (event) => {
      try {
        const data: ProgressEvent = JSON.parse(event.data);
        setEvents((prev) => [...prev, data]);
        optionsRef.current.onMessage?.(data);

        if (data.type === 'complete') {
          eventSource.close();
          setIsConnected(false);
          optionsRef.current.onComplete?.();
        }
      } catch (err) {
        console.error('Failed to parse SSE event:', err);
      }
    };

    eventSource.onerror = (err) => {
      console.error('SSE error:', err);
      setError('Connection lost');
      setIsConnected(false);
      eventSource.close();
      optionsRef.current.onError?.(err);
    };

    return () => {
      eventSource.close();
      setIsConnected(false);
    };
  }, [endpoint]);

  const clear = useCallback(() => {
    setEvents([]);
    setError(null);
  }, []);

  return { events, isConnected, error, clear };
}
