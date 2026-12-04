import { ref } from "vue";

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

// Native full screen hides the window buttons, so the titlebar no longer leaves room for them.
const isFull = () =>
  window.innerWidth >= screen.width && window.innerHeight >= screen.height;
export const fullscreen = ref(isFull());
window.addEventListener("resize", () => (fullscreen.value = isFull()));
