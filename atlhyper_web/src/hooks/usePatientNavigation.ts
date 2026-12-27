"use client";

import { useEffect } from "react";
import { connection } from "@/api/connection";
import { patientNavigation } from "@/lib/patient-navigation";

/** 换页时主控正停着：等它回来再接着换，不变成浏览器的错误页（见 lib/patient-navigation） */
export function usePatientNavigation() {
  useEffect(() => {
    const original = window.fetch;
    window.fetch = patientNavigation(original.bind(window), connection.reportLost);
    return () => {
      window.fetch = original;
    };
  }, []);
}
