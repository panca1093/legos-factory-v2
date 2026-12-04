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
});
