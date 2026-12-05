type Bridge = { postMessage: (m: string) => void };

export const nativeBridge = (
  window as unknown as { webkit?: { messageHandlers?: { external?: Bridge } } }
).webkit?.messageHandlers?.external;

// The desktop window hides its title bar, so empty titlebar space drags the window.
export function dragWindow(e: MouseEvent) {
  if (!nativeBridge || e.button !== 0) return;
  if ((e.target as Element).closest("button, a, input, [role=tab]")) return;
  nativeBridge.postMessage(
    e.detail === 2 ? "wails:drag:doubleclick" : "wails:drag",
  );
}

// Wails holds back the JS it sends a page (such as the full screen flag) until the page says its runtime is ready.
nativeBridge?.postMessage("wails:runtime:ready");
