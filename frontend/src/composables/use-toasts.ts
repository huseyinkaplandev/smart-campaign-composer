import { onScopeDispose, ref, shallowReadonly } from 'vue';

export interface Toast {
  id: number;
  kind: 'info' | 'error';
  title: string;
  message: string;
  // False when another live region already announces the same event.
  isAnnounced: boolean;
}

const DURATION_MS: Record<Toast['kind'], number> = { info: 5_000, error: 8_000 };

export function useToasts() {
  const toasts = ref<Toast[]>([]);
  const timers = new Set<ReturnType<typeof setTimeout>>();
  let lastId = 0;

  function show(toast: Omit<Toast, 'id'>) {
    lastId += 1;
    const id = lastId;
    toasts.value = [...toasts.value, { ...toast, id }];
    const timer = setTimeout(() => {
      timers.delete(timer);
      toasts.value = toasts.value.filter((shown) => shown.id !== id);
    }, DURATION_MS[toast.kind]);
    timers.add(timer);
  }

  function dismissLatest() {
    toasts.value = toasts.value.slice(0, -1);
  }

  onScopeDispose(() => timers.forEach(clearTimeout));

  return { toasts: shallowReadonly(toasts), show, dismissLatest };
}
