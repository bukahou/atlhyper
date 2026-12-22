import { create } from "zustand";
import type { ConnectionState } from "@/lib/connection";

/** 现在连不连得上后端；由 api/connection 写，页面只读 */
export const useConnectionStore = create<ConnectionState>(() => ({ down: false, lastOkAt: null }));
