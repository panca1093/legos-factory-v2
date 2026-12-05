import { ref, watch } from "vue";

const KEY = "legos-sidebar";
const read = () => {
  try {
    return localStorage.getItem(KEY) !== "0";
  } catch {
    return true;
  }
};
const sideOpen = ref(read());
const TABS = "legos-thread-tabs";
const readTabs = (): string[] => {
  try {
    const v = JSON.parse(localStorage.getItem(TABS) ?? "[]");
    return Array.isArray(v) ? v.filter((x) => typeof x === "string") : [];
  } catch {
    return [];
  }
};
const tabs = ref(readTabs());
export const THREAD_WIDTHS = {
  comfortable: "760px",
  wide: "1040px",
  full: "100%",
} as const;
export type ThreadWidth = keyof typeof THREAD_WIDTHS;
const WIDTH = "legos-thread-width";
const readWidth = (): ThreadWidth => {
  try {
    const v = localStorage.getItem(WIDTH);
    return v && v in THREAD_WIDTHS ? (v as ThreadWidth) : "comfortable";
  } catch {
    return "comfortable";
  }
};
const threadWidth = ref<ThreadWidth>(readWidth());
watch(threadWidth, (w) => {
  try {
    localStorage.setItem(WIDTH, w);
  } catch {
    /* Browser storage can be disabled. */
  }
});
watch(
  tabs,
  (ids) => {
    try {
      localStorage.setItem(TABS, JSON.stringify(ids));
    } catch {
      /* Browser storage can be disabled. */
    }
  },
  { deep: true },
);
const panelOpen = ref(false);
const paletteOpen = ref(false);
const addSpaceOpen = ref(false);
const addSpaceStart = ref<"" | "clone">("");

watch(sideOpen, (open) => {
  try {
    localStorage.setItem(KEY, open ? "1" : "0");
  } catch {
    /* Browser storage can be disabled. */
  }
});

export const useWorkspaceUi = () => ({
  sideOpen,
  panelOpen,
  paletteOpen,
  addSpaceOpen,
  addSpaceStart,
  tabs,
  threadWidth,
});
